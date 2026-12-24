package provider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

func TestDataSources_Schema(t *testing.T) {
	ctx := context.Background()
	p := &geoserverProvider{}
	for _, factory := range p.DataSources(ctx) {
		ds := factory()
		meta := &datasource.MetadataResponse{}
		ds.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "geoserver"}, meta)
		resp := &datasource.SchemaResponse{}
		ds.Schema(ctx, datasource.SchemaRequest{}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("%s: %v", meta.TypeName, resp.Diagnostics)
		}
		if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
			t.Fatalf("%s: invalid schema: %v", meta.TypeName, diags)
		}
	}
}

func TestPublicParameters(t *testing.T) {
	got := publicParameters(geoserver.ConnectionParameters{
		"host":                         "db",
		"Expose primary keys":          "true",
		"url":                          "http://host:8080/a@b",
		"passwd":                       "abc",
		"WFSDataStoreFactory:PASSWORD": "abc",
		"clave":                        "crypt2:S89dLG0=",
		"otra":                         "plain:abc",
		"data_store":                   "mongodb://user:abc@host:27017/db",
	})
	want := map[string]string{"host": "db", "Expose primary keys": "true", "url": "http://host:8080/a@b"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// testAccREST envía una petición JSON a la API REST, para crear lo que ni el
// provider ni el cliente gestionan (p. ej. grupos globales).
func testAccREST(t *testing.T, method, path, body string) {
	t.Helper()
	req, err := http.NewRequest(method, strings.TrimRight(os.Getenv(envURL), "/")+"/rest"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(os.Getenv(envUsername), os.Getenv(envPassword))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(resp.Body)
		t.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, msg)
	}
}

// testAccExistingWorkspace crea fuera de Terraform un workspace con contenido
// de todos los tipos, y lo elimina al terminar.
func testAccExistingWorkspace(t *testing.T) string {
	t.Helper()
	ctx, client := context.Background(), testAccClient()
	ws := "tfacc_" + acctest.RandString(8)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(client.CreateWorkspace(ctx, geoserver.Workspace{Name: ws}))
	t.Cleanup(func() {
		if err := client.DeleteWorkspace(ctx, ws, true); err != nil {
			t.Errorf("cleaning up %s: %v", ws, err)
		}
	})

	host, database, user, password := testAccPostGIS()
	must(client.CreateDataStore(ctx, ws, geoserver.DataStore{
		Name: "pg", Description: "heredado", Enabled: true,
		ConnectionParameters: geoserver.ConnectionParameters{"dbtype": "postgis", "host": host, "port": "5432",
			"database": database, "schema": "geodata", "user": user, "passwd": password},
	}))
	must(client.CreateDataStore(ctx, ws, geoserver.GeoPackageDataStore("places", fixtureGPKG)))
	sld, err := client.GetStyleSLD(ctx, "", "point")
	must(err)
	must(client.CreateStyle(ctx, ws, "marcas", sld))
	// Un nombre que el recurso no admitiría, pero GeoServer sí.
	must(client.CreateFeatureType(ctx, ws, "places", geoserver.FeatureType{
		Name: "Mis sitios ñ", NativeName: "places", Title: "Sitios", SRS: "EPSG:4326", Enabled: true}))
	must(client.SetLayerDefaultStyle(ctx, ws, "Mis sitios ñ", geoserver.StyleRef{Name: "marcas", Workspace: ws}))

	must(client.CreateCoverageStore(ctx, ws, geoserver.CoverageStore{
		Name: "dem", Type: geoserver.CoverageStoreTypeGeoTIFF, Enabled: true, URL: fixtureTIF}))
	must(client.CreateCoverage(ctx, ws, "dem", geoserver.Coverage{
		Name: "relieve", NativeName: "dem", SRS: "EPSG:4326", Enabled: true}))

	// El propio GeoServer hace de servidor WMS remoto.
	must(client.CreateWMSStore(ctx, ws, geoserver.WMSStore{Name: "remoto", Type: geoserver.WMSStoreType, Enabled: true,
		CapabilitiesURL: "http://localhost:8080/geoserver/wms?service=WMS&version=1.1.1&request=GetCapabilities"}))
	must(client.CreateWMSLayer(ctx, ws, "remoto", geoserver.WMSLayer{
		Name: "cascada", NativeName: ws + ":relieve", Enabled: true}))
	return ws
}

func TestAccDataSources_existingServer(t *testing.T) {
	testAccPreCheck(t)
	ws := testAccExistingWorkspace(t)
	global := ws + "_global"
	testAccREST(t, http.MethodPost, "/layergroups", fmt.Sprintf(`{"layerGroup":{"name":%q,"title":"Global","mode":"NAMED",
		"publishables":{"published":[{"@type":"layer","name":"%s:relieve"}]},"styles":{"style":[{"name":"raster"}]}}}`, global, ws))
	t.Cleanup(func() { testAccREST(t, http.MethodDelete, "/layergroups/"+global, "") })
	testAccREST(t, http.MethodPost, "/workspaces/"+ws+"/layergroups", fmt.Sprintf(`{"layerGroup":{"name":"base","mode":"SINGLE",
		"workspace":{"name":%[1]q},"publishables":{"published":[{"@type":"layer","name":"%[1]s:relieve"},
		{"@type":"layerGroup","name":%[2]q}]},"styles":{"style":[{"name":"raster"},{"name":""}]}}}`, ws, global))
	// El grupo de workspace contiene al global: hay que borrarlo antes.
	t.Cleanup(func() { testAccREST(t, http.MethodDelete, "/workspaces/"+ws+"/layergroups/base", "") })

	cfg := fmt.Sprintf(`
locals { ws = %q }

data "geoserver_workspace" "t" { name = local.ws }
data "geoserver_workspaces" "all" {}

data "geoserver_datastore" "pg" {
  workspace = data.geoserver_workspace.t.name
  name      = "pg"
}
data "geoserver_coveragestore" "dem" {
  workspace = local.ws
  name      = "dem"
}
data "geoserver_wms_store" "remoto" {
  workspace = local.ws
  name      = "remoto"
}

data "geoserver_layers" "t" { workspace = local.ws }
data "geoserver_layer" "vector" {
  workspace = local.ws
  name      = data.geoserver_layers.t.names[0]
}
data "geoserver_layer" "raster" {
  workspace = local.ws
  name      = "relieve"
}
data "geoserver_layer" "cascade" {
  workspace = local.ws
  name      = "cascada"
}

data "geoserver_style" "global" { name = "polygon" }
data "geoserver_style" "ws" {
  workspace = local.ws
  name      = "marcas"
}
data "geoserver_styles" "global" {}
data "geoserver_styles" "ws" { workspace = local.ws }

data "geoserver_layer_group" "global" { name = %q }
data "geoserver_layer_group" "ws" {
  workspace = local.ws
  name      = "base"
}

# El caso de uso: publicar en un store que Terraform no gestiona.
resource "geoserver_featuretype" "new" {
  workspace     = data.geoserver_datastore.pg.workspace
  datastore     = data.geoserver_datastore.pg.name
  name          = "regions"
  default_style = data.geoserver_style.ws.reference
}

output "has_workspace" { value = contains(data.geoserver_workspaces.all.names, local.ws) }
output "has_polygon" { value = contains(data.geoserver_styles.global.names, "polygon") }
`, ws, global)

	const (
		pg      = "data.geoserver_datastore.pg"
		vector  = "data.geoserver_layer.vector"
		raster  = "data.geoserver_layer.raster"
		cascade = "data.geoserver_layer.cascade"
	)
	attr, none, set := resource.TestCheckResourceAttr, resource.TestCheckNoResourceAttr, resource.TestCheckResourceAttrSet
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: cfg,
			Check: resource.ComposeAggregateTestCheckFunc(
				attr("data.geoserver_workspace.t", "id", ws),
				attr("data.geoserver_workspace.t", "isolated", "false"),
				resource.TestCheckOutput("has_workspace", "true"),

				attr(pg, "id", ws+"/pg"),
				attr(pg, "type", "PostGIS"),
				attr(pg, "description", "heredado"),
				attr(pg, "enabled", "true"),
				attr(pg, "connection_parameters.schema", "geodata"),
				none(pg, "connection_parameters.passwd"),
				attr("data.geoserver_coveragestore.dem", "type", "GeoTIFF"),
				attr("data.geoserver_coveragestore.dem", "url", fixtureTIF),
				set("data.geoserver_wms_store.remoto", "capabilities_url"),

				attr("data.geoserver_layers.t", "names.#", "3"),
				attr("data.geoserver_layers.t", "names.0", "Mis sitios ñ"),
				attr(vector, "id", ws+":Mis sitios ñ"),
				attr(vector, "type", "VECTOR"),
				attr(vector, "store", "places"),
				attr(vector, "native_name", "places"),
				attr(vector, "title", "Sitios"),
				attr(vector, "srs", "EPSG:4326"),
				attr(vector, "default_style", ws+":marcas"),
				attr(vector, "latlon_extent.#", "4"),
				attr(raster, "type", "RASTER"),
				attr(raster, "store", "dem"),
				attr(raster, "default_style", "raster"),
				attr(raster, "native_extent.0", "-10"),
				attr(raster, "native_extent.1", "36"),
				attr(raster, "native_extent.2", "4"),
				attr(raster, "native_extent.3", "44"),
				attr(cascade, "type", "WMS"),
				attr(cascade, "store", "remoto"),
				none(cascade, "default_style"),

				attr("data.geoserver_style.global", "id", "polygon"),
				attr("data.geoserver_style.global", "reference", "polygon"),
				attr("data.geoserver_style.global", "format", "sld"),
				resource.TestMatchResourceAttr("data.geoserver_style.global", "sld", regexp.MustCompile("PolygonSymbolizer")),
				attr("data.geoserver_style.ws", "reference", ws+":marcas"),
				resource.TestCheckOutput("has_polygon", "true"),
				attr("data.geoserver_styles.ws", "names.#", "1"),

				attr("data.geoserver_layer_group.global", "title", "Global"),
				attr("data.geoserver_layer_group.global", "mode", "NAMED"),
				attr("data.geoserver_layer_group.global", "layers.0", ws+":relieve"),
				attr("data.geoserver_layer_group.global", "layer_groups.#", "0"),
				attr("data.geoserver_layer_group.ws", "layers.#", "1"),
				attr("data.geoserver_layer_group.ws", "layer_groups.0", global),

				attr("geoserver_featuretype.new", "default_style", ws+":marcas"),
			),
		}},
	})
}

func TestAccDataSources_notFound(t *testing.T) {
	testAccPreCheck(t)
	ws := "tfacc_" + acctest.RandString(8)
	client := testAccClient()
	if err := client.CreateWorkspace(context.Background(), geoserver.Workspace{Name: ws}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.DeleteWorkspace(context.Background(), ws, true) })
	sld, err := client.GetStyleSLD(context.Background(), "", "point")
	if err != nil {
		t.Fatal(err)
	}
	if err := client.CreateStyle(context.Background(), ws, ws+"_local", sld); err != nil {
		t.Fatal(err)
	}

	var steps []resource.TestStep
	for _, c := range []struct{ typ, args string }{
		{"workspace", `name = "nope"`},
		{"datastore", fmt.Sprintf("workspace = %q\n name = \"nope\"", ws)},
		{"coveragestore", fmt.Sprintf("workspace = %q\n name = \"nope\"", ws)},
		{"wms_store", fmt.Sprintf("workspace = %q\n name = \"nope\"", ws)},
		{"layer", fmt.Sprintf("workspace = %q\n name = \"nope\"", ws)},
		{"layer_group", `name = "nope"`},
		{"style", fmt.Sprintf("workspace = %q\n name = \"polygon\"", ws)}, // existe, pero es global
		{"style", fmt.Sprintf("name = %q", ws+"_local")},                  // existe, pero en el workspace
		// GeoServer responde a estos listados con una lista vacía.
		{"layers", `workspace = "nope"`},
		{"styles", `workspace = "nope"`},
	} {
		steps = append(steps, resource.TestStep{
			Config:      fmt.Sprintf("data \"geoserver_%s\" \"t\" {\n %s\n}", c.typ, c.args),
			ExpectError: regexp.MustCompile(`GeoServer [a-zA-Z ]+ not found`),
		})
	}
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: testAccProtoV6ProviderFactories, Steps: steps})
}
