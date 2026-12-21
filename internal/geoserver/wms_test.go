package geoserver_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

func TestClient_WMSStore(t *testing.T) {
	var calls []string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		switch r.Method {
		case http.MethodGet:
			if r.URL.Path == "/geoserver/rest/workspaces/acme/wmsstores.json" {
				io.WriteString(w, `{"wmsStores":{"wmsStore":[{"name":"a"},{"name":"b"}]}}`)
				return
			}
			io.WriteString(w, `{"wmsStore":{"name":"remote","type":"WMS","enabled":true,"capabilitiesURL":"http://r/wms?request=GetCapabilities","maxConnections":6}}`)
		case http.MethodPost:
			var env struct {
				WMSStore map[string]any `json:"wmsStore"`
			}
			if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
				t.Fatal(err)
			}
			s := env.WMSStore
			ws, _ := s["workspace"].(map[string]any)
			if s["name"] != "remote" || s["type"] != "WMS" || s["capabilitiesURL"] != "http://r/wms?request=GetCapabilities" ||
				s["password"] != "pw" || ws["name"] != "acme" {
				t.Errorf("cuerpo inesperado: %+v", s)
			}
			if _, ok := s["maxConnections"]; ok {
				t.Errorf("maxConnections=0 no debe enviarse: %+v", s)
			}
			w.WriteHeader(http.StatusCreated)
		}
	})
	ctx := context.Background()
	s, err := client.GetWMSStore(ctx, "acme", "remote")
	if err != nil || s.CapabilitiesURL != "http://r/wms?request=GetCapabilities" || s.MaxConnections != 6 || s.Type != "WMS" {
		t.Fatalf("get: %+v %v", s, err)
	}
	err = client.CreateWMSStore(ctx, "acme", geoserver.WMSStore{
		Name: "remote", Type: geoserver.WMSStoreType, Enabled: true,
		CapabilitiesURL: "http://r/wms?request=GetCapabilities", Password: "pw",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.UpdateWMSStore(ctx, "acme", "remote", geoserver.WMSStore{Name: "remote"}); err != nil {
		t.Fatal(err)
	}
	if err := client.DeleteWMSStore(ctx, "acme", "remote", false); err != nil {
		t.Fatal(err)
	}
	names, err := client.ListWMSStores(ctx, "acme")
	if err != nil || len(names) != 2 || names[1] != "b" {
		t.Fatalf("list: %v %v", names, err)
	}
	want := []string{
		"GET /geoserver/rest/workspaces/acme/wmsstores/remote.json?quietOnNotFound=true",
		"POST /geoserver/rest/workspaces/acme/wmsstores?",
		"PUT /geoserver/rest/workspaces/acme/wmsstores/remote?",
		"DELETE /geoserver/rest/workspaces/acme/wmsstores/remote?recurse=false",
		"GET /geoserver/rest/workspaces/acme/wmsstores.json?",
	}
	assertCalls(t, calls, want)
}

func TestClient_WMSLayer(t *testing.T) {
	var calls []string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		switch r.Method {
		case http.MethodGet:
			if r.URL.Path == "/geoserver/rest/workspaces/acme/wmsstores/remote/wmslayers.json" {
				io.WriteString(w, `{"wmsLayers":{"wmsLayer":{"name":"only"}}}`)
				return
			}
			io.WriteString(w, `{"wmsLayer":{"name":"roads","nativeName":"topp:roads","title":"Roads","srs":"EPSG:4326","enabled":true}}`)
		case http.MethodPost:
			var env struct {
				WMSLayer geoserver.WMSLayer `json:"wmsLayer"`
			}
			if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
				t.Fatal(err)
			}
			if env.WMSLayer.Name != "roads" || env.WMSLayer.NativeName != "topp:roads" {
				t.Errorf("cuerpo inesperado: %+v", env.WMSLayer)
			}
			w.WriteHeader(http.StatusCreated)
		}
	})
	ctx := context.Background()
	l, err := client.GetWMSLayer(ctx, "acme", "remote", "roads")
	if err != nil || l.NativeName != "topp:roads" || l.Title != "Roads" {
		t.Fatalf("get: %+v %v", l, err)
	}
	if err := client.CreateWMSLayer(ctx, "acme", "remote", geoserver.WMSLayer{Name: "roads", NativeName: "topp:roads", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := client.UpdateWMSLayer(ctx, "acme", "remote", "roads", geoserver.WMSLayer{Name: "roads"}); err != nil {
		t.Fatal(err)
	}
	if err := client.DeleteWMSLayer(ctx, "acme", "remote", "roads", true); err != nil {
		t.Fatal(err)
	}
	names, err := client.ListWMSLayers(ctx, "acme", "remote")
	if err != nil || len(names) != 1 || names[0] != "only" {
		t.Fatalf("list: %v %v", names, err)
	}
	want := []string{
		"GET /geoserver/rest/workspaces/acme/wmsstores/remote/wmslayers/roads.json?quietOnNotFound=true",
		"POST /geoserver/rest/workspaces/acme/wmsstores/remote/wmslayers?",
		"PUT /geoserver/rest/workspaces/acme/wmsstores/remote/wmslayers/roads?",
		"DELETE /geoserver/rest/workspaces/acme/wmsstores/remote/wmslayers/roads?recurse=true",
		"GET /geoserver/rest/workspaces/acme/wmsstores/remote/wmslayers.json?",
	}
	assertCalls(t, calls, want)
}

func assertCalls(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("calls = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("calls = %q, want %q", got, want)
		}
	}
}
