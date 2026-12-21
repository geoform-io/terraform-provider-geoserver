package provider

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

func TestServiceSettingsID(t *testing.T) {
	for _, tc := range []struct {
		id, ws string
		ok     bool
	}{
		{"global", "", true},
		{"workspaces/acme", "acme", true},
		{"acme", "acme", true},
		{"workspaces/global", "global", true},
		{"workspaces/", "", false},
		{"a/b", "", false},
		{"", "", false},
	} {
		ws, err := parseServiceSettingsID(tc.id)
		if (err == nil) != tc.ok || ws != tc.ws {
			t.Errorf("parseServiceSettingsID(%q) = %q, %v", tc.id, ws, err)
		}
		if tc.ok && tc.id != "acme" && serviceSettingsID(ws) != tc.id {
			t.Errorf("serviceSettingsID(%q) = %q, want %q", ws, serviceSettingsID(ws), tc.id)
		}
	}
}

func TestSettingValues(t *testing.T) {
	lists := map[string]struct {
		in   any
		want []string
	}{
		"several": {map[string]any{"string": []any{"EPSG:4326", "EPSG:3857"}}, []string{"EPSG:4326", "EPSG:3857"}},
		"one":     {map[string]any{"string": "EPSG:4326"}, []string{"EPSG:4326"}},
		"absent":  {nil, []string{}},
		"empty":   {"", []string{}},
	}
	for name, tc := range lists {
		if got := settingStringListValue(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %#v, want %#v", name, got, tc.want)
		}
	}
	if settingIntValue(float64(25)) != 25 || settingIntValue(nil) != 0 {
		t.Error("settingIntValue")
	}
	if !settingBoolValue(true) || !settingBoolValue("true") || settingBoolValue(nil) {
		t.Error("settingBoolValue")
	}
	if settingStringValue("x") != "x" || settingStringValue(nil) != "" {
		t.Error("settingStringValue")
	}
}

func TestServiceSettings_fieldsAreUnique(t *testing.T) {
	for _, r := range []*serviceSettingsResource{
		NewWMSSettingsResource().(*serviceSettingsResource),
		NewWFSSettingsResource().(*serviceSettingsResource),
		NewWCSSettingsResource().(*serviceSettingsResource),
	} {
		attrs, keys := map[string]bool{"id": true, "workspace": true}, map[string]bool{}
		for _, f := range r.fields {
			if attrs[f.attr] || keys[f.key] {
				t.Errorf("%s: campo repetido %s/%s", r.service, f.attr, f.key)
			}
			attrs[f.attr], keys[f.key] = true, true
		}
	}
}

func TestAccWMSSettings_workspace(t *testing.T) {
	ws := "tfacc_" + acctest.RandString(8)
	const addr = "geoserver_wms_settings.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckServiceSettingsDestroyed(geoserver.ServiceWMS, ws),
		Steps: []resource.TestStep{
			{
				Config: testAccServiceSettingsConfig(ws, "wms", `
  enabled            = false
  title              = "Mapas de prueba"
  abstract           = "Servicio WMS del workspace"
  keywords           = ["mapas", "prueba"]
  srs                = ["EPSG:4326", "EPSG:3857", "EPSG:25830"]
  bbox_for_each_crs  = true
  interpolation      = "Bilinear"
  max_rendering_time = 60
  max_request_memory = 65536
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "workspaces/"+ws),
					resource.TestCheckResourceAttr(addr, "workspace", ws),
					resource.TestCheckResourceAttr(addr, "enabled", "false"),
					resource.TestCheckResourceAttr(addr, "title", "Mapas de prueba"),
					resource.TestCheckResourceAttr(addr, "abstract", "Servicio WMS del workspace"),
					resource.TestCheckResourceAttr(addr, "keywords.#", "2"),
					resource.TestCheckResourceAttr(addr, "keywords.1", "prueba"),
					resource.TestCheckResourceAttr(addr, "srs.#", "3"),
					resource.TestCheckResourceAttr(addr, "srs.2", "EPSG:25830"),
					resource.TestCheckResourceAttr(addr, "bbox_for_each_crs", "true"),
					resource.TestCheckResourceAttr(addr, "interpolation", "Bilinear"),
					resource.TestCheckResourceAttr(addr, "max_rendering_time", "60"),
					resource.TestCheckResourceAttr(addr, "max_request_memory", "65536"),
					testAccCheckServiceSettings(geoserver.ServiceWMS, ws, func(s geoserver.ServiceSettings) error {
						if s["enabled"] != false || s["title"] != "Mapas de prueba" {
							return fmt.Errorf("GeoServer no tiene los ajustes esperados: %v", s)
						}
						return nil
					}),
				),
			},
			{
				// title sale de la configuración: conserva su valor. Una lista
				// de un elemento y otra vacía tienen formatos JSON especiales.
				Config: testAccServiceSettingsConfig(ws, "wms", `
  enabled  = true
  keywords = []
  srs      = ["EPSG:4326"]
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "enabled", "true"),
					resource.TestCheckResourceAttr(addr, "title", "Mapas de prueba"),
					resource.TestCheckResourceAttr(addr, "keywords.#", "0"),
					resource.TestCheckResourceAttr(addr, "srs.#", "1"),
					resource.TestCheckResourceAttr(addr, "srs.0", "EPSG:4326"),
					resource.TestCheckResourceAttr(addr, "max_rendering_time", "60"),
				),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateId:     "workspaces/" + ws,
				ImportStateVerify: true,
			},
			{
				// Borrados fuera de Terraform: el plan los vuelve a crear.
				Config: testAccServiceSettingsConfig(ws, "wms", `
  enabled  = true
  keywords = []
  srs      = ["EPSG:4326"]
`),
				Check: func(*terraform.State) error {
					return testAccClient().DeleteServiceSettings(context.Background(), geoserver.ServiceWMS, ws)
				},
				ExpectNonEmptyPlan: true,
			},
			{
				Config: testAccServiceSettingsConfig(ws, "wms", `
  title = "Recreado"
`),
				Check: resource.TestCheckResourceAttr(addr, "title", "Recreado"),
			},
		},
	})
}

func TestAccWFSSettings_workspace(t *testing.T) {
	ws := "tfacc_" + acctest.RandString(8)
	const addr = "geoserver_wfs_settings.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckServiceSettingsDestroyed(geoserver.ServiceWFS, ws),
		Steps: []resource.TestStep{
			{
				Config: testAccServiceSettingsConfig(ws, "wfs", `
  title         = "Descargas"
  service_level = "BASIC"
  max_features  = 5000
  srs           = ["EPSG:4326", "EPSG:3857"]
  feature_bounding = false
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "service_level", "BASIC"),
					resource.TestCheckResourceAttr(addr, "max_features", "5000"),
					resource.TestCheckResourceAttr(addr, "srs.#", "2"),
					resource.TestCheckResourceAttr(addr, "feature_bounding", "false"),
					resource.TestCheckResourceAttr(addr, "enabled", "true"),
				),
			},
			{
				Config: testAccServiceSettingsConfig(ws, "wfs", `
  service_level = "TRANSACTIONAL"
  max_features  = 100
  enabled       = false
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "service_level", "TRANSACTIONAL"),
					resource.TestCheckResourceAttr(addr, "max_features", "100"),
					resource.TestCheckResourceAttr(addr, "title", "Descargas"),
					resource.TestCheckResourceAttr(addr, "enabled", "false"),
				),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateId:     ws,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccWCSSettings_workspace(t *testing.T) {
	ws := "tfacc_" + acctest.RandString(8)
	const addr = "geoserver_wcs_settings.test"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckServiceSettingsDestroyed(geoserver.ServiceWCS, ws),
		Steps: []resource.TestStep{
			{
				Config: testAccServiceSettingsConfig(ws, "wcs", `
  title               = "Coberturas"
  max_input_memory    = 1048576
  max_output_memory   = 262144
  subsampling_enabled = false
  srs                 = ["EPSG:4326"]
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "title", "Coberturas"),
					resource.TestCheckResourceAttr(addr, "max_input_memory", "1048576"),
					resource.TestCheckResourceAttr(addr, "max_output_memory", "262144"),
					resource.TestCheckResourceAttr(addr, "subsampling_enabled", "false"),
					resource.TestCheckResourceAttr(addr, "srs.#", "1"),
				),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateId:     "workspaces/" + ws,
				ImportStateVerify: true,
			},
		},
	})
}

// Los ajustes globales son compartidos por todos los tests: este test los
// restaura al terminar y no desactiva el servicio.
func TestAccWMSSettings_global(t *testing.T) {
	testAccPreCheck(t)
	ctx := context.Background()
	client := testAccClient()
	original, err := client.GetServiceSettings(ctx, geoserver.ServiceWMS, "")
	if err != nil {
		t.Fatal(err)
	}
	// Una clave ausente no se borra al escribir: el título original vacío
	// tiene que enviarse explícitamente para restaurarlo.
	if _, ok := original["title"]; !ok {
		original["title"] = ""
	}
	t.Cleanup(func() {
		if err := client.PutServiceSettings(ctx, geoserver.ServiceWMS, "", original); err != nil {
			t.Errorf("restaurando los ajustes globales de WMS: %v", err)
		}
	})
	title := "tfacc " + acctest.RandString(8)
	const addr = "geoserver_wms_settings.global"
	config := func(extra string) string {
		return fmt.Sprintf(`
resource "geoserver_wms_settings" "global" {
  title = %q
  %s
}
`, title, extra)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		// Destruir solo olvida los ajustes globales: siguen en GeoServer.
		CheckDestroy: func(*terraform.State) error {
			s, err := client.GetServiceSettings(ctx, geoserver.ServiceWMS, "")
			if err != nil {
				return err
			}
			if s["title"] != title || s["enabled"] != true {
				return fmt.Errorf("los ajustes globales cambiaron al destruir: %v", s)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: config(`max_buffer = 10`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "global"),
					resource.TestCheckNoResourceAttr(addr, "workspace"),
					resource.TestCheckResourceAttr(addr, "title", title),
					resource.TestCheckResourceAttr(addr, "max_buffer", "10"),
					resource.TestCheckResourceAttr(addr, "enabled", "true"),
					// Lo que no está en la configuración no cambia.
					testAccCheckServiceSettings(geoserver.ServiceWMS, "", func(s geoserver.ServiceSettings) error {
						if !reflect.DeepEqual(s["watermark"], original["watermark"]) ||
							!reflect.DeepEqual(s["versions"], original["versions"]) {
							return fmt.Errorf("ajustes no gestionados modificados: %v", s)
						}
						return nil
					}),
				),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateId:     "global",
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccServiceSettings_invalid(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `resource "geoserver_wms_settings" "x" { srs = ["4326"] }`,
				ExpectError: regexp.MustCompile(`must be a CRS identifier`),
			},
			{
				Config:      `resource "geoserver_wfs_settings" "x" { service_level = "FULL" }`,
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
			{
				Config:      `resource "geoserver_wms_settings" "x" { max_buffer = -1 }`,
				ExpectError: regexp.MustCompile(`must be at least 0`),
			},
		},
	})
}

func testAccServiceSettingsConfig(ws, svc, body string) string {
	return fmt.Sprintf(`
resource "geoserver_workspace" "test" {
  name = %q
}

resource "geoserver_%s_settings" "test" {
  workspace = geoserver_workspace.test.name
%s
}
`, ws, svc, body)
}

func testAccCheckServiceSettings(svc geoserver.Service, ws string, check func(geoserver.ServiceSettings) error) resource.TestCheckFunc {
	return func(*terraform.State) error {
		s, err := testAccClient().GetServiceSettings(context.Background(), svc, ws)
		if err != nil {
			return err
		}
		return check(s)
	}
}

func testAccCheckServiceSettingsDestroyed(svc geoserver.Service, ws string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		_, err := testAccClient().GetServiceSettings(context.Background(), svc, ws)
		if err == nil {
			return fmt.Errorf("los ajustes de %s del workspace %q siguen existiendo", svc, ws)
		}
		if !geoserver.IsNotFound(err) {
			return err
		}
		return nil
	}
}
