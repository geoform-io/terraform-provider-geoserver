# Releases

Las releases se generan con [GoReleaser](https://goreleaser.com) desde GitHub
Actions (`.github/workflows/release.yml`) al empujar un tag `vX.Y.Z`.

```sh
git tag v0.1.0
git push origin v0.1.0
```

## Artefactos

Para linux, darwin y windows (amd64 y arm64):

| Artefacto | Contenido |
|-----------|-----------|
| `geoform-cli_<versión>_<os>-<arch>.tar.gz` (`.zip` en windows) | CLI `geoform` |
| `geoform-cli_<versión>_checksums.txt` | checksums del CLI |
| `terraform-provider-geoserver_<versión>_<os>_<arch>.zip` | provider de Terraform |
| `terraform-provider-geoserver_<versión>_manifest.json` | manifiesto del registry (protocolo 6) |
| `terraform-provider-geoserver_<versión>_SHA256SUMS` | checksums de los zips del provider y del manifiesto |
| `terraform-provider-geoserver_<versión>_SHA256SUMS.sig` | firma GPG (solo si hay clave configurada) |

El Registry de Terraform elige el binario de cada plataforma por el sufijo `_<os>_<arch>`
de los ficheros de la release, así que solo los zips del provider pueden llevarlo: el CLI usa
`<os>-<arch>` y queda fuera de `SHA256SUMS`.

## Firma GPG

El registry público de Terraform exige `SHA256SUMS` firmado. Define el secret
`GPG_PRIVATE_KEY` (clave privada ASCII-armored, sin passphrase) y la release se
firmará; sin él se publica sin firma.

## Probar en local

```sh
goreleaser release --snapshot --clean --skip=sign,publish
```

## Publicar en el Registry de Terraform (checklist)

Hecho en el código (verificado en CI, `make docs` y `goreleaser --snapshot`):
módulo `github.com/geoform-io/terraform-provider-geoserver`, `docs/` generada con
tfplugindocs, `terraform-registry-manifest.json`, zips `terraform-provider-geoserver_<v>_<os>_<arch>.zip`
y `terraform-provider-geoserver_<v>_SHA256SUMS` (+ `.sig` si hay clave).

Pendiente, requiere tu cuenta de GitHub y del Registry (namespace `geoform-io`):

1. **Transferir el repo** a la organización pública `geoform-io` (GitHub → Settings → General →
   Danger Zone → Transfer ownership).
2. **Renombrar el repo** a `terraform-provider-geoserver` (Settings → General → Repository name).
   Es obligatorio: el Registry solo acepta `terraform-provider-<nombre>`. GitHub redirige los
   nombres antiguos. Después: `git remote set-url origin git@github.com:geoform-io/terraform-provider-geoserver.git`.
3. **Clave GPG**: ejecuta `scripts/setup-signing.sh` en tu máquina *después* de la transferencia
   (genera la clave, guarda el secret `GPG_PRIVATE_KEY` en `geoform-io/terraform-provider-geoserver`
   y te imprime la pública). Pega la pública en registry.terraform.io → Settings → Signing Keys,
   eligiendo el namespace `geoform-io`. No la generes en un entorno efímero.
4. **Integrar la rama en `main`** (el tag debe apuntar a un commit con el módulo
   `github.com/geoform-io/terraform-provider-geoserver`, `.goreleaser.yaml` y `docs/`).
5. **Tag**: `git tag v0.1.0 && git push origin v0.1.0`. El workflow `Release` crea la release de
   GitHub firmada (no draft), con los zips, `SHA256SUMS`, `.sig` y el manifiesto.
6. **Alta**: registry.terraform.io → Publish → Provider → organización `geoform-io` → elige
   `geoform-io/terraform-provider-geoserver`. El Registry instala un webhook y publica cada tag
   `vX.Y.Z` posterior solo. (OpenTofu: alta aparte en su registry, con el mismo repo y la misma firma.)
7. Tras publicar: `source = "geoform-io/geoserver"` en `required_providers` (ya es lo que dicen los
   ejemplos y el README).
