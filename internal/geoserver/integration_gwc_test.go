//go:build integration

package geoserver_test

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
	"github.com/geoform-io/terraform-provider-geoserver/internal/testenv"
)

// getTile pide una tesela por WMTS y devuelve la respuesta (cuerpo descartado).
func getTile(t *testing.T, layer, matrixSet, matrix, format string) *http.Response {
	t.Helper()
	q := url.Values{"SERVICE": {"WMTS"}, "REQUEST": {"GetTile"}, "VERSION": {"1.0.0"}, "LAYER": {layer},
		"STYLE": {""}, "TILEMATRIXSET": {matrixSet}, "TILEMATRIX": {matrix}, "TILEROW": {"0"}, "TILECOL": {"0"}, "FORMAT": {format}}
	req, err := http.NewRequest(http.MethodGet, testenv.URL()+"/gwc/service/wmts?"+q.Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(testenv.User(), testenv.Pass())
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func TestIntegration_GWC(t *testing.T) {
	ctx := context.Background()
	client := geoserver.NewClient(testenv.URL(), testenv.User(), testenv.Pass())
	const ws, gsName = "geoform_it_gwc", "geoform_it_3857"
	layer := ws + ":cities"
	cleanup := func() {
		_ = client.DeleteGWCLayer(ctx, layer)
		_ = client.DeleteGridSet(ctx, gsName)
		_ = client.DeleteWorkspace(ctx, ws, true)
	}
	cleanup()
	t.Cleanup(cleanup)

	// Gridset propio: lo que se envía es lo que se lee.
	mpu := 1.0
	gs := geoserver.GridSet{
		Name: gsName, Description: "Web Mercator, 3 niveles", SRS: geoserver.GridSetSRS{Number: 3857},
		Extent:            geoserver.GWCExtent{Coords: []float64{-20037508.34, -20037508.34, 20037508.34, 20037508.34}},
		ScaleDenominators: []float64{559082264.0287178, 279541132.0143589, 139770566.00717944},
		MetersPerUnit:     &mpu, PixelSize: 0.00028, TileWidth: 256, TileHeight: 256,
		ScaleNames: []string{"z0", "z1", "z2"},
	}
	if err := client.PutGridSet(ctx, gs); err != nil {
		t.Fatal(err)
	}
	got, err := client.GetGridSet(ctx, gsName)
	if err != nil {
		t.Fatal(err)
	}
	got.XMLName = gs.XMLName
	if !reflect.DeepEqual(*got, gs) {
		t.Fatalf("gridset leído:\n%+v\nenviado:\n%+v", *got, gs)
	}
	// Con resolutions y sin nombres ni metersPerUnit: GWC los calcula.
	gs.ScaleDenominators, gs.ScaleNames, gs.MetersPerUnit = nil, nil, nil
	gs.Resolutions = []float64{156543.03392804097, 78271.51696402048}
	gs.Description = ""
	if err := client.PutGridSet(ctx, gs); err != nil {
		t.Fatal(err)
	}
	got, err = client.GetGridSet(ctx, gsName)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Resolutions, gs.Resolutions) || got.ScaleDenominators != nil || got.Description != "" ||
		!reflect.DeepEqual(got.ScaleNames, []string{gsName + ":0", gsName + ":1"}) || got.MetersPerUnit == nil || *got.MetersPerUnit != 1 {
		t.Fatalf("gridset con resolutions: %+v", *got)
	}

	// Capa publicada: GeoServer le crea la caché por defecto.
	if err := client.CreateWorkspace(ctx, geoserver.Workspace{Name: ws}); err != nil {
		t.Fatal(err)
	}
	if err := client.CreateDataStore(ctx, ws, geoserver.DataStore{Name: "pg", Type: "PostGIS", Enabled: true,
		ConnectionParameters: geoserver.ConnectionParameters{"dbtype": "postgis", "host": "db", "port": "5432", "database": "geoform",
			"schema": "geodata", "user": "geouser", "passwd": "geopassword"}}); err != nil {
		t.Fatal(err)
	}
	if err := client.CreateFeatureType(ctx, ws, "pg", geoserver.FeatureType{Name: "cities", NativeName: "cities", SRS: "EPSG:4326", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	l, err := client.GetGWCLayer(ctx, layer)
	if err != nil {
		t.Fatalf("GeoServer no creó la caché por defecto: %v", err)
	}
	if l.Name != layer || !l.Enabled || len(l.MimeFormats) == 0 || len(l.GridSubsets) == 0 {
		t.Fatalf("caché por defecto inesperada: %+v", l)
	}
	defaultOther := len(l.Other)

	// Se sustituye conservando lo no modelado.
	z0, z1 := 0, 1
	l.MimeFormats = []string{"image/png8"}
	l.GridSubsets = []geoserver.GWCGridSubset{
		{GridSetName: "EPSG:4326", ZoomStart: &z0, ZoomStop: &z1, Extent: &geoserver.GWCExtent{Coords: []float64{-10, 35, 5, 44}}},
		{GridSetName: gsName},
	}
	l.MetaWidthHeight = []int{2, 2}
	l.ExpireCache, l.ExpireClients, l.Gutter = 60, 600, 8
	if err := client.PutGWCLayer(ctx, *l); err != nil {
		t.Fatal(err)
	}
	l2, err := client.GetGWCLayer(ctx, layer)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(l2.MimeFormats, l.MimeFormats) || !reflect.DeepEqual(l2.MetaWidthHeight, []int{2, 2}) ||
		l2.ExpireCache != 60 || l2.ExpireClients != 600 || l2.Gutter != 8 || len(l2.Other) != defaultOther {
		t.Fatalf("capa guardada: %+v", l2)
	}
	if len(l2.GridSubsets) != 2 {
		t.Fatalf("gridSubsets: %+v", l2.GridSubsets)
	}
	for _, s := range l2.GridSubsets {
		if s.GridSetName == "EPSG:4326" && (s.ZoomStart == nil || *s.ZoomStop != 1 || s.Extent == nil || s.Extent.Coords[3] != 44) {
			t.Fatalf("gridSubset EPSG:4326: %+v", s)
		}
	}

	// La caché funciona en el gridset propio y aplica la caducidad de clientes.
	resp := getTile(t, layer, gsName, gsName+":0", "image/png8")
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
		t.Fatalf("GetTile: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "max-age=600") {
		t.Errorf("Cache-Control = %q, want max-age=600", cc)
	}
	// Un formato no cacheado se rechaza.
	if resp := getTile(t, layer, gsName, gsName+":0", "image/jpeg"); resp.StatusCode == http.StatusOK {
		t.Errorf("GetTile image/jpeg debería fallar con la caché limitada a image/png8")
	}

	if err := client.DeleteGWCLayer(ctx, layer); err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetGWCLayer(ctx, layer); !geoserver.IsNotFound(err) {
		t.Fatalf("tras borrar, GetGWCLayer = %v, want 404", err)
	}
	if err := client.DeleteGridSet(ctx, gsName); err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetGridSet(ctx, gsName); !geoserver.IsNotFound(err) {
		t.Fatalf("tras borrar, GetGridSet = %v, want 404", err)
	}
}
