# Demo: adoptar un GeoServer existente

En cinco minutos y sin tocar nada tuyo: `make demo` levanta un GeoServer + PostGIS
efímeros con Docker, los configura **a mano** (con `curl`, como lo haría una persona) y
recorre el flujo de adopción:

| Paso | Qué hace | Resultado esperado |
|---|---|---|
| 1 | Crea workspace `demo`, datastore PostGIS y la capa `cities` con `curl` | un GeoServer "existente" |
| 2 | `geoform import` | genera `geoform.yaml` (sin contraseñas: pide `GEOFORM_DEMO_PG_PASSWORD`) |
| 3 | `geoform plan` | **exit 0, "Sin cambios"** |
| 4 | Cambia el título de la capa a mano y `geoform plan` | **exit 2**, señala `~ layer demo/pg/cities` |
| 5 | `geoform apply` y `geoform plan --prune` | vuelve a **exit 0** |

```sh
make demo        # requiere docker compose, go y curl
```

Cada paso se comprueba: si algo no se comporta como se describe, el script falla. Por eso
CI ejecuta esta misma demo (`demo` en `.github/workflows/ci.yml`): la demo no puede
quedar desactualizada sin que se note.

## Para tu propio GeoServer

```sh
export GEOSERVER_URL=https://gis.example.org/geoserver GEOSERVER_USERNAME=admin
export GEOSERVER_PASSWORD=...                     # mejor por entorno que por flag
geoform import --output geoform.yaml              # solo lee; no escribe nada en GeoServer
export GEOFORM_<WORKSPACE>_<DATASTORE>_PASSWORD=...   # una por datastore PostGIS
geoform plan --file geoform.yaml                  # debe decir "Sin cambios"
```

A partir de ahí `geoform.yaml` va a git y `plan` en CI detecta cualquier cambio manual.

## Si un `apply` falla a mitad

`apply` se detiene en el primer error y **no es atómico**: lo anterior queda aplicado. Es
seguro porque el plan se calcula siempre desde el estado real: corrige la causa y vuelve a
ejecutar `apply` (propondrá solo lo que falta). Está probado con fallos inyectados en cada
paso y contra GeoServer real (`TestApply_RecoversFromFailureAtEveryStep`,
`TestPrune_FailureNeverDeletesDeclaredResources`,
`TestIntegration_ApplyRecoversFromMidwayFailure`): tras un fallo, `--prune` nunca propone
borrar lo declarado y el reintento converge.
