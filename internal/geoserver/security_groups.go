package geoserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// IsConflict reports whether err is a GeoServer 409 response. The access
// control API answers 409 (not 404) when a rule to update or delete does
// not exist.
func IsConflict(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict
}

// doAccept is like do but accepts 200 and 201: GeoServer versions differ on
// the status of some security creations.
func (c *Client) doAccept(ctx context.Context, method, path string, in, out any) error {
	err := c.do(ctx, method, path, in, out, http.StatusOK)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusCreated {
		return nil
	}
	return err
}

// nameList decodes the list shapes GeoServer uses for groups and users:
// {"groups":["a","b"]}, {"groups":[{"groupName":"a"}]}, a single string or
// object instead of an array, or an empty string when there are none.
func nameList(raw json.RawMessage, fields ...string) []string {
	var out []string
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err != nil {
		arr = []json.RawMessage{raw}
	}
	for _, item := range arr {
		var s string
		if json.Unmarshal(item, &s) == nil {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
			continue
		}
		var obj map[string]any
		if json.Unmarshal(item, &obj) == nil {
			for _, f := range fields {
				if v, ok := obj[f].(string); ok && v != "" {
					out = append(out, v)
					break
				}
			}
		}
	}
	return out
}

func (c *Client) getNames(ctx context.Context, path, key string, fields ...string) ([]string, error) {
	var resp map[string]json.RawMessage
	if err := c.do(ctx, http.MethodGet, path, nil, &resp, http.StatusOK); err != nil {
		return nil, err
	}
	raw, ok := resp[key]
	if !ok || raw == nil {
		return nil, nil
	}
	return nameList(raw, fields...), nil
}

// ListGroups devuelve los grupos del servicio de usuarios/grupos por defecto.
func (c *Client) ListGroups(ctx context.Context) ([]string, error) {
	return c.getNames(ctx, "/security/usergroup/groups.json", "groups", "groupName", "name")
}

// GroupExists indica si existe el grupo.
func (c *Client) GroupExists(ctx context.Context, group string) (bool, error) {
	groups, err := c.ListGroups(ctx)
	if err != nil {
		return false, err
	}
	for _, g := range groups {
		if g == group {
			return true, nil
		}
	}
	return false, nil
}

// CreateGroup crea un grupo.
func (c *Client) CreateGroup(ctx context.Context, group string) error {
	return c.doAccept(ctx, http.MethodPost, "/security/usergroup/group/"+segment(group), nil, nil)
}

// DeleteGroup borra un grupo.
func (c *Client) DeleteGroup(ctx context.Context, group string) error {
	return c.do(ctx, http.MethodDelete, "/security/usergroup/group/"+segment(group), nil, nil, http.StatusOK)
}

// GroupUsers devuelve los usuarios que pertenecen al grupo.
func (c *Client) GroupUsers(ctx context.Context, group string) ([]string, error) {
	return c.getNames(ctx, "/security/usergroup/group/"+segment(group)+"/users.json", "users", "userName", "name")
}

// AddUserToGroup añade un usuario a un grupo.
func (c *Client) AddUserToGroup(ctx context.Context, user, group string) error {
	return c.doAccept(ctx, http.MethodPost, "/security/usergroup/user/"+segment(user)+"/group/"+segment(group), nil, nil)
}

// RemoveUserFromGroup saca a un usuario de un grupo.
func (c *Client) RemoveUserFromGroup(ctx context.Context, user, group string) error {
	return c.do(ctx, http.MethodDelete, "/security/usergroup/user/"+segment(user)+"/group/"+segment(group), nil, nil, http.StatusOK)
}

// GroupRoles devuelve los roles asignados a un grupo (los heredan sus usuarios).
func (c *Client) GroupRoles(ctx context.Context, group string) ([]string, error) {
	return c.getNames(ctx, "/security/roles/group/"+segment(group)+".json", "roles")
}

// AssignGroupRole asigna un rol a un grupo.
func (c *Client) AssignGroupRole(ctx context.Context, group, role string) error {
	return c.doAccept(ctx, http.MethodPost, "/security/roles/role/"+segment(role)+"/group/"+segment(group), nil, nil)
}

// UnassignGroupRole retira un rol a un grupo.
func (c *Client) UnassignGroupRole(ctx context.Context, group, role string) error {
	return c.do(ctx, http.MethodDelete, "/security/roles/role/"+segment(role)+"/group/"+segment(group), nil, nil, http.StatusOK)
}

// ---------------------------------------------------------------- service rules

// ServiceRules devuelve las reglas de acceso a servicios: clave
// "servicio.operación" ("*" como comodín) y valor con los roles separados por comas.
func (c *Client) ServiceRules(ctx context.Context) (map[string]string, error) {
	rules := map[string]string{}
	if err := c.do(ctx, http.MethodGet, "/security/acl/services.json", nil, &rules, http.StatusOK); err != nil {
		return nil, err
	}
	return rules, nil
}

// CreateServiceRule crea una regla nueva; GeoServer responde 409 si ya existe.
func (c *Client) CreateServiceRule(ctx context.Context, key string, roles []string) error {
	return c.do(ctx, http.MethodPost, "/security/acl/services", map[string]string{key: strings.Join(roles, ",")}, nil, http.StatusOK)
}

// UpdateServiceRule cambia los roles de una regla existente.
func (c *Client) UpdateServiceRule(ctx context.Context, key string, roles []string) error {
	return c.do(ctx, http.MethodPut, "/security/acl/services", map[string]string{key: strings.Join(roles, ",")}, nil, http.StatusOK)
}

// DeleteServiceRule borra una regla.
func (c *Client) DeleteServiceRule(ctx context.Context, key string) error {
	return c.do(ctx, http.MethodDelete, "/security/acl/services/"+segment(key), nil, nil, http.StatusOK)
}

// ---------------------------------------------------------------- catalog mode

// Modos de catálogo de GeoServer.
const (
	CatalogModeHide      = "HIDE"
	CatalogModeMixed     = "MIXED"
	CatalogModeChallenge = "CHALLENGE"
)

type catalogModeBody struct {
	Mode string `json:"mode"`
}

// CatalogMode devuelve el modo de catálogo (HIDE, MIXED o CHALLENGE).
func (c *Client) CatalogMode(ctx context.Context) (string, error) {
	var resp struct {
		Mode    string           `json:"mode"`
		Catalog *catalogModeBody `json:"catalog"`
	}
	if err := c.do(ctx, http.MethodGet, "/security/acl/catalog.json", nil, &resp, http.StatusOK); err != nil {
		return "", err
	}
	if resp.Mode == "" && resp.Catalog != nil {
		resp.Mode = resp.Catalog.Mode
	}
	return strings.ToUpper(resp.Mode), nil
}

// SetCatalogMode cambia el modo de catálogo.
func (c *Client) SetCatalogMode(ctx context.Context, mode string) error {
	return c.do(ctx, http.MethodPut, "/security/acl/catalog", catalogModeBody{Mode: mode}, nil, http.StatusOK)
}
