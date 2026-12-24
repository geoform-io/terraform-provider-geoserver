package provider

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

// fixtureJNDI es el pool que define la imagen de GeoServer (POSTGRES_JNDI en
// docker-compose.yml y docker-compose.test.yml).
const fixtureJNDI = "java:comp/env/jdbc/postgres"

func TestMoreStores_Schema(t *testing.T) {
	for name, factory := range map[string]func() resource.Resource{
		"postgis_jndi_datastore": NewPostGISJNDIDataStoreResource, "shapefile_directory_datastore": NewShapefileDirectoryDataStoreResource,
		"wfs_datastore": NewWFSDataStoreResource, "imagemosaic_coveragestore": NewImageMosaicCoverageStoreResource,
	} {
		meta := &resource.MetadataResponse{}
		factory().Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "geoserver"}, meta)
		if meta.TypeName != "geoserver_"+name {
			t.Errorf("type name = %q, want geoserver_%s", meta.TypeName, name)
		}
		resp := &resource.SchemaResponse{}
		factory().Schema(context.Background(), resource.SchemaRequest{}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("%s: %v", name, resp.Diagnostics)
		}
		if diags := resp.Schema.ValidateImplementation(context.Background()); diags.HasError() {
			t.Fatalf("%s: invalid schema: %v", name, diags)
		}
	}
}

func TestNotShapefileRegexp(t *testing.T) {
	for in, want := range map[string]bool{
		"file:/data/stores":      true,
		"file:/data/stores/":     true,
		"file:data/shp":          true,
		"file:data/maps":         true,
		"file:/data/places.shp":  false,
		"file:/data/PLACES.SHP":  false,
		"":                       false,
		"file:/data/places.shp/": true,
	} {
		if got := notShapefileRegexp.MatchString(in); got != want {
			t.Errorf("%q: got %t, want %t", in, got, want)
		}
	}
}

// Cada tipo debe reconocer solo sus propios data stores, para que un import con
// el recurso equivocado falle en vez de reescribir el store.
func TestDataStoreKinds_Matches(t *testing.T) {
	jndi := NewPostGISJNDIDataStoreResource().(*dataStoreResource[postgisJNDIModel, *postgisJNDIModel]).kind
	dir := NewShapefileDirectoryDataStoreResource().(*dataStoreResource[shapefileDirectoryModel, *shapefileDirectoryModel]).kind
	wfs := NewWFSDataStoreResource().(*dataStoreResource[wfsDataStoreModel, *wfsDataStoreModel]).kind
	for name, tc := range map[string]struct {
		ds   geoserver.DataStore
		want string
	}{
		"postgis": {geoserver.DataStore{Type: "PostGIS", ConnectionParameters: geoserver.ConnectionParameters{"dbtype": "postgis", "host": "db"}}, ""},
		"jndi":    {geoserver.DataStore{Type: "PostGIS (JNDI)", ConnectionParameters: geoserver.ConnectionParameters{"dbtype": "postgis", "jndiReferenceName": "x"}}, "jndi"},
		"oracle jndi": {geoserver.DataStore{Type: "Oracle NG (JNDI)",
			ConnectionParameters: geoserver.ConnectionParameters{"dbtype": "oracle", "jndiReferenceName": "x"}}, ""},
		"directory":              {geoserver.DataStore{Type: geoserver.DataStoreTypeShapefileDirectory, ConnectionParameters: geoserver.ConnectionParameters{"url": "file:d"}}, "dir"},
		"directory as shapefile": {geoserver.DataStore{Type: "Shapefile", ConnectionParameters: geoserver.ConnectionParameters{"url": "file:d"}}, "dir"},
		"shapefile":              {geoserver.DataStore{Type: "Shapefile", ConnectionParameters: geoserver.ConnectionParameters{"url": "file:d/a.SHP"}}, ""},
		"wfs":                    {geoserver.DataStore{Type: "Web Feature Server (NG)", ConnectionParameters: geoserver.ConnectionParameters{paramWFSURL: "http://h"}}, "wfs"},
	} {
		got := ""
		for id, k := range map[string]dataStoreKind{"jndi": jndi, "dir": dir, "wfs": wfs} {
			if k.matches(&tc.ds) {
				got += id
			}
		}
		if got != tc.want {
			t.Errorf("%s: matched %q, want %q", name, got, tc.want)
		}
	}
}

func TestWFSDataStoreModel_params(t *testing.T) {
	p := geoserver.ConnectionParameters{
		"namespace": "http://ws", paramWFSUser: "old", paramWFSPassword: "crypt1:x", paramWFSTimeout: "3000", paramWFSMaxFeatures: "5",
	}
	m := wfsDataStoreModel{CapabilitiesURL: types.StringValue("http://h/wfs"), TimeoutMS: types.Int64Value(9000)}
	m.setParams(p)
	want := geoserver.ConnectionParameters{"namespace": "http://ws", paramWFSURL: "http://h/wfs", paramWFSTimeout: "9000"}
	if fmt.Sprint(p) != fmt.Sprint(want) {
		t.Fatalf("params = %v, want %v", p, want)
	}

	var got wfsDataStoreModel
	// La consola guarda 0 como "sin límite".
	if diags := got.fromParams(geoserver.ConnectionParameters{paramWFSURL: "http://h/wfs", paramWFSMaxFeatures: "0"}); diags.HasError() {
		t.Fatal(diags)
	}
	if !got.MaxFeatures.IsNull() || !got.TimeoutMS.IsNull() || !got.User.IsNull() {
		t.Errorf("unset parameters must be null: %+v", got)
	}
	if diags := got.fromParams(geoserver.ConnectionParameters{paramWFSURL: "http://h/wfs", paramWFSTimeout: "soon"}); !diags.HasError() {
		t.Error("expected an error for a non-numeric timeout")
	}
}

func TestPostGISDataStore_rejectsJNDI(t *testing.T) {
	m := postgisDataStoreModel{Workspace: types.StringValue("ws")}
	diags := m.fromAPI(&geoserver.DataStore{Name: "s", ConnectionParameters: geoserver.ConnectionParameters{
		paramDBType: "postgis", paramJNDIReference: "java:comp/env/jdbc/x"}})
	if !diags.HasError() || !strings.Contains(diags[0].Detail(), "geoserver_postgis_jndi_datastore") {
		t.Fatalf("diagnostics = %v, want a pointer to geoserver_postgis_jndi_datastore", diags)
	}
}

func TestAccPostGISJNDIDataStore_basic(t *testing.T) {
	ws := "tfacc_" + acctest.RandString(8)
	const addr = "geoserver_postgis_jndi_datastore.test"
	cfg := func(extra string) string {
		return testAccWorkspaceBlock(ws) + fmt.Sprintf(`
resource "geoserver_postgis_jndi_datastore" "test" {
  workspace           = geoserver_workspace.test.name
  name                = "pool"
  jndi_reference_name = %q
  %s
}
`, fixtureJNDI, extra)
	}
	layer := `
resource "geoserver_featuretype" "cities" {
  workspace   = geoserver_workspace.test.name
  datastore   = geoserver_postgis_jndi_datastore.test.name
  name        = "jndi_cities"
  native_name = "cities"
  srs         = "EPSG:4326"
}
`
	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStoreDestroyed("geoserver_postgis_jndi_datastore"),
		Steps: []tfresource.TestStep{
			{
				Config: cfg(`description = "pool"`),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "id", ws+"/pool"),
					tfresource.TestCheckResourceAttr(addr, "schema", "public"),
					testAccCheckDataStoreConnects(ws, "pool"),
				),
			},
			{
				PreConfig: func() { testAccSetStoreParam(t, ws, "pool", "fetch size", "500") },
				Config:    cfg(`schema = "geodata"`) + layer,
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "schema", "geodata"),
					tfresource.TestCheckNoResourceAttr(addr, "description"),
					testAccCheckDataStoreParam(ws, "pool", "fetch size", "500"),
					testAccCheckLayerPublished(ws, "jndi_cities"),
				),
			},
			{ResourceName: addr, ImportState: true, ImportStateId: ws + "/pool", ImportStateVerify: true},
		},
	})
}

func TestAccShapefileDirectoryDataStore_basic(t *testing.T) {
	ws := "tfacc_" + acctest.RandString(8)
	const addr = "geoserver_shapefile_directory_datastore.test"
	cfg := func(dir, extra string) string {
		return testAccWorkspaceBlock(ws) + fmt.Sprintf(`
resource "geoserver_shapefile_directory_datastore" "test" {
  workspace = geoserver_workspace.test.name
  name      = "shapes"
  directory = %q
  %s
}

resource "geoserver_featuretype" "places" {
  workspace = geoserver_workspace.test.name
  datastore = geoserver_shapefile_directory_datastore.test.name
  name      = "places"
  srs       = "EPSG:4326"
}
`, dir, extra)
	}
	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStoreDestroyed("geoserver_shapefile_directory_datastore"),
		Steps: []tfresource.TestStep{
			{Config: cfg(fixtureSHP, ""), ExpectError: regexp.MustCompile(`geoserver_shapefile_datastore`)},
			{
				Config: cfg("file:/data/stores", ""),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "id", ws+"/shapes"),
					testAccCheckLayerPublished(ws, "places"),
				),
			},
			{
				Config: cfg("file:/data/stores/", `description = "dir"`),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "directory", "file:/data/stores/"),
					tfresource.TestCheckResourceAttr(addr, "description", "dir"),
				),
			},
			{ResourceName: addr, ImportState: true, ImportStateId: ws + "/shapes", ImportStateVerify: true},
			{ResourceName: addr, ImportState: true, ImportStateId: "nope", ExpectError: regexp.MustCompile(`Expected "<workspace>/<name>"`)},
		},
	})
}

// El propio GeoServer hace de servidor WFS remoto: un workspace publica la
// capa y el otro la republica en cascada.
func TestAccWFSDataStore_basic(t *testing.T) {
	src, dst := "tfacc_"+acctest.RandString(8), "tfacc_"+acctest.RandString(8)
	const addr = "geoserver_wfs_datastore.test"
	source := testAccWorkspaceBlock(src) + fmt.Sprintf(`
resource "geoserver_shapefile_datastore" "src" {
  workspace = geoserver_workspace.test.name
  name      = "shp"
  file      = %q
}

resource "geoserver_featuretype" "src" {
  workspace = geoserver_workspace.test.name
  datastore = geoserver_shapefile_datastore.src.name
  name      = "places"
  srs       = "EPSG:4326"
}

resource "geoserver_workspace" "dst" {
  name = %q
}
`, fixtureSHP, dst)
	cfg := func(extra string) string {
		return source + fmt.Sprintf(`
resource "geoserver_wfs_datastore" "test" {
  workspace        = geoserver_workspace.dst.name
  name             = "remote"
  capabilities_url = "http://localhost:8080/geoserver/%[1]s/wfs?service=WFS&version=1.1.0&request=GetCapabilities"
  %[2]s
  depends_on = [geoserver_featuretype.src]
}

resource "geoserver_featuretype" "remote" {
  workspace   = geoserver_workspace.dst.name
  datastore   = geoserver_wfs_datastore.test.name
  name        = "remote_places"
  native_name = "%[1]s_places"
  srs         = "EPSG:4326"
}
`, src, extra)
	}
	auth := fmt.Sprintf("user = %q\n  password = %q\n", os.Getenv(envUsername), os.Getenv(envPassword))
	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStoreDestroyed("geoserver_wfs_datastore"),
		Steps: []tfresource.TestStep{
			{Config: cfg(`user = "x"`), ExpectError: regexp.MustCompile(`password`)},
			{
				Config: cfg(auth + "timeout_ms = 20000\n  max_features = 100"),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "id", dst+"/remote"),
					tfresource.TestCheckResourceAttr(addr, "timeout_ms", "20000"),
					tfresource.TestCheckResourceAttr(addr, "max_features", "100"),
					testAccCheckLayerPublished(dst, "remote_places"),
				),
			},
			{ResourceName: addr, ImportState: true, ImportStateId: dst + "/remote", ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"password"}},
			{
				Config: cfg("timeout_ms = 30000"),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "timeout_ms", "30000"),
					tfresource.TestCheckNoResourceAttr(addr, "max_features"),
					// Quitar las credenciales de la configuración las borra de GeoServer.
					testAccCheckDataStoreParam(dst, "remote", paramWFSUser, ""),
					testAccCheckDataStoreParam(dst, "remote", paramWFSPassword, ""),
				),
			},
		},
	})
}

func TestAccImageMosaicCoverage_basic(t *testing.T) {
	testAccPreCheck(t)
	ws := "tfacc_" + acctest.RandString(8)
	const storeAddr, covAddr = "geoserver_imagemosaic_coveragestore.test", "geoserver_coverage.test"
	// GeoServer escribe el índice junto a los granules, así que no sirve el
	// directorio de fixtures (solo lectura): se suben al data directory.
	testAccUploadGranules(t, "data/"+ws, "west.tif", "east.tif")
	cfg := func(extra string) string {
		return testAccWorkspaceBlock(ws) + fmt.Sprintf(`
resource "geoserver_imagemosaic_coveragestore" "test" {
  workspace = geoserver_workspace.test.name
  name      = "ortho"
  url       = "file:data/%[1]s"
  %[2]s
}

resource "geoserver_coverage" "test" {
  workspace     = geoserver_workspace.test.name
  coveragestore = geoserver_imagemosaic_coveragestore.test.name
  name          = "mosaico"
  native_name   = %[1]q
  srs           = "EPSG:4326"
}
`, ws, extra)
	}
	tfresource.Test(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStoreDestroyed("geoserver_imagemosaic_coveragestore"),
		Steps: []tfresource.TestStep{
			{
				Config: cfg(""),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(storeAddr, "id", ws+"/ortho"),
					tfresource.TestCheckResourceAttr(storeAddr, "enabled", "true"),
					tfresource.TestCheckResourceAttr(covAddr, "id", ws+"/ortho/mosaico"),
					testAccCheckLayerPublished(ws, "mosaico"),
				),
			},
			{Config: cfg(`description = "ortofoto"`), Check: tfresource.TestCheckResourceAttr(storeAddr, "description", "ortofoto")},
			{ResourceName: storeAddr, ImportState: true, ImportStateId: ws + "/ortho", ImportStateVerify: true},
			{
				// Un mosaico no se puede adoptar con el recurso de GeoTIFF.
				Config: cfg(`description = "ortofoto"`) + `
resource "geoserver_geotiff_coveragestore" "wrong" {
  workspace = geoserver_workspace.test.name
  name      = "ortho"
  url       = "file:x.tif"
}
`,
				ResourceName: "geoserver_geotiff_coveragestore.wrong", ImportState: true, ImportStateId: ws + "/ortho",
				ExpectError: regexp.MustCompile(`Not a GeoTIFF coverage store`),
			},
		},
	})
}

// testAccSetStoreParam cambia un parámetro de conexión a espaldas de Terraform.
func testAccSetStoreParam(t *testing.T, ws, name, key, value string) {
	t.Helper()
	ds, err := testAccClient().GetDataStore(context.Background(), ws, name)
	if err != nil {
		t.Fatal(err)
	}
	ds.ConnectionParameters[key] = value
	if err := testAccClient().UpdateDataStore(context.Background(), ws, name, *ds); err != nil {
		t.Fatal(err)
	}
}

// testAccUploadGranules copia dem.tif con cada nombre en dir (relativo al data
// directory) mediante la API de recursos y borra dir al terminar.
func testAccUploadGranules(t *testing.T, dir string, names ...string) {
	t.Helper()
	tif, err := os.ReadFile("../../test/testdata/stores/dem.tif")
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, path string, body []byte) {
		t.Helper()
		req, err := http.NewRequest(method, strings.TrimSuffix(os.Getenv(envURL), "/")+"/rest/resource/"+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.SetBasicAuth(os.Getenv(envUsername), os.Getenv(envPassword))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 300 {
			t.Fatalf("%s %s: HTTP %d", method, path, resp.StatusCode)
		}
	}
	t.Cleanup(func() { send(http.MethodDelete, dir, nil) })
	for _, n := range names {
		send(http.MethodPut, dir+"/"+n, tif)
	}
}
