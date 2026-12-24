package geoserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Content types accepted by GeoServer for SLD uploads.
const (
	sldContentType = "application/vnd.ogc.sld+xml" // SLD 1.0.0
	seContentType  = "application/vnd.ogc.se+xml"  // SLD 1.1.0 / Symbology Encoding
)

func stylesPath(workspace string) string { return workspacePath(workspace) + "/styles" }

func stylePath(workspace, name string) string {
	return stylesPath(workspace) + "/" + url.PathEscape(name)
}

// sldMediaType elige el content type según la versión declarada en el SLD.
func sldMediaType(sld string) string {
	if strings.Contains(sld, `version="1.1.0"`) || strings.Contains(sld, `version='1.1.0'`) {
		return seContentType
	}
	return sldContentType
}

// doRaw envía body tal cual (no JSON) y devuelve el cuerpo de la respuesta.
func (c *Client) doRaw(ctx context.Context, method, path, contentType, accept string, body []byte, wantStatus int) ([]byte, error) {
	return c.doRawAny(ctx, method, path, contentType, accept, body, wantStatus)
}

// doRawAny es doRaw aceptando varios códigos de estado como éxito.
func (c *Client) doRawAny(ctx context.Context, method, path, contentType, accept string, body []byte, wantStatuses ...int) ([]byte, error) {
	return c.doRawAt(ctx, c.restURL, method, path, contentType, accept, body, wantStatuses...)
}

// doRawAt es doRawAny contra otra raíz REST (p. ej. la de GeoWebCache).
func (c *Client) doRawAt(ctx context.Context, base, method, path, contentType, accept string, body []byte, wantStatuses ...int) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		return nil, fmt.Errorf("geoserver: building %s %s request: %w", method, path, err)
	}
	req.SetBasicAuth(c.username, c.password)
	req.Header.Set("User-Agent", c.userAgent)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("geoserver: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	ok := false
	for _, w := range wantStatuses {
		ok = ok || resp.StatusCode == w
	}
	if !ok {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return nil, &APIError{Method: method, Path: path, StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(msg))}
	}
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("geoserver: reading %s %s response: %w", method, path, err)
	}
	return out, nil
}

// anyStylePath es stylePath aceptando un workspace vacío para estilos globales.
func anyStylePath(workspace, name string) string {
	if workspace == "" {
		return "/styles/" + url.PathEscape(name)
	}
	return stylePath(workspace, name)
}

// StyleFormatSLD es el formato de los estilos SLD; con extensiones hay otros
// (css, ysld, mbstyle...).
const StyleFormatSLD = "sld"

// StyleInfo son los datos de catálogo de un estilo, sin su contenido.
type StyleInfo struct {
	Name     string `json:"name"`
	Format   string `json:"format"`
	Filename string `json:"filename"`
	// Workspace es nil en los estilos globales.
	Workspace *WorkspaceRef `json:"workspace,omitempty"`
}

// GetStyle fetches a style's catalog entry. An empty workspace means a global
// style. It returns an error satisfying IsNotFound if it does not exist.
func (c *Client) GetStyle(ctx context.Context, workspace, name string) (*StyleInfo, error) {
	path := anyStylePath(workspace, name)
	var env struct {
		Style StyleInfo `json:"style"`
	}
	if err := c.do(ctx, http.MethodGet, path+".json?quietOnNotFound=true", nil, &env, http.StatusOK); err != nil {
		return nil, err
	}
	if ws := env.Style.Workspace; workspace == "" && ws != nil {
		return nil, notFound(path, fmt.Sprintf("%q belongs to workspace %q, it is not a global style", name, ws.Name))
	}
	return &env.Style, nil
}

// GetStyleSLD downloads the SLD of a style. An empty workspace means a global
// style. It returns an error satisfying IsNotFound if the style or its
// workspace does not exist.
func (c *Client) GetStyleSLD(ctx context.Context, workspace, name string) (string, error) {
	out, err := c.doRaw(ctx, http.MethodGet, anyStylePath(workspace, name)+".sld?quietOnNotFound=true", "", "application/vnd.ogc.sld+xml, application/xml", nil, http.StatusOK)
	return string(out), err
}

// CreateStyle uploads sld as a new style called name in workspace.
func (c *Client) CreateStyle(ctx context.Context, workspace, name, sld string) error {
	_, err := c.doRaw(ctx, http.MethodPost, stylesPath(workspace)+"?name="+url.QueryEscape(name),
		sldMediaType(sld), "application/json", []byte(sld), http.StatusCreated)
	return err
}

// UpdateStyle replaces the SLD of an existing workspace style.
func (c *Client) UpdateStyle(ctx context.Context, workspace, name, sld string) error {
	_, err := c.doRaw(ctx, http.MethodPut, stylePath(workspace, name),
		sldMediaType(sld), "application/json", []byte(sld), http.StatusOK)
	return err
}

// DeleteStyle deletes a workspace style and its SLD file. GeoServer refuses to
// delete a style still used by a layer unless recurse is set, in which case the
// references are removed.
func (c *Client) DeleteStyle(ctx context.Context, workspace, name string, recurse bool) error {
	path := stylePath(workspace, name) + "?purge=true&recurse=false"
	if recurse {
		path = stylePath(workspace, name) + "?purge=true&recurse=true"
	}
	_, err := c.doRaw(ctx, http.MethodDelete, path, "", "application/json", nil, http.StatusOK)
	return err
}

// ListStyles returns the names of the styles of a workspace, or of the global
// styles if workspace is empty. It returns an error satisfying IsNotFound if
// the workspace does not exist.
func (c *Client) ListStyles(ctx context.Context, workspace string) ([]string, error) {
	path := "/styles"
	if workspace != "" {
		path = stylesPath(workspace)
	}
	var resp struct {
		Styles json.RawMessage `json:"styles"`
	}
	if err := c.do(ctx, http.MethodGet, path+".json", nil, &resp, http.StatusOK); err != nil {
		return nil, err
	}
	return decodeNameList(resp.Styles, "style")
}

// StyleExists reports whether the style exists. An empty workspace means a
// global style.
func (c *Client) StyleExists(ctx context.Context, workspace, name string) (bool, error) {
	_, err := c.doRaw(ctx, http.MethodGet, anyStylePath(workspace, name)+".json?quietOnNotFound=true", "", "application/json", nil, http.StatusOK)
	if IsNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

// StyleRef references a style; Workspace is empty for global styles.
type StyleRef struct {
	Name      string `json:"name"`
	Workspace string `json:"workspace,omitempty"`
}

type layerEnvelope struct {
	Layer struct {
		DefaultStyle *StyleRef `json:"defaultStyle,omitempty"`
	} `json:"layer"`
}

func layerPath(workspace, name string) string {
	return "/layers/" + url.PathEscape(workspace) + ":" + url.PathEscape(name)
}

// GetLayerDefaultStyle returns the default style of layer "workspace:name", or
// nil if it has none. It returns an error satisfying IsNotFound if the layer
// does not exist.
func (c *Client) GetLayerDefaultStyle(ctx context.Context, workspace, name string) (*StyleRef, error) {
	var env layerEnvelope
	if err := c.do(ctx, http.MethodGet, layerPath(workspace, name)+".json?quietOnNotFound=true", nil, &env, http.StatusOK); err != nil {
		return nil, err
	}
	return env.Layer.DefaultStyle.normalize(), nil
}

// normalize separa el "ws:estilo" que algunas versiones devuelven en Name.
func (ref *StyleRef) normalize() *StyleRef {
	if ref == nil {
		return nil
	}
	if ws, n, ok := strings.Cut(ref.Name, ":"); ok {
		return &StyleRef{Name: n, Workspace: ws}
	}
	return ref
}

// SetLayerDefaultStyle assigns the default style of layer "workspace:name".
func (c *Client) SetLayerDefaultStyle(ctx context.Context, workspace, name string, ref StyleRef) error {
	var env layerEnvelope
	env.Layer.DefaultStyle = &ref
	return c.do(ctx, http.MethodPut, layerPath(workspace, name), env, nil, http.StatusOK)
}
