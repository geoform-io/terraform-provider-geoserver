package geoserver_test

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

func TestClient_GetLayer(t *testing.T) {
	// El enlace usa una proxy base URL distinta de la que usa el cliente.
	const href = "https://mapas.example.org/publico/rest/workspaces/acme/datastores/mi%20pg/featuretypes/roads.json"
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/geoserver/rest/layers/acme:roads.json":
			fmt.Fprintf(w, `{"layer":{"name":"roads","type":"VECTOR","defaultStyle":{"name":"acme:rojo"},
				"resource":{"@class":"featureType","name":"acme:roads","href":%q}}}`, href)
		case "/geoserver/rest/workspaces/acme/datastores/mi%20pg/featuretypes/roads.json":
			fmt.Fprint(w, `{"featureType":{"name":"roads","nativeName":"t_roads","srs":"EPSG:25830","enabled":true,
				"latLonBoundingBox":{"minx":-1,"maxx":2,"miny":40,"maxy":41,"crs":"EPSG:4326"},
				"store":{"@class":"dataStore","name":"acme:mi pg"}}}`)
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	l, err := client.GetLayer(context.Background(), "acme", "roads")
	if err != nil {
		t.Fatal(err)
	}
	if l.Type != "VECTOR" || l.Store != "mi pg" || l.Resource.NativeName != "t_roads" || !l.Resource.Enabled {
		t.Errorf("layer = %+v", l)
	}
	if want := (&geoserver.StyleRef{Name: "rojo", Workspace: "acme"}); !reflect.DeepEqual(l.DefaultStyle, want) {
		t.Errorf("default style = %+v", l.DefaultStyle)
	}
	if b := l.Resource.LatLonBBox; b == nil || b.MinX != -1 || b.MaxY != 41 || l.Resource.NativeBBox != nil {
		t.Errorf("bboxes = %+v, %+v", b, l.Resource.NativeBBox)
	}
}

func TestClient_GetLayer_unexpectedHref(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"layer":{"name":"roads","resource":{"href":"http://h/otra/cosa.json"}}}`)
	})
	if _, err := client.GetLayer(context.Background(), "acme", "roads"); err == nil || geoserver.IsNotFound(err) {
		t.Errorf("err = %v, want a non-404 error", err)
	}
}

// Las rutas globales de GeoServer también encuentran objetos de un workspace.
func TestClient_globalLookupRejectsWorkspaceObjects(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/geoserver/rest/layergroups/g.json":
			fmt.Fprint(w, `{"layerGroup":{"name":"g","workspace":{"name":"acme"},"publishables":{"published":""}}}`)
		case "/geoserver/rest/styles/s.json":
			fmt.Fprint(w, `{"style":{"name":"s","workspace":{"name":"acme"},"format":"sld"}}`)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	if _, err := client.GetLayerGroup(context.Background(), "", "g"); !geoserver.IsNotFound(err) {
		t.Errorf("layer group err = %v, want not found", err)
	}
	if _, err := client.GetStyle(context.Background(), "", "s"); !geoserver.IsNotFound(err) {
		t.Errorf("style err = %v, want not found", err)
	}
}

func TestClient_GetLayerGroup_members(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"layerGroup":{"name":"g","publishables":{"published":[
			{"@type":"layer","name":"acme:a"},{"@type":"layerGroup","name":"base"}]}}}`)
	})
	g, err := client.GetLayerGroup(context.Background(), "", "g")
	if err != nil {
		t.Fatal(err)
	}
	want := []geoserver.LayerGroupMember{
		{Type: geoserver.MemberLayer, Name: "acme:a"}, {Type: geoserver.MemberLayerGroup, Name: "base"},
	}
	if !reflect.DeepEqual(g.Members, want) {
		t.Errorf("members = %+v", g.Members)
	}
}
