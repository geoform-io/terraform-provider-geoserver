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

## Antes de publicar la 0.1 en el Registry de Terraform

Pendiente, y son decisiones de quien mantiene el repositorio (no se hacen desde CI):

1. **Nombre del repositorio.** El Registry (y el de OpenTofu) solo acepta repositorios
   llamados `terraform-provider-<nombre>`, p. ej. `neocaos/terraform-provider-geoserver`.
   El repo se llama `neocaos/terraform-provider-geoserver` y aloja también la CLI `geoform`;
   publicar el provider desde un repo propio y dejar `geoform` para la CLI.
2. **Clave GPG** en el secret `GPG_PRIVATE_KEY` (la release sin firma no sirve para el
   Registry) y su clave pública registrada en tu cuenta del Registry.
3. **Tag `v0.1.0`** una vez hechos los puntos anteriores (ver arriba). Sin Registry, la
   release de GitHub ya sirve para la CLI y para instalar el provider a mano.
