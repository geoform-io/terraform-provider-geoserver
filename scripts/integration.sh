#!/usr/bin/env bash
# Ejecuta los integration tests contra un stack efímero y aislado.
#
# Cada ejecución usa un proyecto de compose único y puertos libres elegidos por
# Docker, así que varias ejecuciones en paralelo (workers, CI, devs) no se
# pisan. El stack se elimina siempre (también ante fallos o Ctrl-C) y se
# conserva el código de salida de go test.
#
# Variables (todas opcionales):
#   GEOFORM_IT_PROJECT            nombre del proyecto compose (por defecto único)
#   GEOFORM_IT_GEOSERVER_PORT     puerto fijo de GeoServer (por defecto: libre)
#   GEOFORM_IT_POSTGIS_PORT       puerto fijo de PostGIS   (por defecto: libre)
#   GEOFORM_IT_PKGS               paquetes a probar (por defecto ./internal/...)
#   GEOFORM_IT_RUN                filtro -run de go test
set -u
cd "$(dirname "$0")/.."

export COMPOSE_PROJECT_NAME="${GEOFORM_IT_PROJECT:-geoform-it-$$-$(date +%s)}"
# Definida pero vacía => Docker asigna un puerto libre.
export GEOFORM_TEST_GEOSERVER_PORT="${GEOFORM_IT_GEOSERVER_PORT-}"
export GEOFORM_TEST_POSTGIS_PORT="${GEOFORM_IT_POSTGIS_PORT-}"
compose=(docker compose -f docker-compose.test.yml)

down() { "${compose[@]}" down -v --remove-orphans >/dev/null 2>&1; }
trap 'down' EXIT
trap 'exit 130' INT TERM

echo "== proyecto compose: $COMPOSE_PROJECT_NAME"
if ! "${compose[@]}" up -d --wait --wait-timeout 300; then
  "${compose[@]}" logs --tail=50
  exit 1
fi

hostport=$("${compose[@]}" port geoserver 8080 | sed 's/.*://')
export GEOSERVER_URL="http://127.0.0.1:${hostport}/geoserver"
export GEOSERVER_USER="${GEOSERVER_USER:-admin}"
export GEOSERVER_PASS="${GEOSERVER_PASS:-geoserver}"
echo "== GeoServer en $GEOSERVER_URL"

# -p 1: todos los paquetes comparten el mismo GeoServer y se prueban en serie.
args=(-p 1 -count=1 -tags=integration -timeout 20m)
[ -n "${GEOFORM_IT_RUN:-}" ] && args+=(-run "$GEOFORM_IT_RUN")

# Vigilante de diagnóstico: si los tests pasan más de 12 s sin escribir nada
# (el cliente REST corta a los 30 s), pide a la JVM un volcado de hilos (SIGQUIT,
# sale en los logs del contenedor) para ver qué bloquea la petición. No basta con
# sondear GeoServer: durante el cuelgue sigue respondiendo a otras rutas. Un
# volcado de más es inocuo; se hacen como mucho 8.
test_log=$(mktemp)
watchdog() {
  local dumps=0
  while [ "$dumps" -lt 8 ]; do
    sleep 2
    if [ $(($(date +%s) - $(date -r "$test_log" +%s))) -gt 12 ]; then
      dumps=$((dumps + 1))
      echo "== [watchdog] tests parados más de 12 s: volcado de hilos $dumps" >&2
      "${compose[@]}" exec -T -u 0 geoserver sh -c 'for d in /proc/[0-9]*; do grep -q java "$d/cmdline" 2>/dev/null && kill -QUIT "${d#/proc/}" && break; done' >/dev/null 2>&1 || true
      sleep 10
    fi
  done
}

# Se compila antes para que la espera no cuente como tests parados.
# shellcheck disable=SC2086
go test "${args[@]}" -run '^$' ${GEOFORM_IT_PKGS:-./internal/...} >/dev/null || exit 1

touch "$test_log"
watchdog &
watchdog_pid=$!

# shellcheck disable=SC2086
go test "${args[@]}" ${GEOFORM_IT_PKGS:-./internal/...} -v 2>&1 | tee "$test_log"
rc=${PIPESTATUS[0]}
kill "$watchdog_pid" 2>/dev/null
rm -f "$test_log"
if [ "$rc" -ne 0 ]; then
  echo "== go test falló ($rc): logs de GeoServer (incluyen los volcados de hilos)"
  "${compose[@]}" logs --no-color --tail=30000 geoserver
fi
exit "$rc"
