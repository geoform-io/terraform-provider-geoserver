package geoserver_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

func TestClient_ServiceSettings(t *testing.T) {
	var calls []string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch r.Method + " " + r.URL.Path {
		case "GET /geoserver/rest/services/wms/settings.json":
			io.WriteString(w, `{"wms":{"enabled":true,"name":"WMS","srs":{"string":"EPSG:4326"},"maxBuffer":25}}`)
		case "GET /geoserver/rest/services/wfs/workspaces/acme/settings.json":
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, "Service does not exist for workspace acme")
		case "GET /geoserver/rest/services/wcs/workspaces/acme/settings.json":
			// Algunas versiones responden con 500 a unos ajustes inexistentes.
			w.WriteHeader(http.StatusInternalServerError)
			io.WriteString(w, "No settings for workspace acme")
		case "GET /geoserver/rest/services/wcs/workspaces/broken/settings.json":
			w.WriteHeader(http.StatusInternalServerError)
			io.WriteString(w, "NullPointerException")
		case "PUT /geoserver/rest/services/wfs/workspaces/acme/settings":
			var env map[string]map[string]any
			if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
				t.Fatal(err)
			}
			s := env["wfs"]
			ws, _ := s["workspace"].(map[string]any)
			if s["title"] != "T" || s["maxFeatures"] != float64(10) || ws["name"] != "acme" {
				t.Errorf("cuerpo inesperado: %v", env)
			}
		case "DELETE /geoserver/rest/services/wfs/workspaces/acme/settings":
		default:
			t.Errorf("petición inesperada %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	})
	ctx := context.Background()

	s, err := client.GetServiceSettings(ctx, geoserver.ServiceWMS, "")
	if err != nil || s["name"] != "WMS" || s["maxBuffer"] != float64(25) {
		t.Fatalf("global: %v %v", s, err)
	}
	if _, err := client.GetServiceSettings(ctx, geoserver.ServiceWFS, "acme"); !geoserver.IsNotFound(err) {
		t.Errorf("404 debe satisfacer IsNotFound: %v", err)
	}
	if _, err := client.GetServiceSettings(ctx, geoserver.ServiceWCS, "acme"); !geoserver.IsNotFound(err) {
		t.Errorf("500 'No settings' debe satisfacer IsNotFound: %v", err)
	}
	if _, err := client.GetServiceSettings(ctx, geoserver.ServiceWCS, "broken"); err == nil || geoserver.IsNotFound(err) {
		t.Errorf("un 500 cualquiera no es un 404: %v", err)
	}
	err = client.PutServiceSettings(ctx, geoserver.ServiceWFS, "acme", geoserver.ServiceSettings{
		"title": "T", "maxFeatures": 10, "workspace": map[string]any{"name": "acme"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.DeleteServiceSettings(ctx, geoserver.ServiceWFS, "acme"); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 6 {
		t.Errorf("llamadas: %v", calls)
	}

	// Errores que no llegan a GeoServer.
	if err := client.DeleteServiceSettings(ctx, geoserver.ServiceWMS, ""); err == nil {
		t.Error("los ajustes globales no se pueden borrar")
	}
	if _, err := client.GetServiceSettings(ctx, "wmts", ""); err == nil {
		t.Error("servicio no soportado")
	}
	if err := client.PutServiceSettings(ctx, "csw", "", nil); err == nil {
		t.Error("servicio no soportado")
	}
	if len(calls) != 6 {
		t.Errorf("no debía haber más llamadas: %v", calls)
	}
}
