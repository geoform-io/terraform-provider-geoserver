package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

func TestSQLViewResource_Schema(t *testing.T) {
	resp := &resource.SchemaResponse{}
	NewSQLViewResource().Schema(context.Background(), resource.SchemaRequest{}, resp)
	if diags := resp.Schema.ValidateImplementation(context.Background()); resp.Diagnostics.HasError() || diags.HasError() {
		t.Fatalf("invalid schema: %v %v", resp.Diagnostics, diags)
	}
}

func TestSQLViewModel_Mapping(t *testing.T) {
	var m sqlViewModel
	ft := &geoserver.FeatureType{Name: "v", NativeName: "v", Title: "T", SRS: "EPSG:4326", Enabled: true, Metadata: &geoserver.Metadata{}}
	if err := m.fromAPI(ft); err == nil {
		t.Fatal("un feature type sin vista SQL debe rechazarse")
	}
	if err := ft.Metadata.SetVirtualTable(geoserver.VirtualTable{Name: "v", SQL: "select 1", KeyColumn: "id",
		Geometry:   []geoserver.VirtualTableGeometry{{Name: "geom", Type: "Point", SRID: 4326}},
		Parameters: []geoserver.VirtualTableParam{{Name: "min", DefaultValue: "1", RegexpValidator: "^[0-9]+$"}, {Name: "b", DefaultValue: "x"}}}); err != nil {
		t.Fatal(err)
	}
	m.Workspace, m.DataStore = types.StringValue("ws"), types.StringValue("pg")
	if err := m.fromAPI(ft); err != nil {
		t.Fatal(err)
	}
	if m.ID.ValueString() != "ws/pg/v" || m.KeyColumn.ValueString() != "id" || m.Geometry == nil || m.Geometry.SRID.ValueInt64() != 4326 ||
		len(m.Parameters) != 2 || !m.Parameters[1].RegexpValidator.IsNull() {
		t.Fatalf("mapeo inesperado: %+v", m)
	}
	// GeoServer devuelve el SQL con un salto de línea final: el texto configurado se conserva.
	m.SQL = types.StringValue("select 1")
	vt, _ := ft.Metadata.VirtualTable()
	vt.SQL = "select 1\n"
	if err := ft.Metadata.SetVirtualTable(*vt); err != nil {
		t.Fatal(err)
	}
	if err := m.fromAPI(ft); err != nil || m.SQL.ValueString() != "select 1" {
		t.Fatalf("sql = %q (%v)", m.SQL.ValueString(), err)
	}
	// Un SQL realmente distinto (deriva) sí se refleja.
	vt.SQL = "select 2\n"
	_ = ft.Metadata.SetVirtualTable(*vt)
	if err := m.fromAPI(ft); err != nil || m.SQL.ValueString() != "select 2" {
		t.Fatalf("deriva no reflejada: %q (%v)", m.SQL.ValueString(), err)
	}
	m.SQL = types.StringValue("select 1")
	back := m.virtualTable()
	if back.SQL != "select 1" || back.KeyColumn != "id" || len(back.Geometry) != 1 || len(back.Parameters) != 2 || back.Parameters[0].RegexpValidator != "^[0-9]+$" {
		t.Fatalf("virtualTable() = %+v", back)
	}
}

func TestAccSQLView_basic(t *testing.T) {
	ws := "tfacc_" + acctest.RandString(8)
	const addr = "geoserver_sql_view.test"
	cfg := func(minDefault string) string {
		return testAccPostGISDataStoreConfigNamed(ws, "pg") + fmt.Sprintf(`
resource "geoserver_sql_view" "test" {
  workspace  = geoserver_workspace.test.name
  datastore  = geoserver_postgis_datastore.test.name
  name       = "big_cities"
  sql        = "select id, name, population, geom from geodata.cities where population > %%min%%"
  key_column = "id"
  geometry = {
    name = "geom"
    type = "Point"
    srid = 4326
  }
  parameters = [{
    name             = "min"
    default_value    = %q
    regexp_validator = "^[0-9]+$"
  }]
  title = "Big cities"
}
`, minDefault)
	}
	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			for _, rs := range s.RootModule().Resources {
				if rs.Type != "geoserver_sql_view" {
					continue
				}
				a := rs.Primary.Attributes
				_, err := testAccClient().GetFeatureType(context.Background(), a["workspace"], a["datastore"], a["name"])
				if err == nil {
					return fmt.Errorf("SQL view %q still exists", rs.Primary.ID)
				}
				if !geoserver.IsNotFound(err) {
					return err
				}
			}
			return testAccCheckWorkspaceDestroyed(s)
		},
		Steps: []tfresource.TestStep{
			{
				Config: cfg("1000000"),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "id", ws+"/pg/big_cities"),
					tfresource.TestCheckResourceAttr(addr, "geometry.type", "Point"),
					tfresource.TestCheckResourceAttr(addr, "parameters.0.default_value", "1000000"),
					tfresource.TestCheckResourceAttr(addr, "title", "Big cities"),
					tfresource.TestCheckResourceAttr(addr, "srs", "EPSG:4326"),
					testAccCheckLayerPublished(ws, "big_cities"),
				),
			},
			{
				Config: cfg("700000"),
				Check:  tfresource.TestCheckResourceAttr(addr, "parameters.0.default_value", "700000"),
			},
			{ResourceName: addr, ImportState: true, ImportStateId: ws + "/pg/big_cities", ImportStateVerify: true},
		},
	})
}
