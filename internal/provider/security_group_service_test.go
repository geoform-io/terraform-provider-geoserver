package provider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

const testAccGroupPassword = "Tf-acc-group-pw-1"

func testAccGroupConfig(sfx, members, ruleRoles string) string {
	return fmt.Sprintf(`
resource "geoserver_security_role" "reader" {
  name = "ROLE_TFGRP_%[1]s"
}

resource "geoserver_security_user" "member" {
  name     = "tfgrp_m_%[1]s"
  password = %[4]q
}

resource "geoserver_security_user" "outsider" {
  name     = "tfgrp_o_%[1]s"
  password = %[4]q
}

# Members get ROLE_TFGRP_* only through the group.
resource "geoserver_security_group" "test" {
  name    = "tfgrp_%[1]s"
  members = [%[2]s]
  roles   = [geoserver_security_role.reader.name]
}

resource "geoserver_security_service_rule" "caps" {
  service = "wms"
  method  = "GetCapabilities"
  roles   = [%[3]s]
}
`, sfx, members, ruleRoles, testAccGroupPassword)
}

// testAccWMSCapsStatus waits until a WMS GetCapabilities as user (anonymous
// when empty) answers one of want: GeoServer applies security changes, and
// its authentication cache expires, a moment after the REST call returns.
func testAccWMSCapsStatus(user string, want ...int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		url := os.Getenv(envURL) + "/wms?service=WMS&version=1.3.0&request=GetCapabilities"
		deadline := time.Now().Add(30 * time.Second)
		for {
			req, err := http.NewRequest(http.MethodGet, url, nil)
			if err != nil {
				return err
			}
			if user != "" {
				req.SetBasicAuth(user, testAccGroupPassword)
			}
			resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
			if err != nil {
				return err
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			resp.Body.Close()
			for _, w := range want {
				if resp.StatusCode == w {
					return nil
				}
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("GetCapabilities as %q: status %d, want %v: %.200s", user, resp.StatusCode, want, body)
			}
			time.Sleep(time.Second)
		}
	}
}

func TestAccSecurityGroupAndServiceRule_lifecycle(t *testing.T) {
	sfx := acctest.RandString(6)
	member, outsider := "tfgrp_m_"+sfx, "tfgrp_o_"+sfx
	group := "tfgrp_" + sfx
	m := "geoserver_security_user.member.name"
	o := "geoserver_security_user.outsider.name"
	reader := "geoserver_security_role.reader.name"

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGroupDestroyed(sfx),
		Steps: []resource.TestStep{
			{
				// The rule only lets ROLE_TFGRP_* call GetCapabilities; the member
				// has that role through the group alone.
				Config: testAccGroupConfig(sfx, m, reader),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("geoserver_security_group.test", "id", group),
					resource.TestCheckResourceAttr("geoserver_security_group.test", "members.#", "1"),
					resource.TestCheckTypeSetElemAttr("geoserver_security_group.test", "members.*", member),
					resource.TestCheckResourceAttr("geoserver_security_group.test", "roles.#", "1"),
					resource.TestCheckResourceAttr("geoserver_security_service_rule.caps", "id", "wms.GetCapabilities"),
					testAccWMSCapsStatus(member, http.StatusOK),
					testAccWMSCapsStatus(outsider, http.StatusUnauthorized, http.StatusForbidden),
					testAccWMSCapsStatus("", http.StatusUnauthorized, http.StatusForbidden),
				),
			},
			{
				// Membership is authoritative: the member leaves, the outsider joins.
				// Rule roles change in place. (No HTTP checks here: GeoServer caches
				// the roles of users that already authenticated.)
				Config: testAccGroupConfig(sfx, o, reader+`, "ROLE_ADMINISTRATOR"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("geoserver_security_group.test", "members.#", "1"),
					resource.TestCheckTypeSetElemAttr("geoserver_security_group.test", "members.*", outsider),
					resource.TestCheckResourceAttr("geoserver_security_service_rule.caps", "roles.#", "2"),
					func(*terraform.State) error {
						users, err := testAccClient().GroupUsers(context.Background(), group)
						if err != nil || len(users) != 1 || users[0] != outsider {
							return fmt.Errorf("members in GeoServer: %v (%v)", users, err)
						}
						return nil
					},
				),
			},
			{
				// Drift: someone removes the member by hand; the next plan puts it back.
				Config: testAccGroupConfig(sfx, o, reader+`, "ROLE_ADMINISTRATOR"`),
				Check: func(*terraform.State) error {
					return testAccClient().RemoveUserFromGroup(context.Background(), outsider, group)
				},
				ExpectNonEmptyPlan: true,
			},
			{
				Config: testAccGroupConfig(sfx, o, reader+`, "ROLE_ADMINISTRATOR"`),
				Check:  resource.TestCheckTypeSetElemAttr("geoserver_security_group.test", "members.*", outsider),
			},
			{
				ResourceName:      "geoserver_security_group.test",
				ImportState:       true,
				ImportStateId:     group,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "geoserver_security_service_rule.caps",
				ImportState:       true,
				ImportStateId:     "wms.GetCapabilities",
				ImportStateVerify: true,
			},
		},
	})
}

// A group without members or roles in its configuration leaves them alone.
func TestAccSecurityGroup_unmanagedMembership(t *testing.T) {
	sfx := acctest.RandString(6)
	group, user := "tfgrp_"+sfx, "tfgrp_m_"+sfx
	config := fmt.Sprintf(`
resource "geoserver_security_user" "member" {
  name     = %[2]q
  password = %[3]q
}

resource "geoserver_security_group" "test" {
  name       = %[1]q
  depends_on = [geoserver_security_user.member]
}
`, group, user, testAccGroupPassword)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckGroupDestroyed(sfx),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("geoserver_security_group.test", "members.#", "0"),
					resource.TestCheckResourceAttr("geoserver_security_group.test", "roles.#", "0"),
					func(*terraform.State) error {
						return testAccClient().AddUserToGroup(context.Background(), user, group)
					},
				),
			},
			{
				// The membership added outside Terraform shows up and stays.
				Config:   config,
				PlanOnly: true,
			},
			{
				Config: config,
				Check:  resource.TestCheckTypeSetElemAttr("geoserver_security_group.test", "members.*", user),
			},
		},
	})
}

func testAccCheckGroupDestroyed(sfx string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		ctx, c := context.Background(), testAccClient()
		if ok, err := c.GroupExists(ctx, "tfgrp_"+sfx); err != nil || ok {
			return fmt.Errorf("group tfgrp_%s still exists (%v)", sfx, err)
		}
		rules, err := c.ServiceRules(ctx)
		if err != nil {
			return err
		}
		if v, ok := rules["wms.GetCapabilities"]; ok {
			return fmt.Errorf("service rule wms.GetCapabilities still exists: %s", v)
		}
		for _, u := range []string{"tfgrp_m_" + sfx, "tfgrp_o_" + sfx} {
			if _, err := c.GetUser(ctx, u); !geoserver.IsNotFound(err) {
				return fmt.Errorf("user %s still exists (%v)", u, err)
			}
		}
		return nil
	}
}

func TestAccSecurityCatalogMode(t *testing.T) {
	config := func(mode string) string {
		return fmt.Sprintf(`
resource "geoserver_security_catalog_mode" "this" {
  mode = %q
}
`, mode)
	}
	modeIs := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			got, err := testAccClient().CatalogMode(context.Background())
			if err != nil || got != want {
				return fmt.Errorf("catalog mode in GeoServer = %q (%v), want %q", got, err, want)
			}
			return nil
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             modeIs(geoserver.CatalogModeHide),
		Steps: []resource.TestStep{
			{
				Config: config("MIXED"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("geoserver_security_catalog_mode.this", "id", "catalog"),
					resource.TestCheckResourceAttr("geoserver_security_catalog_mode.this", "mode", "MIXED"),
					modeIs("MIXED"),
				),
			},
			{
				Config: config("CHALLENGE"),
				Check:  modeIs("CHALLENGE"),
			},
			{
				// Drift: changed by hand, detected and put back.
				Config: config("CHALLENGE"),
				Check: func(*terraform.State) error {
					return testAccClient().SetCatalogMode(context.Background(), geoserver.CatalogModeMixed)
				},
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config("CHALLENGE"),
				Check:  modeIs("CHALLENGE"),
			},
			{
				ResourceName:      "geoserver_security_catalog_mode.this",
				ImportState:       true,
				ImportStateId:     "catalog",
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccSecurityRules_invalidInput(t *testing.T) {
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "geoserver_security_service_rule" "bad" {
  service = "w.ms"
  roles   = ["ROLE_X"]
}`,
				ExpectError: regexp.MustCompile(`without '\.'`),
			},
			{
				Config: `
resource "geoserver_security_catalog_mode" "bad" {
  mode = "OPEN"
}`,
				ExpectError: regexp.MustCompile(`must be one of`),
			},
			{
				Config: `
resource "geoserver_security_group" "bad" {
  name = "with space"
}`,
				ExpectError: regexp.MustCompile(`must contain only`),
			},
		},
	})
}
