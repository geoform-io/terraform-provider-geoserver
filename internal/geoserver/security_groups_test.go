package geoserver_test

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

func TestGroups_ListShapes(t *testing.T) {
	// GeoServer has used several JSON shapes for name lists across versions.
	for body, want := range map[string][]string{
		`{"groups":["a","b"]}`:                        {"a", "b"},
		`{"groups":"a"}`:                              {"a"},
		`{"groups":[{"groupName":"a"},{"name":"b"}]}`: {"a", "b"},
		`{"groups":{"groupName":"a"}}`:                {"a"},
		`{"groups":""}`:                               nil,
		`{"groups":[]}`:                               nil,
		`{}`:                                          nil,
		`{"groups":null}`:                             nil,
	} {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/geoserver/rest/security/usergroup/groups.json" {
				t.Errorf("path: %s", r.URL.Path)
			}
			io.WriteString(w, body)
		})
		got, err := c.ListGroups(context.Background())
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v (%v), want %v", body, got, err, want)
		}
	}
}

func TestGroups_Calls(t *testing.T) {
	var calls []string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch {
		case strings.HasSuffix(r.URL.Path, "/groups.json"):
			io.WriteString(w, `{"groups":["editors"]}`)
		case strings.HasSuffix(r.URL.Path, "/users.json"):
			io.WriteString(w, `{"users":[{"userName":"alice","enabled":true},{"userName":"bob","enabled":false}]}`)
		case r.Method == http.MethodGet:
			io.WriteString(w, `{"roles":["ROLE_EDITOR"]}`)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/group/editors") && !strings.Contains(r.URL.Path, "/user/") && !strings.Contains(r.URL.Path, "/role/"):
			w.WriteHeader(http.StatusCreated) // creation may answer 201 or 200
		}
	})
	ctx := context.Background()
	if ok, err := c.GroupExists(ctx, "editors"); err != nil || !ok {
		t.Fatalf("GroupExists editors: %v %v", ok, err)
	}
	if ok, err := c.GroupExists(ctx, "ghost"); err != nil || ok {
		t.Fatalf("GroupExists ghost: %v %v", ok, err)
	}
	if u, err := c.GroupUsers(ctx, "editors"); err != nil || !reflect.DeepEqual(u, []string{"alice", "bob"}) {
		t.Fatalf("GroupUsers: %v %v", u, err)
	}
	if r, err := c.GroupRoles(ctx, "editors"); err != nil || !reflect.DeepEqual(r, []string{"ROLE_EDITOR"}) {
		t.Fatalf("GroupRoles: %v %v", r, err)
	}
	for _, err := range []error{
		c.CreateGroup(ctx, "editors"),
		c.AddUserToGroup(ctx, "alice", "editors"),
		c.RemoveUserFromGroup(ctx, "alice", "editors"),
		c.AssignGroupRole(ctx, "editors", "ROLE_EDITOR"),
		c.UnassignGroupRole(ctx, "editors", "ROLE_EDITOR"),
		c.DeleteGroup(ctx, "editors"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		"GET /geoserver/rest/security/usergroup/groups.json",
		"GET /geoserver/rest/security/usergroup/groups.json",
		"GET /geoserver/rest/security/usergroup/group/editors/users.json",
		"GET /geoserver/rest/security/roles/group/editors.json",
		"POST /geoserver/rest/security/usergroup/group/editors",
		"POST /geoserver/rest/security/usergroup/user/alice/group/editors",
		"DELETE /geoserver/rest/security/usergroup/user/alice/group/editors",
		"POST /geoserver/rest/security/roles/role/ROLE_EDITOR/group/editors",
		"DELETE /geoserver/rest/security/roles/role/ROLE_EDITOR/group/editors",
		"DELETE /geoserver/rest/security/usergroup/group/editors",
	}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls:\n%s", strings.Join(calls, "\n"))
	}
}

func TestGroups_CreateErrorIsReported(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "already exists", http.StatusInternalServerError)
	})
	if err := c.CreateGroup(context.Background(), "editors"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("expected 500 error, got %v", err)
	}
}

func TestServiceRules(t *testing.T) {
	var got []string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(body))
		switch {
		case r.Method == http.MethodGet:
			io.WriteString(w, `{"wfs.Transaction":"ROLE_EDITOR,ROLE_ADMIN"}`)
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/ghost.*"):
			http.Error(w, "rule not found", http.StatusConflict)
		}
	})
	ctx := context.Background()
	rules, err := c.ServiceRules(ctx)
	if err != nil || rules["wfs.Transaction"] != "ROLE_EDITOR,ROLE_ADMIN" {
		t.Fatalf("rules=%v err=%v", rules, err)
	}
	for _, err := range []error{
		c.CreateServiceRule(ctx, "wms.GetMap", []string{"ROLE_A", "ROLE_B"}),
		c.UpdateServiceRule(ctx, "wms.GetMap", []string{"ROLE_A"}),
		c.DeleteServiceRule(ctx, "wms.GetMap"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := c.DeleteServiceRule(ctx, "ghost.*"); !geoserver.IsConflict(err) || geoserver.IsNotFound(err) {
		t.Fatalf("expected a conflict: %v", err)
	}
	want := []string{
		`GET /geoserver/rest/security/acl/services.json `,
		`POST /geoserver/rest/security/acl/services {"wms.GetMap":"ROLE_A,ROLE_B"}`,
		`PUT /geoserver/rest/security/acl/services {"wms.GetMap":"ROLE_A"}`,
		`DELETE /geoserver/rest/security/acl/services/wms.GetMap `,
	}
	for i, w := range want {
		if got[i] != w {
			t.Errorf("call %d:\n got %s\nwant %s", i, got[i], w)
		}
	}
}

func TestCatalogMode(t *testing.T) {
	for _, body := range []string{`{"mode":"MIXED"}`, `{"catalog":{"mode":"MIXED"}}`, `{"mode":"mixed"}`} {
		var put string
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPut {
				b, _ := io.ReadAll(r.Body)
				put = r.URL.Path + " " + string(b) + " " + r.Header.Get("Content-Type")
				return
			}
			if r.URL.Path != "/geoserver/rest/security/acl/catalog.json" {
				t.Errorf("path: %s", r.URL.Path)
			}
			io.WriteString(w, body)
		})
		ctx := context.Background()
		if mode, err := c.CatalogMode(ctx); err != nil || mode != "MIXED" {
			t.Errorf("%s: mode=%q err=%v", body, mode, err)
		}
		if err := c.SetCatalogMode(ctx, geoserver.CatalogModeChallenge); err != nil {
			t.Fatal(err)
		}
		if want := `/geoserver/rest/security/acl/catalog {"mode":"CHALLENGE"} application/json`; put != want {
			t.Errorf("PUT:\n got %s\nwant %s", put, want)
		}
	}
}
