package geoserver

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// GeoWebCache (GWC) va integrado en GeoServer y tiene su propia API REST en
// /gwc/rest. Solo habla XML de forma fiable en todas las versiones soportadas
// (su JSON es la serialización de XStream con Jettison), así que este fichero
// trabaja con XML. PUT de capas y gridsets es un upsert desde GWC 1.12.

const gwcXML = "application/xml"

// gwcURL es la raíz de la API REST de GeoWebCache.
func (c *Client) gwcURL() string {
	return strings.TrimSuffix(c.restURL, "/rest") + "/gwc/rest"
}

// gwcNotFound convierte en 404 los "no existe" que GWC responde con un 500
// ("Unknown layer: ...", "A GridSet with name ... does not exist"), para que
// IsNotFound funcione igual que en la API de GeoServer.
func gwcNotFound(err error) error {
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusInternalServerError &&
		(strings.Contains(apiErr.Body, "Unknown layer") || strings.Contains(apiErr.Body, "does not exist")) {
		cp := *apiErr
		cp.StatusCode = http.StatusNotFound
		return &cp
	}
	return err
}

// gwcDo es doRawAt contra la API de GWC, con los 404 normalizados.
func (c *Client) gwcDo(ctx context.Context, method, path, contentType, accept string, body []byte, wantStatuses ...int) ([]byte, error) {
	out, err := c.doRawAt(ctx, c.gwcURL(), method, path, contentType, accept, body, wantStatuses...)
	return out, gwcNotFound(err)
}

// rawElement guarda un elemento XML tal cual para devolverlo sin cambios.
type rawElement struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Inner   string     `xml:",innerxml"`
}

// GWCExtent es una caja [minx, miny, maxx, maxy] en el formato de GWC.
type GWCExtent struct {
	Coords []float64 `xml:"coords>double"`
}

// GWCGridSubset limita una capa cacheada a un gridset y, opcionalmente, a una
// extensión y un rango de niveles. Los punteros nil no se envían.
type GWCGridSubset struct {
	GridSetName    string     `xml:"gridSetName"`
	Extent         *GWCExtent `xml:"extent,omitempty"`
	ZoomStart      *int       `xml:"zoomStart,omitempty"`
	ZoomStop       *int       `xml:"zoomStop,omitempty"`
	MinCachedLevel *int       `xml:"minCachedLevel,omitempty"`
	MaxCachedLevel *int       `xml:"maxCachedLevel,omitempty"`
}

// GWCLayer es la configuración de caché de teselas de una capa o grupo de
// capas de GeoServer (el documento <GeoServerLayer>).
type GWCLayer struct {
	XMLName xml.Name `xml:"GeoServerLayer"`
	// ID es el id de la capa en el catálogo; GeoServer lo rellena si falta.
	ID      string `xml:"id,omitempty"`
	Enabled bool   `xml:"enabled"`
	// InMemoryCached nil deja el valor por defecto de GeoServer.
	InMemoryCached *bool `xml:"inMemoryCached,omitempty"`
	// Name es el nombre cualificado ("workspace:capa") o el del grupo.
	Name        string          `xml:"name"`
	BlobStoreID string          `xml:"blobStoreId,omitempty"`
	MimeFormats []string        `xml:"mimeFormats>string"`
	GridSubsets []GWCGridSubset `xml:"gridSubsets>gridSubset"`
	// MetaWidthHeight es el metatiling [ancho, alto].
	MetaWidthHeight []int `xml:"metaWidthHeight>int"`
	// ExpireCache y ExpireClients están en segundos; 0 = valor por defecto.
	ExpireCache   int `xml:"expireCache"`
	ExpireClients int `xml:"expireClients"`
	Gutter        int `xml:"gutter"`
	// Other conserva los elementos que este cliente no modela (filtros de
	// parámetros, reglas de caducidad por nivel, formatModifiers...), para que
	// un GET + PUT no los borre.
	Other []rawElement `xml:",any"`
}

func gwcLayerPath(name string) string {
	// El sufijo .xml es obligatorio: sin él Spring trataría como extensión lo
	// que va tras el último punto del nombre.
	return "/layers/" + url.PathEscape(name) + ".xml"
}

// GetGWCLayer devuelve la configuración de caché de la capa name
// ("workspace:capa"). El error satisface IsNotFound si la capa no tiene caché.
func (c *Client) GetGWCLayer(ctx context.Context, name string) (*GWCLayer, error) {
	out, err := c.gwcDo(ctx, http.MethodGet, gwcLayerPath(name), "", gwcXML, nil, http.StatusOK)
	if err != nil {
		return nil, err
	}
	var l GWCLayer
	if err := xml.Unmarshal(out, &l); err != nil {
		return nil, fmt.Errorf("geoserver: decoding GWC layer %s: %w", name, err)
	}
	return &l, nil
}

// PutGWCLayer crea o sustituye la configuración de caché de l.Name.
func (c *Client) PutGWCLayer(ctx context.Context, l GWCLayer) error {
	body, err := xml.Marshal(l)
	if err != nil {
		return fmt.Errorf("geoserver: encoding GWC layer %s: %w", l.Name, err)
	}
	_, err = c.gwcDo(ctx, http.MethodPut, gwcLayerPath(l.Name), gwcXML, "", body, http.StatusOK, http.StatusCreated)
	return err
}

// DeleteGWCLayer quita la caché de la capa name y borra sus teselas. La capa
// de GeoServer no se toca.
func (c *Client) DeleteGWCLayer(ctx context.Context, name string) error {
	_, err := c.gwcDo(ctx, http.MethodDelete, gwcLayerPath(name), "", "", nil, http.StatusOK)
	return err
}

// GridSetSRS es el SRS de un gridset (solo el código EPSG).
type GridSetSRS struct {
	Number int `xml:"number"`
}

// GridSet es una rejilla de teselas de GWC. Se define con Resolutions o con
// ScaleDenominators (uno de los dos); GWC devuelve el mismo que se le envió.
type GridSet struct {
	XMLName           xml.Name   `xml:"gridSet"`
	Name              string     `xml:"name"`
	Description       string     `xml:"description,omitempty"`
	SRS               GridSetSRS `xml:"srs"`
	Extent            GWCExtent  `xml:"extent"`
	AlignTopLeft      bool       `xml:"alignTopLeft"`
	Resolutions       []float64  `xml:"resolutions>double"`
	ScaleDenominators []float64  `xml:"scaleDenominators>double"`
	// MetersPerUnit nil deja que GWC lo calcule a partir del SRS.
	MetersPerUnit *float64 `xml:"metersPerUnit,omitempty"`
	PixelSize     float64  `xml:"pixelSize"`
	// ScaleNames vacío deja que GWC los genere ("<nombre>:<nivel>").
	ScaleNames       []string `xml:"scaleNames>string"`
	TileHeight       int      `xml:"tileHeight"`
	TileWidth        int      `xml:"tileWidth"`
	YCoordinateFirst bool     `xml:"yCoordinateFirst"`
}

// xmlDoubles y xmlStrings son listas cuyo elemento contenedor se omite si
// están vacías (encoding/xml no omite el contenedor de un camino "a>b").
type xmlDoubles struct {
	V []float64 `xml:"double"`
}

type xmlStrings struct {
	V []string `xml:"string"`
}

// MarshalXML omite resolutions, scaleDenominators y scaleNames vacíos: GWC
// interpreta una lista vacía como "cero niveles", no como "sin definir".
func (g GridSet) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	type plain GridSet
	wire := struct {
		plain
		Resolutions       *xmlDoubles `xml:"resolutions,omitempty"`
		ScaleDenominators *xmlDoubles `xml:"scaleDenominators,omitempty"`
		ScaleNames        *xmlStrings `xml:"scaleNames,omitempty"`
	}{plain: plain(g)}
	wire.plain.Resolutions, wire.plain.ScaleDenominators, wire.plain.ScaleNames = nil, nil, nil
	if len(g.Resolutions) > 0 {
		wire.Resolutions = &xmlDoubles{g.Resolutions}
	}
	if len(g.ScaleDenominators) > 0 {
		wire.ScaleDenominators = &xmlDoubles{g.ScaleDenominators}
	}
	if len(g.ScaleNames) > 0 {
		wire.ScaleNames = &xmlStrings{g.ScaleNames}
	}
	start.Name = xml.Name{Local: "gridSet"}
	return e.EncodeElement(wire, start)
}

func gridSetPath(name string) string {
	return "/gridsets/" + url.PathEscape(name) + ".xml"
}

// GetGridSet devuelve el gridset name; el error satisface IsNotFound si no existe.
func (c *Client) GetGridSet(ctx context.Context, name string) (*GridSet, error) {
	out, err := c.gwcDo(ctx, http.MethodGet, gridSetPath(name), "", gwcXML, nil, http.StatusOK)
	if err != nil {
		return nil, err
	}
	var g GridSet
	if err := xml.Unmarshal(out, &g); err != nil {
		return nil, fmt.Errorf("geoserver: decoding gridset %s: %w", name, err)
	}
	return &g, nil
}

// PutGridSet crea o sustituye el gridset g.Name.
func (c *Client) PutGridSet(ctx context.Context, g GridSet) error {
	body, err := xml.Marshal(g)
	if err != nil {
		return fmt.Errorf("geoserver: encoding gridset %s: %w", g.Name, err)
	}
	_, err = c.gwcDo(ctx, http.MethodPut, gridSetPath(g.Name), gwcXML, "", body, http.StatusOK, http.StatusCreated)
	return err
}

// DeleteGridSet borra el gridset name.
func (c *Client) DeleteGridSet(ctx context.Context, name string) error {
	_, err := c.gwcDo(ctx, http.MethodDelete, gridSetPath(name), "", "", nil, http.StatusOK)
	return err
}
