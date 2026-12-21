package geoserver_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

func TestMetadata_VirtualTableRoundTrip(t *testing.T) {
	// Salida típica de GeoServer: varias entradas, una con la vista SQL.
	in := `{"entry":[{"@key":"cachingEnabled","$":"false"},{"@key":"JDBC_VIRTUAL_TABLE","virtualTable":{"name":"v","sql":"select 1","escapeSql":false,
"geometry":{"name":"geom","type":"Point","srid":4326},"parameter":[{"name":"a","defaultValue":"1","regexpValidator":"^\\d+$"},{"name":"b","defaultValue":"x"}]}}]}`
	var m geoserver.Metadata
	if err := json.Unmarshal([]byte(in), &m); err != nil {
		t.Fatal(err)
	}
	vt, err := m.VirtualTable()
	if err != nil || vt == nil || vt.SQL != "select 1" || len(vt.Geometry) != 1 || vt.Geometry[0].SRID != 4326 ||
		len(vt.Parameters) != 2 || vt.Parameters[0].RegexpValidator != `^\d+$` {
		t.Fatalf("virtual table = %+v %v", vt, err)
	}

	vt.SQL = "select 2"
	if err := m.SetVirtualTable(*vt); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(m)
	if !strings.Contains(string(out), "cachingEnabled") || !strings.Contains(string(out), "select 2") || strings.Contains(string(out), "select 1") {
		t.Errorf("las otras entradas deben conservarse y la vista reemplazarse: %s", out)
	}

	// Una sola entrada se escribe como objeto, como hace GeoServer.
	var one geoserver.Metadata
	if err := one.SetVirtualTable(geoserver.VirtualTable{Name: "v", SQL: "s",
		Geometry: []geoserver.VirtualTableGeometry{{Name: "g", Type: "Point", SRID: 4326}}}); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(one)
	want := `{"entry":{"@key":"JDBC_VIRTUAL_TABLE","virtualTable":{"name":"v","sql":"s","escapeSql":false,"geometry":{"name":"g","type":"Point","srid":4326}}}}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}

func TestMetadata_Empty(t *testing.T) {
	for _, in := range []string{`""`, `null`, `{}`, `{"entry":[]}`} {
		var m geoserver.Metadata
		if err := json.Unmarshal([]byte(in), &m); err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if vt, err := m.VirtualTable(); vt != nil || err != nil {
			t.Errorf("%s: vt=%v err=%v", in, vt, err)
		}
	}
	var nilMeta *geoserver.Metadata
	if vt, err := nilMeta.VirtualTable(); vt != nil || err != nil {
		t.Errorf("nil: %v %v", vt, err)
	}
}

func TestClient_CreateFeatureType_VirtualTable(t *testing.T) {
	var body string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.WriteHeader(http.StatusCreated)
	})
	ft := geoserver.FeatureType{Name: "v", NativeName: "v", Enabled: true, Metadata: &geoserver.Metadata{}}
	if err := ft.Metadata.SetVirtualTable(geoserver.VirtualTable{Name: "v", SQL: "select 1"}); err != nil {
		t.Fatal(err)
	}
	if err := client.CreateFeatureType(context.Background(), "acme", "pg", ft); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, `"metadata":{"entry":{"@key":"JDBC_VIRTUAL_TABLE"`) {
		t.Errorf("cuerpo sin metadatos: %s", body)
	}
	// Sin metadatos no se envía la clave.
	if err := client.CreateFeatureType(context.Background(), "acme", "pg", geoserver.FeatureType{Name: "t"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "metadata") {
		t.Errorf("no debe enviarse metadata: %s", body)
	}
}

// GeoServer serializa los valores por defecto numéricos como números JSON.
func TestVirtualTable_NumericDefaultValue(t *testing.T) {
	in := `{"name":"v","sql":"s","escapeSql":false,"parameter":[{"name":"a","defaultValue":700000},{"name":"b","defaultValue":true},{"name":"c","defaultValue":"x"},{"name":"d","defaultValue":null}]}`
	var vt geoserver.VirtualTable
	if err := json.Unmarshal([]byte(in), &vt); err != nil {
		t.Fatal(err)
	}
	got := []string{string(vt.Parameters[0].DefaultValue), string(vt.Parameters[1].DefaultValue), string(vt.Parameters[2].DefaultValue), string(vt.Parameters[3].DefaultValue)}
	if got[0] != "700000" || got[1] != "true" || got[2] != "x" || got[3] != "" {
		t.Fatalf("defaultValue = %q", got)
	}
	out, _ := json.Marshal(vt.Parameters[0])
	if string(out) != `{"name":"a","defaultValue":"700000"}` {
		t.Errorf("se escribe como texto: %s", out)
	}
}
