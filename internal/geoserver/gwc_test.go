package geoserver_test

import (
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

// newGWCTestClient es como newTestClient pero sin exigir Accept JSON: la API de
// GeoWebCache se usa en XML.
func newGWCTestClient(t *testing.T, handler http.HandlerFunc) *geoserver.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "admin" || pass != "secret" {
			t.Errorf("expected basic auth admin/secret, got %q/%q (ok=%t)", user, pass, ok)
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	return geoserver.NewClient(server.URL+"/geoserver/rest", "admin", "secret")
}

// Respuesta real (recortada) de GeoServer 2.28 con elementos que el cliente
// no modela y que deben sobrevivir a un GET + PUT.
const gwcLayerXML = `<GeoServerLayer>
  <id>LayerInfoImpl-123</id>
  <enabled>true</enabled>
  <inMemoryCached>true</inMemoryCached>
  <name>acme:roads</name>
  <mimeFormats><string>image/png</string><string>image/jpeg</string></mimeFormats>
  <gridSubsets>
    <gridSubset><gridSetName>EPSG:4326</gridSetName></gridSubset>
    <gridSubset>
      <gridSetName>EPSG:900913</gridSetName>
      <extent><coords><double>-1.0E7</double><double>-5000.5</double><double>1.0E7</double><double>5000.5</double></coords></extent>
      <zoomStart>2</zoomStart><zoomStop>12</zoomStop>
    </gridSubset>
  </gridSubsets>
  <metaWidthHeight><int>4</int><int>4</int></metaWidthHeight>
  <expireCache>0</expireCache>
  <expireCacheList><expirationRule minZoom="0" expiration="60"/></expireCacheList>
  <expireClients>3600</expireClients>
  <parameterFilters><styleParameterFilter><key>STYLES</key><defaultValue></defaultValue></styleParameterFilter></parameterFilters>
  <gutter>0</gutter>
  <cacheWarningSkips/>
</GeoServerLayer>`

func TestClient_GWCLayer(t *testing.T) {
	var calls []string
	var putBody string
	client := newGWCTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.EscapedPath())
		switch r.Method {
		case http.MethodGet:
			if r.Header.Get("Accept") != "application/xml" {
				t.Errorf("Accept = %q", r.Header.Get("Accept"))
			}
			if strings.Contains(r.URL.Path, "missing") {
				// GWC responde 500 a una capa sin caché.
				http.Error(w, "Unknown layer: acme:missing", http.StatusInternalServerError)
				return
			}
			io.WriteString(w, gwcLayerXML)
		case http.MethodPut:
			if r.Header.Get("Content-Type") != "application/xml" {
				t.Errorf("Content-Type = %q", r.Header.Get("Content-Type"))
			}
			b, _ := io.ReadAll(r.Body)
			putBody = string(b)
			io.WriteString(w, "layer saved")
		case http.MethodDelete:
			io.WriteString(w, "acme:roads deleted")
		}
	})
	ctx := context.Background()

	l, err := client.GetGWCLayer(ctx, "acme:roads")
	if err != nil {
		t.Fatal(err)
	}
	if l.Name != "acme:roads" || !l.Enabled || l.InMemoryCached == nil || !*l.InMemoryCached ||
		len(l.MimeFormats) != 2 || l.ExpireClients != 3600 || len(l.MetaWidthHeight) != 2 {
		t.Fatalf("capa inesperada: %+v", l)
	}
	if len(l.GridSubsets) != 2 || l.GridSubsets[0].Extent != nil || l.GridSubsets[0].ZoomStart != nil {
		t.Fatalf("gridSubsets inesperados: %+v", l.GridSubsets)
	}
	gs := l.GridSubsets[1]
	if gs.Extent == nil || len(gs.Extent.Coords) != 4 || gs.Extent.Coords[0] != -1e7 || gs.Extent.Coords[1] != -5000.5 ||
		*gs.ZoomStart != 2 || *gs.ZoomStop != 12 || gs.MinCachedLevel != nil {
		t.Fatalf("gridSubset inesperado: %+v", gs)
	}

	l.MimeFormats = []string{"image/png8"}
	if err := client.PutGWCLayer(ctx, *l); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<name>acme:roads</name>", "<id>LayerInfoImpl-123</id>", "<mimeFormats><string>image/png8</string></mimeFormats>",
		`<expirationRule minZoom="0" expiration="60"/>`, "<key>STYLES</key>", "<zoomStart>2</zoomStart>",
	} {
		if !strings.Contains(putBody, want) {
			t.Errorf("el PUT no contiene %q:\n%s", want, putBody)
		}
	}
	// Lo enviado vuelve a leerse igual.
	var back geoserver.GWCLayer
	if err := xml.Unmarshal([]byte(putBody), &back); err != nil || back.Name != "acme:roads" || len(back.GridSubsets) != 2 {
		t.Fatalf("PUT ilegible: %+v %v", back, err)
	}

	if _, err := client.GetGWCLayer(ctx, "acme:missing"); !geoserver.IsNotFound(err) {
		t.Fatalf("esperaba 404, got %v", err)
	}
	if err := client.DeleteGWCLayer(ctx, "acme:roads"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"GET /geoserver/gwc/rest/layers/acme:roads.xml",
		"PUT /geoserver/gwc/rest/layers/acme:roads.xml",
		"GET /geoserver/gwc/rest/layers/acme:missing.xml",
		"DELETE /geoserver/gwc/rest/layers/acme:roads.xml",
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls = %q, want %q", calls, want)
	}
}

func TestClient_GridSet(t *testing.T) {
	var calls []string
	var putBody string
	client := newGWCTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.EscapedPath())
		switch r.Method {
		case http.MethodGet:
			io.WriteString(w, `<gridSet>
  <name>utm30</name><description>UTM 30N</description>
  <srs><number>25830</number></srs>
  <extent><coords><double>0.0</double><double>3900000.0</double><double>1000000.0</double><double>4900000.0</double></coords></extent>
  <alignTopLeft>false</alignTopLeft>
  <resolutions><double>1000.0</double><double>500.0</double><double>2.5E-1</double></resolutions>
  <metersPerUnit>1.0</metersPerUnit>
  <pixelSize>2.8E-4</pixelSize>
  <scaleNames><string>utm30:0</string><string>utm30:1</string><string>utm30:2</string></scaleNames>
  <tileHeight>256</tileHeight><tileWidth>512</tileWidth>
  <yCoordinateFirst>false</yCoordinateFirst>
</gridSet>`)
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			putBody = string(b)
			w.WriteHeader(http.StatusCreated)
		case http.MethodDelete:
		}
	})
	ctx := context.Background()
	g, err := client.GetGridSet(ctx, "utm30")
	if err != nil {
		t.Fatal(err)
	}
	if g.SRS.Number != 25830 || g.Description != "UTM 30N" || len(g.Resolutions) != 3 || g.Resolutions[2] != 0.25 ||
		g.ScaleDenominators != nil || g.MetersPerUnit == nil || *g.MetersPerUnit != 1 || g.PixelSize != 0.00028 ||
		g.TileWidth != 512 || len(g.ScaleNames) != 3 || g.Extent.Coords[3] != 4.9e6 {
		t.Fatalf("gridset inesperado: %+v", g)
	}

	err = client.PutGridSet(ctx, geoserver.GridSet{Name: "utm30", SRS: geoserver.GridSetSRS{Number: 25830},
		Extent: geoserver.GWCExtent{Coords: []float64{0, 1, 2, 3}}, ScaleDenominators: []float64{1e6, 5e5},
		PixelSize: 0.00028, TileWidth: 256, TileHeight: 256})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<srs><number>25830</number></srs>", "<scaleDenominators><double>1e+06</double><double>500000</double></scaleDenominators>"} {
		if !strings.Contains(putBody, want) {
			t.Errorf("el PUT no contiene %q:\n%s", want, putBody)
		}
	}
	for _, absent := range []string{"<resolutions>", "<metersPerUnit>", "<scaleNames>", "<description>"} {
		if strings.Contains(putBody, absent) {
			t.Errorf("el PUT no debería contener %q:\n%s", absent, putBody)
		}
	}
	if err := client.DeleteGridSet(ctx, "utm30"); err != nil {
		t.Fatal(err)
	}
	want := "GET /geoserver/gwc/rest/gridsets/utm30.xml\nPUT /geoserver/gwc/rest/gridsets/utm30.xml\nDELETE /geoserver/gwc/rest/gridsets/utm30.xml"
	if strings.Join(calls, "\n") != want {
		t.Fatalf("calls = %q", calls)
	}
}
