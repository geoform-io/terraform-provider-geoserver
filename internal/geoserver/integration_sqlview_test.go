//go:build integration

package geoserver_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
	"github.com/geoform-io/terraform-provider-geoserver/internal/testenv"
)

// wfsCount devuelve cuántos features devuelve un GetFeature (con viewparams opcionales).
func wfsCount(t *testing.T, ws, layer, viewparams string) int {
	t.Helper()
	q := url.Values{"service": {"WFS"}, "version": {"2.0.0"}, "request": {"GetFeature"},
		"typeNames": {ws + ":" + layer}, "outputFormat": {"application/json"}}
	if viewparams != "" {
		q.Set("viewparams", viewparams)
	}
	req, err := http.NewRequest(http.MethodGet, testenv.URL()+"/"+ws+"/ows?"+q.Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(testenv.User(), testenv.Pass())
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var fc struct {
		Features []json.RawMessage `json:"features"`
	}
	if err := json.Unmarshal(body, &fc); err != nil {
		t.Fatalf("respuesta WFS no es GeoJSON (status %d): %.300s", resp.StatusCode, body)
	}
	return len(fc.Features)
}

func TestIntegration_SQLView(t *testing.T) {
	ctx := context.Background()
	client := geoserver.NewClient(testenv.URL(), testenv.User(), testenv.Pass())
	const ws = "geoform_it_sqlview"
	cleanup := func() { _ = client.DeleteWorkspace(ctx, ws, true) }
	cleanup()
	t.Cleanup(cleanup)
	if err := client.CreateWorkspace(ctx, geoserver.Workspace{Name: ws}); err != nil {
		t.Fatal(err)
	}
	if err := client.CreateDataStore(ctx, ws, geoserver.DataStore{Name: "pg", Type: "PostGIS", Enabled: true,
		ConnectionParameters: geoserver.ConnectionParameters{"dbtype": "postgis", "host": "db", "port": "5432", "database": "geoform",
			"schema": "geodata", "user": "geouser", "passwd": "geopassword"}}); err != nil {
		t.Fatal(err)
	}

	vt := geoserver.VirtualTable{
		Name:       "big_cities",
		SQL:        "select id, name, population, geom from geodata.cities where population > %min%",
		KeyColumn:  "id",
		Geometry:   []geoserver.VirtualTableGeometry{{Name: "geom", Type: "Point", SRID: 4326}},
		Parameters: []geoserver.VirtualTableParam{{Name: "min", DefaultValue: "700000", RegexpValidator: `^[0-9]+$`}},
	}
	meta := &geoserver.Metadata{}
	if err := meta.SetVirtualTable(vt); err != nil {
		t.Fatal(err)
	}
	ft := geoserver.FeatureType{Name: "big_cities", NativeName: "big_cities", Title: "Big cities", SRS: "EPSG:4326", Enabled: true, Metadata: meta}
	if err := client.CreateFeatureType(ctx, ws, "pg", ft); err != nil {
		t.Fatal(err)
	}

	// Lo que GeoServer guardó es lo que se envió.
	got, err := client.GetFeatureType(ctx, ws, "pg", "big_cities")
	if err != nil {
		t.Fatal(err)
	}
	back, err := got.Metadata.VirtualTable()
	if err != nil || back == nil || strings.TrimSpace(back.SQL) != vt.SQL || back.KeyColumn != "id" || len(back.Geometry) != 1 ||
		back.Geometry[0].Type != "Point" || len(back.Parameters) != 1 || back.Parameters[0].DefaultValue != "700000" {
		t.Fatalf("vista SQL leída = %+v (%v)", back, err)
	}

	// La consulta funciona de verdad: el valor por defecto y viewparams cambian el resultado.
	if n := wfsCount(t, ws, "big_cities", ""); n != 3 { // Madrid, Barcelona y Valencia (> 700000)
		t.Errorf("con el valor por defecto se esperaban 3 ciudades, hay %d", n)
	}
	if n := wfsCount(t, ws, "big_cities", "min:2000000"); n != 1 { // solo Madrid
		t.Errorf("con min=2000000 se esperaba 1 ciudad, hay %d", n)
	}

	// Actualizar (lectura-modificación-escritura): otra consulta, y se recalculan los límites.
	back.SQL = "select id, name, population, geom from geodata.cities where population > %min% and name <> 'Madrid'"
	if err := got.Metadata.SetVirtualTable(*back); err != nil {
		t.Fatal(err)
	}
	got.Title = "Big cities (sin Madrid)"
	if err := client.UpdateFeatureType(ctx, ws, "pg", "big_cities", *got, true); err != nil {
		t.Fatal(err)
	}
	if n := wfsCount(t, ws, "big_cities", ""); n != 2 {
		t.Errorf("tras actualizar la consulta se esperaban 2 ciudades, hay %d", n)
	}
}
