//go:build integration

package geoserver_test

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
	"github.com/geoform-io/terraform-provider-geoserver/internal/testenv"
)

func sorted(v []string) []string {
	out := append([]string(nil), v...)
	sort.Strings(out)
	return out
}

// Grupos, pertenencia y roles de grupo contra un GeoServer real: confirma las
// rutas y los formatos JSON que el cliente asume en cada versión soportada.
func TestIntegration_SecurityGroups(t *testing.T) {
	ctx := context.Background()
	c := geoserver.NewClient(testenv.URL(), testenv.User(), testenv.Pass())
	const (
		group = "geoform_it_group"
		role  = "ROLE_GEOFORM_IT_GROUP"
		u1    = "geoform_it_gu1"
		u2    = "geoform_it_gu2"
	)
	cleanup := func() {
		_ = c.UnassignGroupRole(ctx, group, role)
		_ = c.DeleteGroup(ctx, group)
		_ = c.DeleteUser(ctx, u1)
		_ = c.DeleteUser(ctx, u2)
		_ = c.DeleteRole(ctx, role)
	}
	cleanup()
	t.Cleanup(cleanup)

	for _, u := range []string{u1, u2} {
		if err := c.CreateUser(ctx, geoserver.User{Name: u, Password: "It-group-pw-1", Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}

	// Grupo vacío: existe, sin miembros ni roles.
	if err := c.CreateGroup(ctx, group); err != nil {
		t.Fatal(err)
	}
	if ok, err := c.GroupExists(ctx, group); err != nil || !ok {
		t.Fatalf("el grupo debía existir: %v %v", ok, err)
	}
	if m, err := c.GroupUsers(ctx, group); err != nil || len(m) != 0 {
		t.Fatalf("grupo nuevo con miembros: %v %v", m, err)
	}
	if r, err := c.GroupRoles(ctx, group); err != nil || len(r) != 0 {
		t.Fatalf("grupo nuevo con roles: %v %v", r, err)
	}

	// Uno y luego dos miembros (los formatos de lista con 1 y con N elementos difieren en algunas versiones).
	for i, u := range []string{u1, u2} {
		if err := c.AddUserToGroup(ctx, u, group); err != nil {
			t.Fatal(err)
		}
		m, err := c.GroupUsers(ctx, group)
		if err != nil || len(m) != i+1 {
			t.Fatalf("miembros tras añadir %s: %v %v", u, m, err)
		}
	}
	if m, _ := c.GroupUsers(ctx, group); !reflect.DeepEqual(sorted(m), []string{u1, u2}) {
		t.Fatalf("miembros: %v", m)
	}
	if err := c.RemoveUserFromGroup(ctx, u1, group); err != nil {
		t.Fatal(err)
	}
	if m, _ := c.GroupUsers(ctx, group); !reflect.DeepEqual(m, []string{u2}) {
		t.Fatalf("miembros tras quitar %s: %v", u1, m)
	}

	// Roles del grupo.
	if err := c.AssignGroupRole(ctx, group, role); err != nil {
		t.Fatal(err)
	}
	if r, err := c.GroupRoles(ctx, group); err != nil || !reflect.DeepEqual(r, []string{role}) {
		t.Fatalf("roles del grupo: %v %v", r, err)
	}
	if err := c.UnassignGroupRole(ctx, group, role); err != nil {
		t.Fatal(err)
	}
	if r, err := c.GroupRoles(ctx, group); err != nil || len(r) != 0 {
		t.Fatalf("roles tras quitar: %v %v", r, err)
	}

	if err := c.DeleteGroup(ctx, group); err != nil {
		t.Fatal(err)
	}
	if ok, err := c.GroupExists(ctx, group); err != nil || ok {
		t.Fatalf("el grupo debía haberse borrado: %v %v", ok, err)
	}
}

// Reglas de servicio contra un GeoServer real. Se usa WPS, que ningún otro test
// toca, porque los paquetes de integración se ejecutan en paralelo sobre el
// mismo GeoServer y una regla sobre WMS/WFS podría afectarles.
func TestIntegration_ServiceRulesAndCatalogMode(t *testing.T) {
	ctx := context.Background()
	c := geoserver.NewClient(testenv.URL(), testenv.User(), testenv.Pass())
	const key = "wps.DescribeProcess"
	cleanup := func() { _ = c.DeleteServiceRule(ctx, key) }
	cleanup()
	t.Cleanup(cleanup)

	if err := c.CreateServiceRule(ctx, key, []string{"ROLE_B", "ROLE_A"}); err != nil {
		t.Fatal(err)
	}
	rules, err := c.ServiceRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := sorted(splitComma(rules[key])); !reflect.DeepEqual(got, []string{"ROLE_A", "ROLE_B"}) {
		t.Fatalf("regla leída: %q (todas: %v)", rules[key], rules)
	}
	if err := c.CreateServiceRule(ctx, key, []string{"ROLE_A"}); !geoserver.IsConflict(err) {
		t.Fatalf("crear una regla existente debía dar 409: %v", err)
	}
	if err := c.UpdateServiceRule(ctx, key, []string{"ROLE_A"}); err != nil {
		t.Fatal(err)
	}
	if rules, _ := c.ServiceRules(ctx); rules[key] != "ROLE_A" {
		t.Fatalf("regla tras actualizar: %q", rules[key])
	}
	if err := c.DeleteServiceRule(ctx, key); err != nil {
		t.Fatal(err)
	}
	if rules, _ := c.ServiceRules(ctx); rules[key] != "" {
		t.Fatalf("la regla debía haberse borrado: %v", rules)
	}
	// Borrar una regla inexistente: el provider lo trata como ya borrada.
	if err := c.DeleteServiceRule(ctx, key); err != nil && !geoserver.IsConflict(err) && !geoserver.IsNotFound(err) {
		t.Fatalf("borrar una regla inexistente: %v", err)
	}

	// El modo de catálogo es global y otros paquetes lo cambian en paralelo:
	// aquí solo se lee (la escritura se prueba en los tests de aceptación).
	mode, err := c.CatalogMode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	switch mode {
	case geoserver.CatalogModeHide, geoserver.CatalogModeMixed, geoserver.CatalogModeChallenge:
	default:
		t.Fatalf("modo de catálogo inesperado: %q", mode)
	}
}

func splitComma(s string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			if i > start {
				out = append(out, s[start:i])
			}
			start = i + 1
		}
	}
	return out
}
