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
| `geoform_<versión>_<os>_<arch>.tar.gz` (`.zip` en windows) | CLI `geoform` |
| `terraform-provider-geoserver_<versión>_<os>_<arch>.zip` | provider de Terraform |
| `terraform-provider-geoserver_<versión>_SHA256SUMS` | checksums de todos los artefactos |
| `terraform-provider-geoserver_<versión>_SHA256SUMS.sig` | firma GPG (solo si hay clave configurada) |
| `terraform-registry-manifest.json` | manifiesto del registry (protocolo 6) |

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
módulo `github.com/neocaos/terraform-provider-geoserver`, `docs/` generada con
tfplugindocs, `terraform-registry-manifest.json`, zips `terraform-provider-geoserver_<v>_<os>_<arch>.zip`
y `terraform-provider-geoserver_<v>_SHA256SUMS` (+ `.sig` si hay clave).

Pendiente, requiere tu cuenta de GitHub y del Registry:

1. **Renombrar el repo** a `terraform-provider-geoserver` (GitHub → Settings → General →
   Repository name). Es obligatorio: el Registry solo acepta `terraform-provider-<nombre>`.
   GitHub redirige el nombre antiguo. Después: `git remote set-url origin git@github.com:neocaos/terraform-provider-geoserver.git`.
2. **Integrar la rama en `main`** (el tag debe apuntar a un commit con `.goreleaser.yaml` y `docs/`).
3. **Clave GPG**: `gpg --quick-generate-key "Geoform releases" rsa4096 sign 2y`, exporta la privada
   (`gpg --armor --export-secret-keys <id>`) al secret `GPG_PRIVATE_KEY` del repo, y la **pública**
   (`gpg --armor --export <id>`) en registry.terraform.io → User Settings → Signing Keys.
4. **Tag**: `git tag v0.1.0 && git push origin v0.1.0`. El workflow `Release` crea la release de
   GitHub firmada (no draft), con los zips, `SHA256SUMS`, `.sig` y el manifiesto.
5. **Alta**: registry.terraform.io → Publish → Provider → elige `neocaos/terraform-provider-geoserver`.
   El Registry instala un webhook y publica cada tag `vX.Y.Z` posterior solo. (OpenTofu:
   alta aparte en su registry, con el mismo repo y la misma firma.)
6. Tras publicar: `source = "neocaos/geoserver"` en `required_providers` (ya es lo que dicen los
   ejemplos y el README).
