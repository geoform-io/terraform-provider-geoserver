package geoserver

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// Los recursos de un estilo (iconos, SVG, fuentes...) viven en el directorio
// "styles" de su workspace en el data directory; un SLD los referencia con una
// ruta relativa (<OnlineResource xlink:href="marker.png"/>). Se gestionan con
// la API /rest/resource, disponible desde GeoServer 2.15.

func styleAssetPath(workspace, name string) string {
	segs := strings.Split(name, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return "/resource/workspaces/" + url.PathEscape(workspace) + "/styles/" + strings.Join(segs, "/")
}

// ValidStyleAssetName indica si name es una ruta relativa segura dentro del
// directorio de estilos: sin segmentos vacíos, "." ni "..", ni barras
// invertidas, y no es un fichero de definición de estilo.
func ValidStyleAssetName(name string) error {
	if name == "" || strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") || strings.Contains(name, `\`) {
		return fmt.Errorf("nombre de recurso %q no válido: debe ser una ruta relativa como \"icons/marker.png\"", name)
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("nombre de recurso %q no válido: segmento %q no permitido", name, seg)
		}
	}
	if IsStyleDefinitionFile(name) {
		return fmt.Errorf("nombre de recurso %q no válido: los ficheros de estilo (.sld, .xml, .css...) se gestionan con geoserver_style", name)
	}
	return nil
}

// IsStyleDefinitionFile indica si name es un fichero de definición de estilo
// (o su descriptor), no un recurso de apoyo.
func IsStyleDefinitionFile(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".sld", ".xml", ".css", ".ysld", ".yml", ".yaml":
		return true
	}
	return false
}

func assetContentType(name string) string {
	if t := mime.TypeByExtension(strings.ToLower(path.Ext(name))); t != "" {
		return t
	}
	return "application/octet-stream"
}

// PutStyleAsset crea o reemplaza el recurso name (p. ej. "icons/marker.png")
// del directorio de estilos de workspace.
func (c *Client) PutStyleAsset(ctx context.Context, workspace, name string, content []byte) error {
	if err := ValidStyleAssetName(name); err != nil {
		return err
	}
	if content == nil {
		content = []byte{}
	}
	_, err := c.doRawAny(ctx, http.MethodPut, styleAssetPath(workspace, name), assetContentType(name), "*/*",
		content, http.StatusOK, http.StatusCreated)
	return err
}

// GetStyleAsset descarga un recurso; el error satisface IsNotFound si no existe.
func (c *Client) GetStyleAsset(ctx context.Context, workspace, name string) ([]byte, error) {
	if err := ValidStyleAssetName(name); err != nil {
		return nil, err
	}
	return c.doRawAny(ctx, http.MethodGet, styleAssetPath(workspace, name), "", "*/*", nil, http.StatusOK)
}

// DeleteStyleAsset borra un recurso; el error satisface IsNotFound si no existe.
func (c *Client) DeleteStyleAsset(ctx context.Context, workspace, name string) error {
	if err := ValidStyleAssetName(name); err != nil {
		return err
	}
	_, err := c.doRawAny(ctx, http.MethodDelete, styleAssetPath(workspace, name), "", "*/*", nil, http.StatusOK)
	return err
}

// ListStyleAssets devuelve los nombres de los recursos del primer nivel del
// directorio de estilos de workspace, sin los ficheros de definición de estilo
// ni los subdirectorios (entradas sin extensión). Un workspace sin directorio de estilos devuelve una
// lista vacía.
func (c *Client) ListStyleAssets(ctx context.Context, workspace string) ([]string, error) {
	body, err := c.doRawAny(ctx, http.MethodGet, strings.TrimSuffix(styleAssetPath(workspace, "x"), "/x")+"?operation=default",
		"", "application/json", nil, http.StatusOK)
	if IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names, err := parseResourceListing(body)
	if err != nil {
		return nil, err
	}
	out := names[:0]
	for _, n := range names {
		if !IsStyleDefinitionFile(n) && path.Ext(n) != "" {
			out = append(out, n)
		}
	}
	return out, nil
}

var htmlChildRe = regexp.MustCompile(`<li>\s*<a href="[^"]*">([^<]+)</a>\s*</li>`)

// parseResourceListing extrae los nombres de un listado de directorio de la API
// de recursos. Según la versión de GeoServer la respuesta es JSON, XML o HTML
// aunque se pida JSON, así que se aceptan los tres.
func parseResourceListing(body []byte) ([]string, error) {
	trimmed := bytes.TrimSpace(body)
	if bytes.Contains(trimmed, []byte("<html")) {
		// GeoServer 2.28 responde con HTML: los hijos son los <li><a>nombre</a></li>.
		var names []string
		for _, m := range htmlChildRe.FindAllSubmatch(trimmed, -1) {
			names = append(names, html.UnescapeString(string(m[1])))
		}
		return names, nil
	}
	if bytes.HasPrefix(trimmed, []byte("<")) {
		var dir struct {
			Children []struct {
				Name string `xml:"name"`
			} `xml:"children>child"`
		}
		if err := xml.Unmarshal(trimmed, &dir); err != nil {
			return nil, fmt.Errorf("geoserver: decoding style resource listing: %w", err)
		}
		names := make([]string, 0, len(dir.Children))
		for _, c := range dir.Children {
			names = append(names, c.Name)
		}
		return names, nil
	}
	var resp struct {
		Dir struct {
			Children json.RawMessage `json:"children"`
		} `json:"ResourceDirectory"`
	}
	if err := json.Unmarshal(trimmed, &resp); err != nil {
		return nil, fmt.Errorf("geoserver: decoding style resource listing: %w", err)
	}
	return decodeNameList(resp.Dir.Children, "child")
}
