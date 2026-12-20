package geoserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// WMSLayer es una capa de un servidor WMS remoto publicada en cascada.
type WMSLayer struct {
	Name string `json:"name"`
	// NativeName es el nombre de la capa en el servidor remoto.
	NativeName string `json:"nativeName,omitempty"`
	Title      string `json:"title,omitempty"`
	// Abstract se envía siempre para poder vaciarlo.
	Abstract   string       `json:"abstract"`
	SRS        string       `json:"srs,omitempty"`
	Enabled    bool         `json:"enabled"`
	NativeBBox *BoundingBox `json:"nativeBoundingBox,omitempty"`
	LatLonBBox *BoundingBox `json:"latLonBoundingBox,omitempty"`
}

type wmsLayerEnvelope struct {
	WMSLayer WMSLayer `json:"wmsLayer"`
}

func wmsLayersPath(workspace, store string) string {
	return wmsStorePath(workspace, store) + "/wmslayers"
}

func wmsLayerPath(workspace, store, name string) string {
	return wmsLayersPath(workspace, store) + "/" + url.PathEscape(name)
}

// GetWMSLayer devuelve una capa en cascada; el error satisface IsNotFound si
// ella, su store o su workspace no existen.
func (c *Client) GetWMSLayer(ctx context.Context, workspace, store, name string) (*WMSLayer, error) {
	var env wmsLayerEnvelope
	if err := c.do(ctx, http.MethodGet, wmsLayerPath(workspace, store, name)+".json?quietOnNotFound=true", nil, &env, http.StatusOK); err != nil {
		return nil, err
	}
	return &env.WMSLayer, nil
}

// CreateWMSLayer publica una capa remota de store, lo que crea también su capa.
func (c *Client) CreateWMSLayer(ctx context.Context, workspace, store string, l WMSLayer) error {
	return c.do(ctx, http.MethodPost, wmsLayersPath(workspace, store), wmsLayerEnvelope{WMSLayer: l}, nil, http.StatusCreated)
}

// UpdateWMSLayer modifica la capa name; solo cambian los campos presentes.
func (c *Client) UpdateWMSLayer(ctx context.Context, workspace, store, name string, l WMSLayer) error {
	return c.do(ctx, http.MethodPut, wmsLayerPath(workspace, store, name), wmsLayerEnvelope{WMSLayer: l}, nil, http.StatusOK)
}

// DeleteWMSLayer despublica una capa en cascada. Con recurse borra también su capa.
func (c *Client) DeleteWMSLayer(ctx context.Context, workspace, store, name string, recurse bool) error {
	path := wmsLayerPath(workspace, store, name) + "?recurse=false"
	if recurse {
		path = wmsLayerPath(workspace, store, name) + "?recurse=true"
	}
	return c.do(ctx, http.MethodDelete, path, nil, nil, http.StatusOK)
}

// ListWMSLayers devuelve los nombres de las capas publicadas desde store.
func (c *Client) ListWMSLayers(ctx context.Context, workspace, store string) ([]string, error) {
	var resp struct {
		WMSLayers json.RawMessage `json:"wmsLayers"`
	}
	if err := c.do(ctx, http.MethodGet, wmsLayersPath(workspace, store)+".json", nil, &resp, http.StatusOK); err != nil {
		return nil, err
	}
	return decodeNameList(resp.WMSLayers, "wmsLayer")
}
