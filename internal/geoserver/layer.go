package geoserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Layer es una capa publicada junto con el recurso (feature type, coverage o
// capa en cascada) del que procede.
type Layer struct {
	Name string
	// Type es el tipo que asigna GeoServer: VECTOR, RASTER, WMS o WMTS.
	Type string
	// Store es el nombre del store de origen, sin el workspace.
	Store string
	// DefaultStyle es nil si la capa no tiene (p. ej. las capas en cascada).
	DefaultStyle *StyleRef
	Resource     LayerResource
}

// LayerResource son los campos comunes a todos los recursos publicables.
type LayerResource struct {
	NativeName string       `json:"nativeName"`
	Title      string       `json:"title"`
	Abstract   string       `json:"abstract"`
	SRS        string       `json:"srs"`
	Enabled    bool         `json:"enabled"`
	NativeBBox *BoundingBox `json:"nativeBoundingBox"`
	LatLonBBox *BoundingBox `json:"latLonBoundingBox"`
	StoreRef   struct {
		Name string `json:"name"`
	} `json:"store"`
}

// GetLayer devuelve la capa "workspace:name" sin necesidad de saber de qué
// store procede. El error satisface IsNotFound si no existe.
func (c *Client) GetLayer(ctx context.Context, workspace, name string) (*Layer, error) {
	var env struct {
		Layer struct {
			Name         string    `json:"name"`
			Type         string    `json:"type"`
			DefaultStyle *StyleRef `json:"defaultStyle"`
			Resource     struct {
				Href string `json:"href"`
			} `json:"resource"`
		} `json:"layer"`
	}
	if err := c.do(ctx, http.MethodGet, layerPath(workspace, name)+".json?quietOnNotFound=true", nil, &env, http.StatusOK); err != nil {
		return nil, err
	}
	path, err := resourcePath(env.Layer.Resource.Href)
	if err != nil {
		return nil, err
	}
	// El sobre lleva una sola clave, distinta según el tipo de recurso.
	var res map[string]LayerResource
	if err := c.do(ctx, http.MethodGet, path, nil, &res, http.StatusOK); err != nil {
		return nil, err
	}
	l := &Layer{Name: env.Layer.Name, Type: env.Layer.Type}
	// Las capas en cascada llegan con un estilo por defecto sin nombre.
	if ref := env.Layer.DefaultStyle.normalize(); ref != nil && ref.Name != "" {
		l.DefaultStyle = ref
	}
	for _, r := range res {
		l.Resource = r
	}
	l.Store = strings.TrimPrefix(l.Resource.StoreRef.Name, workspace+":")
	return l, nil
}

// resourcePath extrae del enlace a un recurso su ruta relativa a /rest. Solo se
// usa el final, .../workspaces/<ws>/<stores>/<store>/<recursos>/<nombre>.json,
// porque el principio puede ser la "proxy base URL" pública y no la que usa este
// cliente. Los segmentos se dejan escapados tal como llegan.
func resourcePath(href string) (string, error) {
	const segments = 6
	u, err := url.Parse(href)
	if err != nil {
		return "", fmt.Errorf("geoserver: enlace de recurso no válido: %w", err)
	}
	parts := strings.Split(u.EscapedPath(), "/")
	if len(parts) < segments || parts[len(parts)-segments] != "workspaces" {
		return "", fmt.Errorf("geoserver: enlace de recurso inesperado %q", href)
	}
	return "/" + strings.Join(parts[len(parts)-segments:], "/"), nil
}

// ListLayers devuelve los nombres (sin prefijo) de las capas publicadas en un
// workspace. GeoServer responde con una lista vacía si el workspace no existe,
// así que quien llama debe comprobarlo si le importa la diferencia.
func (c *Client) ListLayers(ctx context.Context, workspace string) ([]string, error) {
	var resp struct {
		Layers json.RawMessage `json:"layers"`
	}
	if err := c.do(ctx, http.MethodGet, workspacePath(workspace)+"/layers.json", nil, &resp, http.StatusOK); err != nil {
		return nil, err
	}
	return decodeNameList(resp.Layers, "layer")
}
