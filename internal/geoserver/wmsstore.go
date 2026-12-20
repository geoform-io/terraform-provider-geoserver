package geoserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// WMSStoreType es el tipo que GeoServer asigna a un store WMS en cascada.
const WMSStoreType = "WMS"

// WMSStore es un origen WMS remoto cuyas capas GeoServer publica en cascada.
type WMSStore struct {
	Name string `json:"name"`
	// Description se envía siempre para poder vaciarla.
	Description string `json:"description"`
	Type        string `json:"type,omitempty"`
	Enabled     bool   `json:"enabled"`
	// CapabilitiesURL es la URL del GetCapabilities del servidor remoto.
	CapabilitiesURL string `json:"capabilitiesURL,omitempty"`
	// User y Password son las credenciales HTTP básicas del servidor remoto.
	// GeoServer nunca devuelve la contraseña.
	User     string `json:"user,omitempty"`
	Password string `json:"password,omitempty"`
	// MaxConnections, ReadTimeout y ConnectTimeout (segundos) son opcionales;
	// 0 deja el valor por defecto de GeoServer.
	MaxConnections int `json:"maxConnections,omitempty"`
	ReadTimeout    int `json:"readTimeout,omitempty"`
	ConnectTimeout int `json:"connectTimeout,omitempty"`
	// Workspace es obligatorio al crear; en lecturas llega como objeto.
	Workspace *WorkspaceRef `json:"workspace,omitempty"`
}

type wmsStoreEnvelope struct {
	WMSStore WMSStore `json:"wmsStore"`
}

func wmsStoresPath(workspace string) string {
	return workspacePath(workspace) + "/wmsstores"
}

func wmsStorePath(workspace, name string) string {
	return wmsStoresPath(workspace) + "/" + url.PathEscape(name)
}

// GetWMSStore devuelve un store WMS; el error satisface IsNotFound si no existe.
func (c *Client) GetWMSStore(ctx context.Context, workspace, name string) (*WMSStore, error) {
	var env wmsStoreEnvelope
	if err := c.do(ctx, http.MethodGet, wmsStorePath(workspace, name)+".json?quietOnNotFound=true", nil, &env, http.StatusOK); err != nil {
		return nil, err
	}
	return &env.WMSStore, nil
}

// CreateWMSStore crea un store WMS en workspace.
func (c *Client) CreateWMSStore(ctx context.Context, workspace string, s WMSStore) error {
	s.Workspace = &WorkspaceRef{Name: workspace}
	return c.do(ctx, http.MethodPost, wmsStoresPath(workspace), wmsStoreEnvelope{WMSStore: s}, nil, http.StatusCreated)
}

// UpdateWMSStore modifica el store WMS name.
func (c *Client) UpdateWMSStore(ctx context.Context, workspace, name string, s WMSStore) error {
	return c.do(ctx, http.MethodPut, wmsStorePath(workspace, name), wmsStoreEnvelope{WMSStore: s}, nil, http.StatusOK)
}

// DeleteWMSStore borra un store WMS. Con recurse borra también sus capas; sin
// él GeoServer se niega si tiene alguna.
func (c *Client) DeleteWMSStore(ctx context.Context, workspace, name string, recurse bool) error {
	path := wmsStorePath(workspace, name) + "?recurse=false"
	if recurse {
		path = wmsStorePath(workspace, name) + "?recurse=true"
	}
	return c.do(ctx, http.MethodDelete, path, nil, nil, http.StatusOK)
}

// ListWMSStores devuelve los nombres de los stores WMS de workspace.
func (c *Client) ListWMSStores(ctx context.Context, workspace string) ([]string, error) {
	var resp struct {
		WMSStores json.RawMessage `json:"wmsStores"`
	}
	if err := c.do(ctx, http.MethodGet, wmsStoresPath(workspace)+".json", nil, &resp, http.StatusOK); err != nil {
		return nil, err
	}
	return decodeNameList(resp.WMSStores, "wmsStore")
}
