package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

func TestGWCResources_Schema(t *testing.T) {
	for _, r := range []resource.Resource{NewGWCLayerResource(), NewGWCGridSetResource()} {
		resp := &resource.SchemaResponse{}
		r.Schema(context.Background(), resource.SchemaRequest{}, resp)
		if diags := resp.Schema.ValidateImplementation(context.Background()); resp.Diagnostics.HasError() || diags.HasError() {
			t.Fatalf("invalid schema: %v %v", resp.Diagnostics, diags)
		}
	}
}

// El modelo se traduce a la capa de GWC y vuelve igual, sin perder lo que el
// recurso no gestiona.
func TestGWCLayerModel_RoundTrip(t *testing.T) {
	ctx := context.Background()
	two := 2
	src := &geoserver.GWCLayer{
		Name: "acme:roads", Enabled: true, MimeFormats: []string{"image/png8", "image/jpeg"},
		GridSubsets: []geoserver.GWCGridSubset{
			{GridSetName: "utm", ZoomStart: &two, Extent: &geoserver.GWCExtent{Coords: []float64{1, 2, 3, 4.5}}},
			{GridSetName: "EPSG:4326"},
		},
		MetaWidthHeight: []int{2, 3}, ExpireCache: 60, ExpireClients: -1, Gutter: 10, BlobStoreID: "s3",
	}
	var m gwcLayerModel
	m.fill(ctx, src)
	if m.InMemoryCached.ValueBool() || m.MetatileHeight.ValueInt64() != 3 || m.BlobStoreID.ValueString() != "s3" {
		t.Fatalf("modelo inesperado: %+v", m)
	}

	// Sin in_memory_cached en la configuración (desconocido en el plan) no se envía.
	m.InMemoryCached = types.BoolUnknown()
	existing := &geoserver.GWCLayer{ID: "LayerInfoImpl-1", MimeFormats: []string{"x"}}
	if diags := m.apply(ctx, existing); diags.HasError() {
		t.Fatal(diags)
	}
	if existing.ID != "LayerInfoImpl-1" || existing.InMemoryCached != nil {
		t.Errorf("apply debe conservar id e inMemoryCached desconocido: %+v", existing)
	}
	existing.ID = ""
	// apply ordena formatos y gridsets; el resto debe coincidir.
	var back gwcLayerModel
	back.fill(ctx, existing)
	if !back.GridSubsets.Equal(m.GridSubsets) || !back.MimeFormats.Equal(m.MimeFormats) ||
		!back.ExpireClients.Equal(m.ExpireClients) || !back.Gutter.Equal(m.Gutter) || !back.MetatileWidth.Equal(m.MetatileWidth) {
		t.Fatalf("ida y vuelta:\n%+v\n%+v", back, m)
	}
	gs := existing.GridSubsets[1]
	if gs.GridSetName != "utm" || *gs.ZoomStart != 2 || gs.ZoomStop != nil || gs.Extent.Coords[3] != 4.5 {
		t.Fatalf("gridSubset: %+v", gs)
	}

	// Un gridset sin extent en el modelo se queda sin él aunque GeoServer guarde
	// los límites de la capa; uno con extent refleja el del servidor.
	filled := *existing
	filled.GridSubsets = []geoserver.GWCGridSubset{
		{GridSetName: "EPSG:4326", Extent: &geoserver.GWCExtent{Coords: []float64{-6, 37, 2, 41}}},
		{GridSetName: "utm", Extent: &geoserver.GWCExtent{Coords: []float64{9, 9, 9, 9}}},
	}
	m.fill(ctx, &filled)
	var subs []gridSubsetModel
	if diags := m.GridSubsets.ElementsAs(ctx, &subs, false); diags.HasError() {
		t.Fatal(diags)
	}
	for _, s := range subs {
		if got := len(s.Extent.Elements()); (s.GridSet.ValueString() == "EPSG:4326") != (got == 0) {
			t.Errorf("extent de %s = %v", s.GridSet, s.Extent)
		}
	}

	// in_memory_cached explícito sí se envía.
	m.InMemoryCached = types.BoolValue(false)
	if m.apply(ctx, existing); existing.InMemoryCached == nil || *existing.InMemoryCached {
		t.Errorf("in_memory_cached=false no se envió")
	}
}

func TestGWCGridSetModel_ScaleNamesCount(t *testing.T) {
	var m gwcGridSetModel
	mpu := 1.0
	m.fill(&geoserver.GridSet{Name: "g", SRS: geoserver.GridSetSRS{Number: 3857}, Extent: geoserver.GWCExtent{Coords: []float64{0, 0, 1, 1}},
		Resolutions: []float64{2, 1}, MetersPerUnit: &mpu, PixelSize: 0.00028, ScaleNames: []string{"a", "b"}, TileWidth: 256, TileHeight: 256})
	g, diags := m.gridSet(context.Background())
	if diags.HasError() || len(g.Resolutions) != 2 || g.ScaleDenominators != nil || *g.MetersPerUnit != 1 || g.ScaleNames[1] != "b" {
		t.Fatalf("gridset: %+v %v", g, diags)
	}
	m.Resolutions = floatListValue([]float64{4, 2, 1})
	if _, diags := m.gridSet(context.Background()); !diags.HasError() {
		t.Fatal("esperaba error: 3 niveles y 2 nombres")
	}
}

func testAccGWCConfig(ws, table, gridset, layerBody string) string {
	return testAccGWCGridSetConfig(ws, table, gridset) + fmt.Sprintf(`
resource "geoserver_gwc_layer" "test" {
  layer = "${geoserver_workspace.test.name}:${geoserver_featuretype.test.name}"
  %s
}
`, layerBody)
}

func testAccGWCGridSetConfig(ws, table, gridset string) string {
	return testAccFeatureTypeConfig(ws, fmt.Sprintf(`native_name = %q`, table)) + fmt.Sprintf(`
resource "geoserver_gwc_gridset" "test" {
  name               = %q
  description        = "Web Mercator, 3 levels"
  srs                = 3857
  extent             = [-20037508.34, -20037508.34, 20037508.34, 20037508.34]
  scale_denominators = [559082264.0287178, 279541132.0143589, 139770566.00717944]
}
`, gridset)
}

func TestAccGWC_basic(t *testing.T) {
	testAccPreCheck(t)
	ws := "tfacc_" + acctest.RandString(8)
	gridset := "tfacc_" + acctest.RandString(8)
	table := testAccCreateTable(t)
	layer := ws + ":cities"
	const addr = "geoserver_gwc_layer.test"
	const gsAddr = "geoserver_gwc_gridset.test"

	tuned := `
  mime_formats    = ["image/png8"]
  metatile_width  = 2
  metatile_height = 2
  gutter          = 8
  expire_cache    = 60
  expire_clients  = 600
  grid_subsets = [
    { grid_set = "EPSG:4326", zoom_start = 0, zoom_stop = 10, extent = [-10, 35, 5, 44] },
    # Con extent en todos, el import reproduce exactamente el estado.
    { grid_set = geoserver_gwc_gridset.test.name, extent = [-500000, 4900000, 300000, 5100000] },
  ]`

	tfresource.Test(t, tfresource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if _, err := testAccClient().GetGWCLayer(context.Background(), layer); !geoserver.IsNotFound(err) {
				return fmt.Errorf("tile layer %s still exists (err=%v)", layer, err)
			}
			if _, err := testAccClient().GetGridSet(context.Background(), gridset); !geoserver.IsNotFound(err) {
				return fmt.Errorf("gridset %s still exists (err=%v)", gridset, err)
			}
			return testAccCheckFeatureTypeDestroyed(s)
		},
		Steps: []tfresource.TestStep{
			{
				// Solo la capa: se quedan los formatos y gridsets que GeoServer puso
				// al publicarla (varían entre versiones).
				Config: testAccGWCConfig(ws, table, gridset, ""),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "id", layer),
					tfresource.TestCheckResourceAttr(addr, "enabled", "true"),
					tfresource.TestCheckTypeSetElemAttr(addr, "mime_formats.*", "image/png"),
					tfresource.TestCheckTypeSetElemNestedAttrs(addr, "grid_subsets.*", map[string]string{"grid_set": "EPSG:900913"}),
					tfresource.TestCheckResourceAttr(addr, "metatile_width", "4"),
					tfresource.TestCheckResourceAttrSet(addr, "in_memory_cached"),
					tfresource.TestCheckResourceAttr(gsAddr, "scale_names.#", "3"),
					tfresource.TestCheckResourceAttr(gsAddr, "scale_names.0", gridset+":0"),
					tfresource.TestCheckResourceAttr(gsAddr, "meters_per_unit", "1"),
					tfresource.TestCheckNoResourceAttr(gsAddr, "resolutions"),
				),
			},
			{
				Config: testAccGWCConfig(ws, table, gridset, tuned),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "mime_formats.#", "1"),
					tfresource.TestCheckResourceAttr(addr, "expire_clients", "600"),
					tfresource.TestCheckTypeSetElemNestedAttrs(addr, "grid_subsets.*", map[string]string{
						"grid_set": "EPSG:4326", "zoom_stop": "10", "extent.#": "4", "extent.3": "44",
					}),
					testAccCheckTile(layer, gridset, gridset+":0", "image/png8", "max-age=600"),
				),
			},
			{ResourceName: addr, ImportState: true, ImportStateId: layer, ImportStateVerify: true},
			{ResourceName: gsAddr, ImportState: true, ImportStateId: gridset, ImportStateVerify: true},
			{
				// Deriva: alguien cambia los formatos a mano.
				PreConfig: func() {
					l, err := testAccClient().GetGWCLayer(context.Background(), layer)
					if err != nil {
						t.Fatal(err)
					}
					l.MimeFormats = []string{"image/jpeg"}
					if err := testAccClient().PutGWCLayer(context.Background(), *l); err != nil {
						t.Fatal(err)
					}
				},
				Config: testAccGWCConfig(ws, table, gridset, tuned),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "mime_formats.#", "1"),
					tfresource.TestCheckTypeSetElemAttr(addr, "mime_formats.*", "image/png8"),
				),
			},
		},
	})
}

// testAccCheckTile pide una tesela por WMTS y comprueba que es una imagen con
// la caducidad de cliente esperada.
func testAccCheckTile(layer, matrixSet, matrix, format, cacheControl string) tfresource.TestCheckFunc {
	return func(*terraform.State) error {
		q := url.Values{"SERVICE": {"WMTS"}, "REQUEST": {"GetTile"}, "VERSION": {"1.0.0"}, "LAYER": {layer},
			"STYLE": {""}, "TILEMATRIXSET": {matrixSet}, "TILEMATRIX": {matrix}, "TILEROW": {"0"}, "TILECOL": {"0"}, "FORMAT": {format}}
		base := strings.TrimSuffix(strings.TrimRight(os.Getenv(envURL), "/"), "/rest")
		req, err := http.NewRequest(http.MethodGet, base+"/gwc/service/wmts?"+q.Encode(), nil)
		if err != nil {
			return err
		}
		req.SetBasicAuth(os.Getenv(envUsername), os.Getenv(envPassword))
		resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
		if err != nil {
			return err
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
			return fmt.Errorf("GetTile %s: %d %s", layer, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
		if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, cacheControl) {
			return fmt.Errorf("Cache-Control = %q, want %q", cc, cacheControl)
		}
		return nil
	}
}
