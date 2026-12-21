package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

func TestWMSResources_Schema(t *testing.T) {
	for name, factory := range map[string]func() resource.Resource{
		"wms_store": NewWMSStoreResource, "wms_layer": NewWMSLayerResource,
	} {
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

func TestHTTPURLRegexp(t *testing.T) {
	for in, want := range map[string]bool{
		"http://h/wms?request=GetCapabilities": true,
		"https://h:8443/wms":                   true,
		"file:/etc/passwd":                     false,
		"ftp://h/x":                            false,
		"http://has space/x":                   false,
		"":                                     false,
	} {
		if got := httpURLRegexp.MatchString(in); got != want {
			t.Errorf("%q: got %t, want %t", in, got, want)
		}
	}
}

// El propio GeoServer hace de servidor WMS remoto (el capabilities solo tiene
// que ser alcanzable desde GeoServer). Cubre el store; la capa en cascada
// necesita una capa remota concreta y solo tiene tests unitarios del cliente.
func TestAccWMSStore_basic(t *testing.T) {
	ws := "tfacc_" + acctest.RandString(8)
	const addr = "geoserver_wms_store.test"
	cfg := func(maxConn int) string {
		return testAccWorkspaceBlock(ws) + fmt.Sprintf(`
resource "geoserver_wms_store" "test" {
  workspace        = geoserver_workspace.test.name
  name             = "remote"
  capabilities_url = "http://localhost:8080/geoserver/wms?service=WMS&version=1.1.1&request=GetCapabilities"
  max_connections  = %d
}
`, maxConn)
	}
	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			for _, rs := range s.RootModule().Resources {
				if rs.Type != "geoserver_wms_store" {
					continue
				}
				_, err := testAccClient().GetWMSStore(context.Background(), rs.Primary.Attributes["workspace"], rs.Primary.Attributes["name"])
				if err == nil {
					return fmt.Errorf("WMS store %q still exists", rs.Primary.ID)
				}
				if !geoserver.IsNotFound(err) {
					return err
				}
			}
			return testAccCheckWorkspaceDestroyed(s)
		},
		Steps: []tfresource.TestStep{
			{
				Config: cfg(6),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "id", ws+"/remote"),
					tfresource.TestCheckResourceAttr(addr, "max_connections", "6"),
				),
			},
			{Config: cfg(10), Check: tfresource.TestCheckResourceAttr(addr, "max_connections", "10")},
			{ResourceName: addr, ImportState: true, ImportStateId: ws + "/remote", ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"password"}},
			{ResourceName: addr, ImportState: true, ImportStateId: "nope", ExpectError: regexp.MustCompile(`Expected "<workspace>/<name>"`)},
		},
	})
}
