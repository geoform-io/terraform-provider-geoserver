#!/usr/bin/env bash
# Prepara la firma de releases que exige el Registry de Terraform:
#   1. genera una clave GPG de firma (sin passphrase: el workflow Release la importa en CI),
#   2. guarda la privada como secret GPG_PRIVATE_KEY del repositorio (gh secret set),
#   3. imprime la pública, que hay que pegar en registry.terraform.io -> User Settings -> Signing Keys.
#
# Ejecútalo EN TU MÁQUINA (la clave privada no debe generarse en un entorno efímero):
#   gh auth login            # con permiso para escribir secrets del repo
#   scripts/setup-signing.sh [owner/repo]
#
# Si ya tienes una clave de firma, exporta KEY_ID=<id> y se reutiliza en vez de crear otra.
set -euo pipefail

repo="${1:-geoform-io/terraform-provider-geoserver}"
command -v gpg >/dev/null || { echo "Falta gpg" >&2; exit 1; }
command -v gh  >/dev/null || { echo "Falta gh (GitHub CLI)" >&2; exit 1; }

if [ -z "${KEY_ID:-}" ]; then
  email="$(git config user.email || true)"
  [ -n "$email" ] || { echo "Define git config user.email (se usa como identidad de la clave)" >&2; exit 1; }
  uid="Geoform releases <$email>"
  echo "== Generando clave RSA 4096 para: $uid (caduca en 2 años)"
  gpg --batch --pinentry-mode loopback --passphrase '' --quick-generate-key "$uid" rsa4096 sign 2y
  KEY_ID="$(gpg --list-secret-keys --with-colons "$uid" | awk -F: '/^fpr/ {print $10; exit}')"
fi
echo "== Clave: $KEY_ID"

echo "== Guardando la privada como secret GPG_PRIVATE_KEY de $repo"
gpg --batch --pinentry-mode loopback --passphrase '' --armor --export-secret-keys "$KEY_ID" \
  | gh secret set GPG_PRIVATE_KEY --repo "$repo"

echo
echo "== Clave PÚBLICA: pégala en https://registry.terraform.io/settings/gpg-keys (New GPG Key; ASCII armor)"
echo "   Namespace: ${repo%%/*}"
echo
gpg --armor --export "$KEY_ID"
echo
echo "Haz copia de seguridad de la privada FUERA de este equipo:"
echo "   gpg --armor --export-secret-keys $KEY_ID > geoform-release-key.asc   # guárdala en un gestor de secretos"
