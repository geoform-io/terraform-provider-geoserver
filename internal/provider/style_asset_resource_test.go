package provider

import (
	"context"
	"encoding/base64"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

func TestStyleAssetResource_Schema(t *testing.T) {
	resp := &resource.SchemaResponse{}
	NewStyleAssetResource().Schema(context.Background(), resource.SchemaRequest{}, resp)
	if diags := resp.Schema.ValidateImplementation(context.Background()); resp.Diagnostics.HasError() || diags.HasError() {
		t.Fatalf("invalid schema: %v %v", resp.Diagnostics, diags)
	}
}

func TestAccStyleAsset_basic(t *testing.T) {
	ws := "tfacc_" + acctest.RandString(8)
	const addr = "geoserver_style_asset.test"
	cfg := func(name, content string) string {
		return testAccWorkspaceBlock(ws) + fmt.Sprintf(`
resource "geoserver_style_asset" "test" {
  workspace      = geoserver_workspace.test.name
  name           = %q
  content_base64 = %q
}
`, name, base64.StdEncoding.EncodeToString([]byte(content)))
	}
	tfresource.Test(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			for _, rs := range s.RootModule().Resources {
				if rs.Type != "geoserver_style_asset" {
					continue
				}
				_, err := testAccClient().GetStyleAsset(context.Background(), rs.Primary.Attributes["workspace"], rs.Primary.Attributes["name"])
				if err == nil {
					return fmt.Errorf("style asset %q still exists", rs.Primary.ID)
				}
				if !geoserver.IsNotFound(err) {
					return err
				}
			}
			return testAccCheckWorkspaceDestroyed(s)
		},
		Steps: []tfresource.TestStep{
			{
				Config: cfg("icons/marker.png", "v1"),
				Check: tfresource.ComposeAggregateTestCheckFunc(
					tfresource.TestCheckResourceAttr(addr, "id", ws+"/icons/marker.png"),
					// sha256("v1")
					tfresource.TestCheckResourceAttr(addr, "content_sha256", "3bfc269594ef649228e9a74bab00f042efc91d5acc6fbee31a382e80d42388fe"),
					testAccCheckStyleAssetContent(ws, "icons/marker.png", "v1"),
				),
			},
			{
				Config: cfg("icons/marker.png", "v2"),
				Check:  testAccCheckStyleAssetContent(ws, "icons/marker.png", "v2"),
			},
			{ResourceName: addr, ImportState: true, ImportStateId: ws + "/icons/marker.png", ImportStateVerify: true},
			{
				Config:      cfg("rojo.sld", "x"),
				ExpectError: regexp.MustCompile(`geoserver_style`),
			},
		},
	})
}

func testAccCheckStyleAssetContent(ws, name, want string) tfresource.TestCheckFunc {
	return func(*terraform.State) error {
		got, err := testAccClient().GetStyleAsset(context.Background(), ws, name)
		if err != nil || string(got) != want {
			return fmt.Errorf("style asset %s/%s = %q (err=%v), want %q", ws, name, got, err, want)
		}
		return nil
	}
}
