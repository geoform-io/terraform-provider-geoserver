# geoform

A Terraform provider for [GeoServer](https://geoserver.org): manage GeoServer
configuration as code, with plans, state, drift detection and imports handled by
Terraform.

> Status: early development. Available: `geoserver_workspace`, `geoserver_postgis_datastore`,
> `geoserver_featuretype`, `geoserver_geopackage_datastore`, `geoserver_shapefile_datastore`,
> `geoserver_shapefile_directory_datastore`, `geoserver_postgis_jndi_datastore`, `geoserver_wfs_datastore`,
> `geoserver_geotiff_coveragestore`, `geoserver_imagemosaic_coveragestore`, `geoserver_coverage`, `geoserver_wms_store`, `geoserver_wms_layer`, `geoserver_style_asset`, `geoserver_sql_view`,
> `geoserver_wms_settings`, `geoserver_wfs_settings`, `geoserver_wcs_settings`,
> `geoserver_gwc_layer`, `geoserver_gwc_gridset`, and [data sources](#data-sources) for what already exists.

## `geoform` CLI

> ¿Quieres verlo funcionar? [`make demo`](development/demo.md): importa un GeoServer existente, plan sin cambios, detecta un cambio manual y lo corrige (necesita Docker).

Standalone declarative CLI: describe workspaces, PostGIS datastores and layers in
YAML, preview the diff and reconcile GeoServer idempotently. It shares the REST
client and domain services with the Terraform provider.

```sh
make build-cli
export PG_PASSWORD=...  GEOSERVER_PASSWORD=...
./geoform validate --file examples/cli/geoform.yaml   # offline check
./geoform plan     --file examples/cli/geoform.yaml   # no writes
./geoform apply    --file examples/cli/geoform.yaml   # asks for confirmation
```

See [`examples/cli/geoform.yaml`](examples/cli/geoform.yaml) for the file format.
Unknown keys and invalid values are reported all at once with their path
(e.g. `workspaces[0].datastores[1].port`).

| Flag / env                              | Applies to     | Description                                                              |
|-----------------------------------------|----------------|--------------------------------------------------------------------------|
| `--file`                                | all            | YAML file (default `geoform.yaml`).                                      |
| `--server` / `GEOSERVER_URL`            | plan, apply    | GeoServer URL (default `http://localhost:8080/geoserver`).               |
| `--user` / `GEOSERVER_USERNAME`         | plan, apply    | REST user (default `admin`).                                             |
| `--password` / `GEOSERVER_PASSWORD`     | plan, apply    | REST password; prefer the env var (flags show up in `ps`).               |
| `--prune`                               | plan, apply    | Also delete datastores/layers/styles/groups missing from the file (off by default).    |
| `--auto-approve`                        | apply          | Skip the confirmation prompt.                                            |
| `--check-env`                           | validate       | Fail if a `password_env` variable is unset.                              |

Datastore passwords are never written in the file: use `password_env: VAR`.

Besides PostGIS, the file can declare file-based stores (see
[Other store types](#other-store-types) and
[`examples/cli/stores.yaml`](examples/cli/stores.yaml)): `type: geopackage` or
`type: shapefile` datastores with a `file:` URL, and raster `coveragestores:`
(GeoTIFF) with their `coverages:`. They take part in `plan`, `apply` and
`--prune` like any other resource.

### `geoform lint-sld`: validar estilos SLD

Los estilos son la parte más frágil de configurar un GeoServer: un error en el
XML solo aparece al subirlo, con un mensaje poco claro. `lint-sld` los comprueba
offline (sin GeoServer) e indica fichero, línea y ruta del elemento:

```sh
./geoform lint-sld styles/                      # un directorio (recursivo) o ficheros .sld
./geoform lint-sld --strict --format github styles/   # CI: avisos fallan; anotaciones de GitHub
./geoform lint-sld --format json styles/ciudades.sld
```

Detecta XML mal formado y `<!DOCTYPE>` (XXE); raíz, `version` (1.0.0/1.1.0) y espacios
de nombres (`ogc:` en filtros, `se:` en SLD 1.1.0); estructura (hijos no permitidos,
`FeatureTypeStyle` sin `Rule`, `Filter` junto a `ElseFilter`); filtros (aridad de los
operadores, atributos de `PropertyIsLike`); valores (colores `#RRGGBB`, opacidades 0-1,
anchos, `stroke-dasharray`, escalas, `WellKnownName`, `ColorMap`) y `ExternalGraphic`
sin `Format`/`xlink:href`. Propone la corrección más parecida ("¿quisiste decir…?").
Salida `0` sin errores (con `--strict`, sin avisos tampoco), `3` en caso contrario.

No es una validación XSD completa (no hay descarga de esquemas ni dependencias C).
Se aplica automáticamente en `validate`/`plan`/`apply` a los `styles:` del YAML (solo
errores) y, en Terraform, a `geoserver_style.sld` en `terraform validate`/`plan`.

### `geoform import`

Reads an existing GeoServer (workspaces, PostGIS/GeoPackage/shapefile datastores, GeoTIFF coverage stores and their layers)
and writes the YAML that `plan` would see as "no changes":

```sh
./geoform import --output geoform.yaml [--workspace demo,other] [--force]
export GEOFORM_DEMO_POSTGIS_PASSWORD=...   # one placeholder per datastore
./geoform plan --file geoform.yaml          # -> no changes
```

Passwords are never read or written: each datastore gets
`password_env: GEOFORM_<WORKSPACE>_<DATASTORE>_PASSWORD`. GeoPackage and shapefile
datastores (`type:` + `file:`) and GeoTIFF coverage stores with their coverages are
imported without any connection data, so `plan --prune` never proposes deleting
them. Other store types (e.g. ImageMosaic) and layers or coverages without an
`EPSG:<code>` SRS are skipped with a warning on stderr.
Without `--output` the YAML goes to stdout; an existing file needs `--force`.

Workspace styles (as inline `sld:`), layer groups and each layer's default
style (`style:`) are imported too, so `plan --prune` never proposes deleting
them. Styles that cannot be read as SLD, groups that include layers outside the
imported workspace, and a global default style hidden by a workspace style of
the same name are skipped with a warning (that style or group is then not
managed, so `--prune` would delete a skipped style or group).

Behaviour notes:

- `--prune` only touches workspaces declared in the file (datastores and layers
  not listed are deleted); workspaces themselves are never deleted.
- Changes to host, port, database, schema, user, table, SRS, title and
  `isolated` are detected and updated in place. A layer with no `title` leaves
  GeoServer's title unmanaged. Password-only changes are not detected
  (GeoServer never returns it).
- An optional `security:` section manages users, roles and data access rules
  (see [Security](#security-users-roles-and-access-rules)). Without it,
  security is never read or modified.
- **Styles and layer groups.** A workspace may declare `styles` (SLD files
  uploaded as workspace styles, from `file:` relative to the YAML or inline
  `sld:`) and `layergroups` (`layers` are layers of that workspace, in drawing
  order; optional `title` and `mode`, default `SINGLE`). A layer picks its
  default style with `style:`: a plain name refers to a style declared in its
  workspace, otherwise to an existing global style (e.g. `polygon`); a
  `workspace:name` form is also accepted. Order of operations: styles, layers,
  layer groups on create/update; with `--prune` groups, layers, styles and
  datastores are deleted in that order (styles still assigned to a layer are
  detached). GeoServer rewrites an SLD when storing it, so SLDs are compared
  semantically (ignoring namespace prefixes, whitespace, comments and the
  `Name` of `NamedLayer`/`UserStyle`/`FeatureTypeStyle`). A layer without
  `style:` leaves GeoServer's default unmanaged.
- Exit codes: `0` ok / plan without changes, `1` runtime error or apply
  declined, `2` plan with pending changes, `3` invalid config or usage.

## Terraform provider usage

```hcl
terraform {
  required_providers {
    geoserver = {
      source = "geoform-io/geoserver"
    }
  }
}

provider "geoserver" {
  url      = "http://localhost:8080/geoserver"
  username = "admin"
  # password = ...  or GEOSERVER_PASSWORD
}

resource "geoserver_workspace" "acme" {
  name     = "acme"
  isolated = false
}
```

### Provider configuration

| Attribute  | Environment variable | Description                                                          |
|------------|----------------------|----------------------------------------------------------------------|
| `url`      | `GEOSERVER_URL`      | Base URL, e.g. `http://localhost:8080/geoserver` (`/rest` optional). |
| `username` | `GEOSERVER_USERNAME` | REST API user.                                                       |
| `password` | `GEOSERVER_PASSWORD` | REST API password (sensitive).                                       |

### Resources

**`geoserver_workspace`**

| Attribute  | Type   | Notes                                                                     |
|------------|--------|---------------------------------------------------------------------------|
| `name`     | string | Required. Also the namespace prefix. Changing it replaces the workspace.  |
| `isolated` | bool   | Optional, default `false`. Updated in place.                              |
| `id`       | string | Computed, equal to `name`.                                                |

Import an existing workspace by name: `terraform import geoserver_workspace.acme acme`.

Destroying a workspace never deletes its contents: if it still holds stores or
layers, GeoServer refuses and Terraform reports the error.

**`geoserver_postgis_datastore`**

| Attribute     | Type   | Notes                                                                 |
|---------------|--------|-----------------------------------------------------------------------|
| `workspace`   | string | Required. Changing it replaces the store.                             |
| `name`        | string | Required. Changing it replaces the store.                             |
| `description` | string | Optional.                                                             |
| `enabled`     | bool   | Optional, default `true`.                                             |
| `host`        | string | Required. As reachable from GeoServer, not from where Terraform runs. |
| `port`        | number | Optional, default `5432`.                                             |
| `database`    | string | Required.                                                             |
| `schema`      | string | Optional, default `public`.                                           |
| `user`        | string | Required.                                                             |
| `password`    | string | Required, sensitive. See note below.                                  |
| `id`          | string | Computed, `<workspace>/<name>`.                                       |

Import with `terraform import geoserver_postgis_datastore.roads acme/roads`.

GeoServer only returns the password encrypted, so password changes made outside
Terraform are not detected, and after an import the next apply writes the
configured password. Connection parameters this resource does not manage (pool
sizes, "Expose primary keys", ...) are preserved on update. Destroy never
deletes the store's layers; GeoServer refuses if any remain.

**`geoserver_featuretype`**

Publishes an existing table of a data store as a layer. GeoServer creates the
matching layer automatically and computes the bounding boxes from the data.

| Attribute           | Type   | Notes                                                                                   |
|---------------------|--------|-----------------------------------------------------------------------------------------|
| `workspace`         | string | Required. Changing it replaces the feature type.                                        |
| `datastore`         | string | Required. Changing it replaces the feature type.                                        |
| `name`              | string | Required. Published layer name. Changing it replaces the feature type.                  |
| `native_name`       | string | Optional, default `name`. Table or view to publish. Changing it replaces the feature type. |
| `title`             | string | Optional. GeoServer defaults it to the table name.                                      |
| `abstract`          | string | Optional.                                                                               |
| `srs`               | string | Optional, e.g. `EPSG:4326`. Defaults to the table's native CRS.                         |
| `projection_policy` | string | Optional: `FORCE_DECLARED`, `REPROJECT_TO_DECLARED` or `NONE`. Chosen by GeoServer if unset. |
| `enabled`           | bool   | Optional, default `true`.                                                               |
| `default_style`     | string | Optional: `<style>` (global) or `<workspace>:<style>`. Chosen by GeoServer if unset.   |
| `id`                | string | Computed, `<workspace>/<datastore>/<name>`.                                             |

Import with `terraform import geoserver_featuretype.roads acme/roads/roads`.

Bounding boxes are recalculated when `srs` or `projection_policy` changes, and
otherwise left alone. Unsetting `title`, `srs` or `projection_policy` keeps the
current value rather than resetting it. Destroying a feature type also deletes
its layer and removes it from any layer groups, since GeoServer cannot delete
one without the other.

**`geoserver_sql_view`**

A SQL query of a JDBC data store (PostGIS...) published as a layer (GeoServer's "virtual table").

| Attribute      | Type         | Notes                                                                                   |
|----------------|--------------|-----------------------------------------------------------------------------------------|
| `workspace`, `datastore`, `name` | string | Required; changing any replaces the view. `name` is also the layer name.  |
| `sql`          | string       | Required. `SELECT` without trailing `;`. Use `%param%` for request parameters.          |
| `key_column`   | string       | Optional. Unique column used as feature id.                                             |
| `escape_sql`   | bool         | Optional, default `false`.                                                              |
| `geometry`     | object       | Optional: `name`, `type` (`Point`, `MultiPolygon`, `Geometry`...), `srid`.              |
| `parameters`   | list(object) | Optional: `name`, `default_value`, `regexp_validator` (always set it: it prevents SQL injection). |
| `title`, `abstract`, `srs`, `enabled` | | As in `geoserver_featuretype`.                                           |

Import with `terraform import geoserver_sql_view.v acme/pg/big_cities`; a feature type that is not a SQL
view is rejected (use `geoserver_featuretype`). Other metadata of the layer is preserved on update, and
bounding boxes are recomputed only when `sql`, `geometry` or `srs` change. Clients pass parameter values
with `viewparams=min:2000000`. Not yet in the CLI YAML or `geoform import`.

**`geoserver_gwc_layer`**

Tile caching (GeoWebCache) of a layer or layer group: what is cached, where and for how long.

| Attribute      | Type        | Notes                                                                                   |
|----------------|-------------|-----------------------------------------------------------------------------------------|
| `layer`        | string      | Required. `<workspace>:<layer>` or the layer group name; changing it replaces the resource. |
| `enabled`      | bool        | Optional, default `true`.                                                               |
| `mime_formats` | set(string) | Optional, default `image/png` and `image/jpeg`.                                         |
| `grid_subsets` | set(object) | Optional, default `EPSG:4326` and `EPSG:900913`: `grid_set`, `extent` (`[minx, miny, maxx, maxy]`), `zoom_start`, `zoom_stop`, `min_cached_level`, `max_cached_level`. |
| `metatile_width`, `metatile_height` | number | Optional, default `4`.                                                   |
| `gutter`       | number      | Optional, default `0`.                                                                  |
| `expire_cache` | number      | Optional. Seconds a tile stays valid on the server; `0` (default) forever, `-1` no server caching, `-2` never expires. |
| `expire_clients` | number    | Optional. `Cache-Control: max-age` sent to clients; `0` (default) uses the WMS backend's, `-1` no-cache. |
| `in_memory_cached` | bool    | Optional; unset keeps GeoServer's value.                                                |
| `blob_store_id` | string     | Optional; unset uses the default blob store.                                            |

GeoServer creates a tile layer with default settings when a layer is published; this resource takes
it over (no import needed) and keeps parameter filters and other settings it does not manage.
Destroying it disables caching for the layer and deletes its tiles. Import with
`terraform import geoserver_gwc_layer.roads acme:roads`. Not yet in the CLI YAML or `geoform import`.

**`geoserver_gwc_gridset`**

A custom tile matrix (CRS, extent, zoom levels) for `geoserver_gwc_layer`.

| Attribute      | Type         | Notes                                                                                  |
|----------------|--------------|----------------------------------------------------------------------------------------|
| `name`         | string       | Required; changing it replaces the gridset.                                            |
| `srs`          | number       | Required EPSG code, e.g. `25830`.                                                      |
| `extent`       | list(number) | Required, `[minx, miny, maxx, maxy]`.                                                  |
| `resolutions` / `scale_denominators` | list(number) | Exactly one, one value per zoom level, coarsest first.           |
| `scale_names`  | list(string) | Optional; GeoServer names levels `<name>:<n>` by default.                              |
| `description`, `align_top_left`, `meters_per_unit`, `pixel_size` (`0.00028`), `tile_width`, `tile_height` (`256`), `y_coordinate_first` | | Optional. |

Creating a gridset whose name already exists fails; import it with
`terraform import geoserver_gwc_gridset.utm30 UTM30N`.

**`geoserver_style`**

An SLD style scoped to a workspace.

| Attribute   | Type   | Notes                                                            |
|-------------|--------|------------------------------------------------------------------|
| `workspace` | string | Required. Changing it replaces the style.                        |
| `name`      | string | Required. Changing it replaces the style.                        |
| `sld`       | string | Required. Full SLD document, e.g. `file("roads.sld")`. Updated in place. |
| `id`        | string | Computed, `<workspace>/<name>`.                                  |

Import with `terraform import geoserver_style.roads acme/roads` (the `sld`
shows up as a diff on the next plan only if its content really differs; GeoServer's
re-serialization of the XML is ignored). Assign it to a layer with
`default_style = "<workspace>:<name>"` on `geoserver_featuretype` (a plain
`<name>` refers to a global style). Destroying a style detaches it from the
layers that use it.

**`geoserver_style_asset`**

A support file of a workspace's styles (icon, SVG, font), stored in its `styles` directory
so an SLD can reference it with a relative path (`<OnlineResource xlink:href="icons/marker.png"/>`).

| Attribute        | Type   | Notes                                                                                   |
|------------------|--------|-----------------------------------------------------------------------------------------|
| `workspace`      | string | Required. Changing it replaces the file.                                                |
| `name`           | string | Required. Relative path, e.g. `marker.png` or `icons/marker.png`. `.sld`/`.xml`/`.css` are refused (use `geoserver_style`). Changing it replaces the file. |
| `content_base64` | string | Required. E.g. `filebase64("marker.png")`. Drift is detected by content.                |
| `content_sha256` | string | Computed.                                                                               |
| `id`             | string | Computed, `<workspace>/<name>`.                                                         |

Import with `terraform import geoserver_style_asset.marker acme/icons/marker.png`. Needs the
`/rest/resource` API (GeoServer 2.15+). Not yet available in the CLI YAML or `geoform import`.

**`geoserver_layer_group`**

| Attribute   | Type         | Notes                                                                 |
|-------------|--------------|-----------------------------------------------------------------------|
| `workspace` | string       | Required. Changing it replaces the group.                             |
| `name`      | string       | Required. Changing it replaces the group.                             |
| `title`     | string       | Optional.                                                             |
| `mode`      | string       | Optional, default `SINGLE`: `SINGLE`, `OPAQUE_CONTAINER`, `NAMED`, `CONTAINER` or `EO`. |
| `layers`    | list(string) | Required. Layer names of the same workspace, in drawing order.        |
| `id`        | string       | Computed, `<workspace>/<name>`.                                       |

Import with `terraform import geoserver_layer_group.base acme/base`. Bounds are
computed by GeoServer; each member keeps its current default style.

### Data sources

Data sources read what already exists on the server, so a configuration can build on it
without importing it. They never write, and fail if the object does not exist.

```hcl
# A PostGIS store created by hand, not managed by Terraform.
data "geoserver_datastore" "legacy" {
  workspace = "acme"
  name      = "legacy_pg"
}

resource "geoserver_featuretype" "roads" {
  workspace = data.geoserver_datastore.legacy.workspace
  datastore = data.geoserver_datastore.legacy.name
  name      = "roads"
}
```

| Data source               | Arguments                | Reads                                                                              |
|---------------------------|--------------------------|------------------------------------------------------------------------------------|
| `geoserver_workspace`     | `name`                   | `isolated`.                                                                        |
| `geoserver_workspaces`    |                          | `names` of every workspace.                                                        |
| `geoserver_datastore`     | `workspace`, `name`      | Vector store of any type: `type`, `description`, `enabled`, `connection_parameters`. |
| `geoserver_coveragestore` | `workspace`, `name`      | Raster store of any type: `type`, `description`, `enabled`, `url`.                 |
| `geoserver_wms_store`     | `workspace`, `name`      | `description`, `enabled`, `capabilities_url`.                                      |
| `geoserver_layer`         | `workspace`, `name`      | Vector, raster or cascaded layer: `type`, `store`, `native_name`, `title`, `abstract`, `srs`, `enabled`, `default_style`, `native_extent`, `latlon_extent`. |
| `geoserver_layers`        | `workspace`              | `names` of the layers of a workspace.                                              |
| `geoserver_style`         | `name`, `workspace` (optional) | `reference` (for `default_style`), `format`, `filename`, `sld`.              |
| `geoserver_styles`        | `workspace` (optional)   | `names` of the global styles, or of those of a workspace.                          |
| `geoserver_layer_group`   | `name`, `workspace` (optional) | `title`, `mode`, `layers`, `layer_groups`.                                   |

Where `workspace` is optional, omitting it reads the global object. Passwords and other
credentials are left out of `connection_parameters`, so they never reach the state.

### Security: users, roles and access rules

Three resources manage the GeoServer default user/group service and the
data-access (layer) rules. The same model is available in the CLI through the
`security:` section of the YAML file
([`examples/cli/security.yaml`](examples/cli/security.yaml)):

```yaml
security:
  roles: [ROLE_EDITOR, ROLE_VIEWER]
  users:
    - name: alice
      password_env: ALICE_PASSWORD   # required; passwords are never written in the file
      enabled: true                  # optional, default true
      roles: [ROLE_EDITOR]
  rules:
    - workspace: demo
      layer: cities                  # optional, "*" = every layer of the workspace
      access: read                   # read | write
      roles: [ROLE_VIEWER, ROLE_EDITOR]
```

| Resource                          | Key attributes                                                                  | Import ID              |
|-----------------------------------|---------------------------------------------------------------------------------|------------------------|
| `geoserver_security_role`         | `name` (replaces on change)                                                     | role name              |
| `geoserver_security_user`         | `name`, `password` (sensitive), `enabled` (default `true`), `roles` (set)       | user name (no password)|
| `geoserver_security_layer_rule`    | `workspace`, `layer` (`*` = all), `access` (`read`/`write`/`admin`), `roles` (set) | `<ws>.<layer>.<r\|w\|a>` |
| `geoserver_security_group`        | `name`, `members` (set of users), `roles` (set, inherited by members)           | group name             |
| `geoserver_security_service_rule` | `service` (`wms`, `wfs`... or `*`), `method` (default `*`), `roles` (set)       | `<service>.<method>`   |
| `geoserver_security_catalog_mode` | `mode` (`HIDE`/`MIXED`/`CHALLENGE`); one per GeoServer, destroy resets to `HIDE` | `catalog`              |

Behaviour notes:

- **Secrets**: passwords come from a sensitive Terraform variable or, in the
  CLI, from the environment variable named by `password_env`. They are never
  printed in plans, errors or logs. GeoServer never returns a password, so a
  password-only change made outside Geoform is not detected; the CLI re-sends
  it whenever the user changes, and Terraform whenever the configuration does.
- Roles referenced by users and rules must be declared (CLI) or exist (the
  built-in `ADMIN`, `GROUP_ADMIN`, `ROLE_AUTHENTICATED`, `ROLE_ANONYMOUS` and
  `*` are always accepted).
- Rule workspace and layer names cannot contain `.` (GeoServer joins the rule
  key with dots). The CLI manages only `read` and `write` rules and leaves
  `admin` rules alone; the Terraform provider also manages `admin` rules.
- Groups, service rules and the catalog mode are available in the Terraform
  provider only. A group's `members` and `roles` are authoritative when set and
  left untouched when omitted; manage membership on the group, not on the user.
- `--prune` with a `security:` section also deletes users and roles missing from
  the file, and rules of the declared workspaces. It never deletes the `admin`
  user, the `ADMIN`/`GROUP_ADMIN` roles, global rules (`*.*.r`) or rules of
  workspaces not in the file.

### Other store types

GeoServer reads these files from *its own* filesystem, so the paths are URLs as
GeoServer sees them (`file:/data/places.gpkg`, or `file:data/places.gpkg`
relative to the data directory), never paths on the machine running Terraform or
`geoform`. Geoform does not upload or purge files; it only registers them.

| Format      | Terraform resource                | CLI YAML                                   | Published as                              |
|-------------|-----------------------------------|--------------------------------------------|-------------------------------------------|
| PostGIS     | `geoserver_postgis_datastore`     | datastore (default `type: postgis`)        | `geoserver_featuretype` / `layers:`       |
| GeoPackage  | `geoserver_geopackage_datastore`  | datastore `type: geopackage`, `file:`      | `geoserver_featuretype` / `layers:`       |
| Shapefile   | `geoserver_shapefile_datastore`   | datastore `type: shapefile`, `file:`       | `geoserver_featuretype` / `layers:`       |
| GeoTIFF     | `geoserver_geotiff_coveragestore` | `coveragestores:` entry, `url:`            | `geoserver_coverage` / `coverages:`       |
| PostGIS (JNDI pool) | `geoserver_postgis_jndi_datastore` | not yet                           | `geoserver_featuretype`                   |
| Directory of shapefiles | `geoserver_shapefile_directory_datastore` | datastore `type: shapefile`, `file:` with the directory | `geoserver_featuretype` / `layers:` |
| Remote WFS (cascaded) | `geoserver_wfs_datastore` | not yet                                  | `geoserver_featuretype`                   |
| ImageMosaic | `geoserver_imagemosaic_coveragestore` | not yet                                | `geoserver_coverage`                      |

**`geoserver_geopackage_datastore`** and **`geoserver_shapefile_datastore`** (vector;
GeoPackage *raster* tiles are not supported) share one schema: `workspace`, `name`
(both replace on change), `description`, `enabled` (default `true`), `file`
(required) and the computed `id` (`<workspace>/<name>`). Layers are published
with `geoserver_featuretype`: `native_name` is the GeoPackage table, or the
shapefile name without extension. Parameters the resource does not manage are
preserved on update. Import with `terraform import <addr> <workspace>/<name>`.

**`geoserver_geotiff_coveragestore`**: `workspace`, `name`, `description`,
`enabled`, `url` (required) and `id`. Destroying it never purges the file and
GeoServer refuses if coverages remain.

**`geoserver_shapefile_directory_datastore`**: `workspace`, `name`, `description`,
`enabled`, `directory` (required) and `id`. Every `.shp` in the directory is a table.

**`geoserver_postgis_jndi_datastore`**: `workspace`, `name`, `description`, `enabled`,
`jndi_reference_name` (required, e.g. `java:comp/env/jdbc/postgres`), `schema` (default
`public`) and `id`. The pool lives in the servlet container, so no credentials are
stored in GeoServer or in the Terraform state.

**`geoserver_wfs_datastore`**: `workspace`, `name`, `description`, `enabled`,
`capabilities_url` (required, `http(s)://`, reachable from GeoServer), `user` and
`password` (together; the password is sensitive and never read back), `timeout_ms`,
`max_features` and `id`. In `geoserver_featuretype`, the `native_name` of a remote
`topp:roads` is `topp_roads`.

**`geoserver_imagemosaic_coveragestore`**: same schema as the GeoTIFF store, with `url`
pointing to the directory of granules. GeoServer writes the mosaic index there the first
time, so the directory must be writable unless the index already exists. Destroying the
store deletes neither granules nor index.

**`geoserver_coverage`** publishes the raster as a layer:

| Attribute       | Type   | Notes                                                                        |
|-----------------|--------|------------------------------------------------------------------------------|
| `workspace`     | string | Required. Changing it replaces the coverage.                                 |
| `coveragestore` | string | Required. Changing it replaces the coverage.                                 |
| `name`          | string | Required. Published layer name. Changing it replaces the coverage.           |
| `native_name`   | string | Optional, default `name`. GeoTIFF: file name without extension. ImageMosaic: directory name. |
| `title`, `abstract`, `srs`, `enabled` | | As in `geoserver_featuretype`.                                    |
| `id`            | string | Computed, `<workspace>/<coveragestore>/<name>`.                              |

Import with `terraform import geoserver_coverage.dem acme/dem/relieve`. Destroying a
coverage also deletes its layer.

In the CLI, changing a datastore's `type` is applied in place (its connection
parameters are replaced); published layer names are unique per workspace across
vector layers and coverages, which `validate` checks.

### Cascaded WMS

Republish layers of a remote WMS server through GeoServer. Terraform provider only
for now (not yet in the CLI YAML or `geoform import`).

**`geoserver_wms_store`**: `workspace`, `name` (both replace on change), `description`,
`enabled` (default `true`), `capabilities_url` (required, `http(s)://`, reachable from
GeoServer), `user`, `password` (sensitive, never read back), and the optional
`max_connections`, `read_timeout`, `connect_timeout` (chosen by GeoServer if unset).
Import with `terraform import geoserver_wms_store.remote acme/remote`. Destroy
refuses while layers remain.

**`geoserver_wms_layer`**: `workspace`, `wmsstore`, `name` (replace on change),
`native_name` (remote layer name, default `name`), `title`, `abstract`, `srs`, `enabled`.
Import with `terraform import geoserver_wms_layer.roads acme/remote/roads`.
Destroying it also deletes its layer.

**`geoserver_wms_settings`, `geoserver_wfs_settings`, `geoserver_wcs_settings`**: service
settings, global (no `workspace`) or for one workspace (`workspace`, replace on change).
Common attributes: `enabled`, `title`, `abstract`, `maintainer`, `online_resource`, `fees`,
`access_constraints`, `keywords`, `srs` (advertised CRSs), `cite_compliant`, `verbose`,
`schema_base_url`. WMS adds `bbox_for_each_crs`, `interpolation`, `dynamic_styling_disabled`
and the limits `max_buffer`, `max_request_memory`, `max_rendering_time`,
`max_rendering_errors`; WFS adds `service_level`, `max_features`, `feature_bounding`,
`hits_ignore_max_features`, `canonical_schema_location`, `encode_feature_member`; WCS adds
`max_input_memory`, `max_output_memory`, `subsampling_enabled`, `gml_prefixing`, `lat_lon`.
Only the attributes written in the configuration are changed; the rest keep GeoServer's
value. Destroying the global settings only drops them from the state; destroying a
workspace's settings deletes them and the workspace falls back to the global ones. Import
with `terraform import geoserver_wms_settings.global global` or
`terraform import geoserver_wms_settings.acme workspaces/acme`.

The test and dev stacks mount the tiny fixtures in
[`test/testdata/stores`](test/testdata/stores) (`places.gpkg`, `places.shp`,
`dem.tif`, all EPSG:4326) at `/data/stores` inside GeoServer; the integration and
acceptance tests use them.

More in [`examples/`](examples).

## Development

Requirements: Go (see `go.mod`), Terraform CLI, Docker.

```sh
make build     # builds ./terraform-provider-geoserver
make test      # unit tests, no Docker
make testacc   # starts GeoServer in Docker, runs acceptance tests, tears it down
make testacc-all # the same, against every supported GeoServer version
make up / down # just start / stop the local stack: GeoServer (admin / geoserver) and seeded PostGIS
```

Tested against GeoServer **2.28.5, 2.25.4 and 2.24.4** (the
[`kartoza/geoserver`](https://hub.docker.com/r/kartoza/geoserver) image; the
newest Kartoza tags of the 2.25 and 2.24 lines), the most-used versions in public Docker
setups. CI runs the acceptance tests on each; `make testacc` uses 2.28.5 unless
`GEOSERVER_VERSION` is set, e.g. `GEOSERVER_VERSION=2.24.4 make testacc`.

Set `GEOSERVER_PORT` / `POSTGIS_PORT` if 8080 / 5432 are taken, e.g.
`GEOSERVER_PORT=18080 POSTGIS_PORT=15432 make testacc`.

To use a local build from Terraform, run `make install` and point Terraform at
it in `~/.terraformrc`:

```hcl
provider_installation {
  dev_overrides {
    "geoform-io/geoserver" = "/home/<you>/go/bin"
  }
  direct {}
}
```

### Layout

```
main.go                 provider entry point
internal/geoserver/     GeoServer REST API client (the only one)
internal/infrastructure/geoserver/  adapters from that client to the domain repositories
internal/provider/      Terraform provider, resources and acceptance tests
examples/               example configurations
```


Ver [development/release.md](development/release.md) para el proceso de releases.

## Stack de desarrollo (Kartoza + PostGIS)

Un único `docker-compose.yml`: GeoServer ([`kartoza/geoserver`](https://hub.docker.com/r/kartoza/geoserver),
2.28.5 por defecto) + PostGIS (`postgis/postgis:16-3.4`) en una red compose compartida. PostGIS se siembra con
`test/testdata/postgis/init.sql` (esquema `geodata`: `cities` puntos, `roads` líneas, `regions` polígonos;
SRID 4326 con índice GIST). Lo usan `make up`, `make testacc` y el desarrollo manual.

```sh
make up      # = docker compose up -d --wait; el primer arranque de GeoServer tarda ~1 min
# GeoServer: http://localhost:8080/geoserver  (admin / geoserver)
# PostGIS:   localhost:5432  (geouser / geopassword, base geoform)
make down    # parar y borrar datos
```

`GEOSERVER_VERSION`, `GEOSERVER_PORT` y `POSTGIS_PORT` cambian versión y puertos. Dentro de la red
compose, GeoServer ve la base como host `db`, puerto `5432`.

## Tests de integración (cliente REST de #2)

```sh
make test               # unitarios, sin Docker
make test-integration   # levanta docker-compose.test.yml, ejecuta go test -tags=integration y hace down -v
```

Cada ejecución de `make test-integration` usa un proyecto de compose único y puertos libres, y elimina
el stack siempre, así que varias ejecuciones en paralelo no se pisan. Los tests leen `GEOSERVER_URL`,
`GEOSERVER_USER` y `GEOSERVER_PASS` (los exporta `scripts/integration.sh`). Variables, tests de seguridad,
postura de seguridad de la CLI y limitaciones conocidas: [development/testing.md](development/testing.md).
`make stack-up` / `make stack-down` levantan/borran el stack de tests a mano.

## License

See [LICENSE](LICENSE).
