//go:build integration

package geoserver_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
	"github.com/geoform-io/terraform-provider-geoserver/internal/testenv"
)

// Ciclo de vida de los ajustes por workspace de WMS, WFS y WCS contra un
// GeoServer real, y formato de las listas (un elemento, varios, vacía).
func TestIntegration_ServiceSettings(t *testing.T) {
	ctx := context.Background()
	client := geoserver.NewClient(testenv.URL(), testenv.User(), testenv.Pass())
	const ws = "geoform_it_services"
	cleanup := func() { _ = client.DeleteWorkspace(ctx, ws, true) }
	cleanup()
	t.Cleanup(cleanup)
	if err := client.CreateWorkspace(ctx, geoserver.Workspace{Name: ws}); err != nil {
		t.Fatal(err)
	}

	for _, svc := range []geoserver.Service{geoserver.ServiceWMS, geoserver.ServiceWFS, geoserver.ServiceWCS} {
		t.Run(string(svc), func(t *testing.T) {
			if _, err := client.GetServiceSettings(ctx, svc, ws); !geoserver.IsNotFound(err) {
				t.Fatalf("sin ajustes propios se esperaba 404: %v", err)
			}
			global, err := client.GetServiceSettings(ctx, svc, "")
			if err != nil {
				t.Fatal(err)
			}

			// Se crean a partir de una copia de los globales.
			doc, _ := client.GetServiceSettings(ctx, svc, "")
			delete(doc, "id")
			doc["workspace"] = map[string]any{"name": ws}
			doc["title"] = "IT " + string(svc)
			doc["enabled"] = false
			doc["srs"] = map[string]any{"string": []string{"EPSG:4326", "EPSG:3857"}}
			doc["keywords"] = map[string]any{"string": []string{"uno"}}
			if err := client.PutServiceSettings(ctx, svc, ws, doc); err != nil {
				t.Fatal(err)
			}
			got, err := client.GetServiceSettings(ctx, svc, ws)
			if err != nil {
				t.Fatal(err)
			}
			if got["title"] != "IT "+string(svc) || got["enabled"] != false {
				t.Errorf("ajustes guardados: %v", got)
			}
			if !reflect.DeepEqual(got["srs"], map[string]any{"string": []any{"EPSG:4326", "EPSG:3857"}}) {
				t.Errorf("srs: %#v", got["srs"])
			}
			// Una lista de un elemento vuelve como cadena.
			if !reflect.DeepEqual(got["keywords"], map[string]any{"string": "uno"}) {
				t.Errorf("keywords: %#v", got["keywords"])
			}

			// Actualizar: una lista vacía borra los elementos.
			got["srs"] = map[string]any{"string": []string{}}
			if err := client.PutServiceSettings(ctx, svc, ws, got); err != nil {
				t.Fatal(err)
			}
			got, err = client.GetServiceSettings(ctx, svc, ws)
			if err != nil {
				t.Fatal(err)
			}
			if srs, ok := got["srs"]; ok && !reflect.DeepEqual(srs, map[string]any{}) && srs != "" {
				t.Errorf("srs debía quedar vacío: %#v", srs)
			}

			// Los globales no cambian.
			after, err := client.GetServiceSettings(ctx, svc, "")
			if err != nil {
				t.Fatal(err)
			}
			if after["title"] != global["title"] || after["enabled"] != global["enabled"] {
				t.Errorf("los ajustes globales cambiaron: %v -> %v", global, after)
			}

			if err := client.DeleteServiceSettings(ctx, svc, ws); err != nil {
				t.Fatal(err)
			}
			if _, err := client.GetServiceSettings(ctx, svc, ws); !geoserver.IsNotFound(err) {
				t.Fatalf("tras borrar se esperaba 404: %v", err)
			}
		})
	}
}
