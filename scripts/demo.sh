#!/usr/bin/env bash
# Demo reproducible de geoform contra un GeoServer "existente" (configurado a mano):
#
#   1. importa su configuración a un YAML            (geoform import)
#   2. comprueba que el plan no propone cambios       (geoform plan -> exit 0)
#   3. cambia algo a mano en GeoServer (deriva)
#   4. detecta la deriva                              (geoform plan -> exit 2)
#   5. la corrige y vuelve a converger                (geoform apply, plan -> exit 0)
#
# Levanta GeoServer + PostGIS efímeros con Docker (proyecto compose único, puertos
# libres, se eliminan siempre al terminar). Cada paso se comprueba: si algo no sale
# como se describe, el script falla. Requisitos: docker compose, go, curl.
# Uso: make demo     (o: scripts/demo.sh)
set -euo pipefail
cd "$(dirname "$0")/.."

export COMPOSE_PROJECT_NAME="geoform-demo-$$-$(date +%s)"
export GEOFORM_TEST_GEOSERVER_PORT="" GEOFORM_TEST_POSTGIS_PORT=""   # vacío => puerto libre
compose=(docker compose -f docker-compose.test.yml)
work=$(mktemp -d)
cleanup() { "${compose[@]}" down -v --remove-orphans >/dev/null 2>&1 || true; rm -rf "$work"; }
trap cleanup EXIT
trap 'exit 130' INT TERM

step() { printf '\n\033[1m== %s\033[0m\n' "$*"; }
fail() { printf '\033[31mFALLO: %s\033[0m\n' "$*" >&2; exit 1; }

step "Compilando geoform"
go build -o "$work/geoform" ./cmd/geoform
geoform() { "$work/geoform" "$@"; }

step "Arrancando GeoServer + PostGIS (la primera vez tarda ~1 min)"
"${compose[@]}" up -d --wait --wait-timeout 300 >/dev/null
port=$("${compose[@]}" port geoserver 8080 | sed 's/.*://')
export GEOSERVER_URL="http://127.0.0.1:${port}/geoserver"
export GEOSERVER_USERNAME=admin GEOSERVER_PASSWORD=geoserver
rest() { curl -fsS -u "$GEOSERVER_USERNAME:$GEOSERVER_PASSWORD" -H 'Content-Type: application/json' "$@"; }
echo "GeoServer en $GEOSERVER_URL"

step "1/5  Un GeoServer 'existente', configurado a mano (workspace, datastore PostGIS y una capa)"
rest -X POST "$GEOSERVER_URL/rest/workspaces" -d '{"workspace":{"name":"demo"}}' >/dev/null
rest -X POST "$GEOSERVER_URL/rest/workspaces/demo/datastores" -d '{"dataStore":{"name":"pg","connectionParameters":{"entry":[
  {"@key":"dbtype","$":"postgis"},{"@key":"host","$":"db"},{"@key":"port","$":"5432"},{"@key":"database","$":"geoform"},
  {"@key":"schema","$":"geodata"},{"@key":"user","$":"geouser"},{"@key":"passwd","$":"geopassword"}]}}}' >/dev/null
rest -X POST "$GEOSERVER_URL/rest/workspaces/demo/datastores/pg/featuretypes" \
  -d '{"featureType":{"name":"cities","nativeName":"cities","title":"Ciudades","srs":"EPSG:4326"}}' >/dev/null
echo "demo/pg/cities creada con curl"

step "2/5  geoform import: GeoServer -> YAML"
geoform import --output "$work/geoform.yaml" --workspace demo
cat "$work/geoform.yaml"
# Las contraseñas nunca se leen de GeoServer: el YAML pide una variable de entorno.
export GEOFORM_DEMO_PG_PASSWORD=geopassword

step "3/5  geoform plan: el YAML importado describe el servidor tal cual (sin cambios)"
geoform plan --file "$work/geoform.yaml" || fail "se esperaba 'sin cambios' (exit 0) justo tras importar"

step "4/5  Alguien cambia el título de la capa a mano en GeoServer"
rest -X PUT "$GEOSERVER_URL/rest/workspaces/demo/datastores/pg/featuretypes/cities" \
  -d '{"featureType":{"title":"Cambiado a mano"}}' >/dev/null
set +e
out=$(geoform plan --file "$work/geoform.yaml"); code=$?
set -e
echo "$out"
[ "$code" -eq 2 ] || fail "se esperaba exit 2 (hay deriva), fue $code"
echo "$out" | grep -q '~ layer demo/pg/cities' || fail "el plan no señala la capa modificada"

step "5/5  geoform apply devuelve el servidor al estado del YAML"
geoform apply --file "$work/geoform.yaml" --auto-approve
geoform plan --file "$work/geoform.yaml" --prune || fail "tras el apply el plan debería estar vacío"

printf '\n\033[32mDemo completada: import -> plan sin cambios -> deriva detectada -> corregida.\033[0m\n'
