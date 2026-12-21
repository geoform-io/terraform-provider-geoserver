//go:build integration

package cli_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gs "github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
	"github.com/geoform-io/terraform-provider-geoserver/internal/infrastructure/cli"
	"github.com/geoform-io/terraform-provider-geoserver/internal/testenv"
)

const recoveryWS = "geoform_cli_recovery_it"

// recoveryConfig: %[1]s es el estilo de cities y %[2]s un bloque extra de capas.
const recoveryConfig = `
workspaces:
  - name: ` + recoveryWS + `
    styles:
      - name: rojo
        file: styles/rojo.sld
    layergroups:
      - name: base
        layers: [regions, cities]
    datastores:
      - name: postgis
        host: db
        port: 5432
        database: geoform
        schema: geodata
        user: geouser
        password: geopassword
        layers:
          - name: cities
            srs: EPSG:4326
            style: %s
          - name: regions
            srs: EPSG:4326
            style: polygon
%s`

// TestIntegration_ApplyRecoversFromMidwayFailure comprueba contra un GeoServer
// real que un apply que falla a mitad se puede reintentar: lo aplicado antes
// del error se conserva, el nuevo plan propone solo lo que falta y nunca borra
// recursos declarados, ni siquiera con --prune.
func TestIntegration_ApplyRecoversFromMidwayFailure(t *testing.T) {
	ctx := context.Background()
	url, user, pass := testenv.URL(), testenv.User(), testenv.Pass()
	client := gs.NewClient(url, user, pass)
	cleanup := func() { _ = client.DeleteWorkspace(ctx, recoveryWS, true) }
	cleanup()
	t.Cleanup(cleanup)

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "styles"), 0o750); err != nil {
		t.Fatal(err)
	}
	sld, err := os.ReadFile("../../../test/testdata/sld/point_red.sld")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "styles", "rojo.sld"), sld, 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "geoform.yaml")
	writeCfg := func(citiesStyle, extra string) {
		t.Helper()
		cfg := strings.Replace(strings.Replace(recoveryConfig, "%s", citiesStyle, 1), "%s", extra, 1)
		if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) (int, string) {
		t.Helper()
		var out, errOut bytes.Buffer
		full := append(args, "--file", path, "--server", url, "--user", user, "--password", pass)
		code := cli.Run(cli.Env{Args: full, Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut,
			Getenv: func(string) string { return "" }, NewReconciler: cli.GeoServerReconciler})
		t.Logf("geoform %s -> %d\n%s%s", strings.Join(args, " "), code, out.String(), errOut.String())
		return code, out.String() + errOut.String()
	}
	converged := func(what string) {
		t.Helper()
		if code, out := run("plan", "--prune"); code != cli.ExitOK || !strings.Contains(out, "Sin cambios") {
			t.Fatalf("%s: no converge (code %d)", what, code)
		}
	}

	// Fallo 1: el estilo global de cities no existe. El feature type se crea y
	// falla el segundo paso (asignar el estilo), así que "cities" queda a medias.
	writeCfg("estilo_que_no_existe", "")
	if code, out := run("apply", "--auto-approve"); code != cli.ExitError || !strings.Contains(out, "vuelve a ejecutar apply") {
		t.Fatalf("el apply debía fallar a mitad, code=%d", code)
	}
	if ok, _ := client.LayerExists(ctx, recoveryWS, "cities"); !ok {
		t.Fatal("la capa cities debía haberse creado antes del fallo (apply no es atómico)")
	}

	// Con --prune, lo declarado nunca se propone borrar tras el fallo.
	_, out := run("plan", "--prune")
	for _, declared := range []string{"cities", "regions", "base", "rojo", "postgis"} {
		if strings.Contains(out, "- layer "+recoveryWS+"/postgis/"+declared) {
			t.Fatalf("--prune propone borrar lo declarado (%s):\n%s", declared, out)
		}
	}

	// Se corrige la configuración y se reintenta: converge.
	writeCfg("rojo", "")
	if code, _ := run("apply", "--auto-approve"); code != cli.ExitOK {
		t.Fatalf("el reintento debía completar, code=%d", code)
	}
	converged("tras el reintento")
	if ref, _ := client.GetLayerDefaultStyle(ctx, recoveryWS, "cities"); ref == nil || ref.Name != "rojo" {
		t.Fatalf("estilo de cities tras la recuperación: %+v", ref)
	}

	// Fallo 2: una capa nueva apunta a una tabla que no existe. Lo anterior no
	// se toca y, al quitarla, --prune limpia cualquier resto que GeoServer dejara.
	writeCfg("rojo", `          - name: fantasma
            table: tabla_que_no_existe
            srs: EPSG:4326
`)
	if code, _ := run("apply", "--auto-approve"); code != cli.ExitError {
		t.Fatalf("la capa sobre una tabla inexistente debía fallar, code=%d", code)
	}
	for _, name := range []string{"cities", "regions"} {
		if ok, _ := client.LayerExists(ctx, recoveryWS, name); !ok {
			t.Fatalf("la capa declarada %s desapareció tras un apply fallido", name)
		}
	}
	writeCfg("rojo", "")
	if code, _ := run("apply", "--prune", "--auto-approve"); code != cli.ExitOK {
		t.Fatalf("apply --prune tras quitar la capa fallida debía completar, code=%d", code)
	}
	converged("tras limpiar con --prune")
}
