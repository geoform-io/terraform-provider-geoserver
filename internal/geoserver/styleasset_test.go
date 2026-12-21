package geoserver_test

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"testing"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

func TestValidStyleAssetName(t *testing.T) {
	for name, ok := range map[string]bool{
		"marker.png": true, "icons/marker.png": true, "fonts/a b.ttf": true,
		"": false, "/abs.png": false, "dir/": false, "../x.png": false, "a/../b.png": false, "a//b.png": false,
		`a\b.png`: false, "estilo.sld": false, "estilo.XML": false, "x.css": false,
	} {
		if err := geoserver.ValidStyleAssetName(name); (err == nil) != ok {
			t.Errorf("%q: err=%v, want ok=%t", name, err, ok)
		}
	}
}

func TestClient_StyleAsset(t *testing.T) {
	var calls []string
	var put []byte
	var putType string
	client := newRawClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.EscapedPath()+"?"+r.URL.RawQuery)
		switch r.Method {
		case http.MethodPut:
			put, _ = io.ReadAll(r.Body)
			putType = r.Header.Get("Content-Type")
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			if r.URL.RawQuery == "operation=default" {
				io.WriteString(w, `{"ResourceDirectory":{"name":"styles","children":{"child":[
{"name":"a.png"},{"name":"rojo.sld"},{"name":"rojo.xml"},{"name":"icons"},{"name":"b.svg"}]}}}`)
				return
			}
			w.Write([]byte{0x89, 'P', 'N', 'G'})
		}
	})
	ctx := context.Background()
	if err := client.PutStyleAsset(ctx, "acme", "icons/a b.png", []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(put, []byte{1, 2, 3}) || putType != "image/png" {
		t.Errorf("PUT body=%v type=%q", put, putType)
	}
	got, err := client.GetStyleAsset(ctx, "acme", "a.png")
	if err != nil || string(got[1:]) != "PNG" {
		t.Fatalf("get: %q %v", got, err)
	}
	if err := client.DeleteStyleAsset(ctx, "acme", "a.png"); err != nil {
		t.Fatal(err)
	}
	names, err := client.ListStyleAssets(ctx, "acme")
	if err != nil || !reflect.DeepEqual(names, []string{"a.png", "b.svg"}) {
		t.Fatalf("list = %v %v", names, err)
	}
	want := []string{
		"PUT /geoserver/rest/resource/workspaces/acme/styles/icons/a%20b.png?",
		"GET /geoserver/rest/resource/workspaces/acme/styles/a.png?",
		"DELETE /geoserver/rest/resource/workspaces/acme/styles/a.png?",
		"GET /geoserver/rest/resource/workspaces/acme/styles?operation=default",
	}
	assertCalls(t, calls, want)

	// Nombres inválidos no llegan a la red.
	if err := client.PutStyleAsset(ctx, "acme", "../x.png", nil); err == nil {
		t.Error("se esperaba error con ruta ..")
	}
	if len(calls) != len(want) {
		t.Errorf("una ruta inválida generó una petición: %q", calls)
	}
}

func TestClient_ListStyleAssets_NoDirectory(t *testing.T) {
	client := newRawClient(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	names, err := client.ListStyleAssets(context.Background(), "acme")
	if err != nil || len(names) != 0 {
		t.Fatalf("list = %v %v", names, err)
	}
}

func TestClient_ListStyleAssets_XML(t *testing.T) {
	client := newRawClient(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><ResourceDirectory name="styles"><parent><path>/workspaces/acme</path></parent>
<children><child><name>a.png</name><link href="x" rel="alternate"/></child><child><name>rojo.sld</name></child><child><name>icons</name></child></children></ResourceDirectory>`)
	})
	names, err := client.ListStyleAssets(context.Background(), "acme")
	if err != nil || !reflect.DeepEqual(names, []string{"a.png"}) {
		t.Fatalf("list = %v %v", names, err)
	}
}

func TestClient_ListStyleAssets_HTML(t *testing.T) {
	client := newRawClient(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<!DOCTYPE html><html><body><ul><li>Name: 'styles'</li>
<li>Parent: <a href="http://h/rest/resource/workspaces/acme">workspaces/acme</a></li>
<li>Children:<ul>
<li><a href="http://h/rest/resource/workspaces/acme/styles/flat.png">flat.png</a></li>
<li><a href="http://h/x/icons">icons</a></li>
<li><a href="http://h/x/marker.sld">marker.sld</a></li>
<li><a href="http://h/x/a&amp;b.svg">a&amp;b.svg</a></li>
</ul></li></ul></body></html>`)
	})
	names, err := client.ListStyleAssets(context.Background(), "acme")
	if err != nil || !reflect.DeepEqual(names, []string{"flat.png", "a&b.svg"}) {
		t.Fatalf("list = %v %v", names, err)
	}
}
