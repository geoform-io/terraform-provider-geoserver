package geoserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Los ajustes de los servicios OWS (WMS, WFS, WCS) se gestionan en
// /rest/services/{servicio}/settings (globales) y en
// /rest/services/{servicio}/workspaces/{ws}/settings (por workspace).
//
// El documento de cada servicio tiene decenas de propiedades que cambian entre
// versiones de GeoServer, así que el cliente lo trata como un mapa genérico:
// quien lo usa lee el documento completo, cambia solo las claves que gestiona
// y lo devuelve entero. Así una actualización nunca pone a cero (o a false)
// una propiedad que el provider no conoce.

// Service identifica un servicio OWS con ajustes configurables por REST.
type Service string

// Servicios soportados.
const (
	ServiceWMS Service = "wms"
	ServiceWFS Service = "wfs"
	ServiceWCS Service = "wcs"
)

// Valid indica si s es un servicio soportado.
func (s Service) Valid() bool {
	switch s {
	case ServiceWMS, ServiceWFS, ServiceWCS:
		return true
	}
	return false
}

// ServiceSettings es el documento JSON de ajustes de un servicio, sin el
// envoltorio raíz ({"wms": {...}}).
type ServiceSettings map[string]any

func serviceSettingsPath(svc Service, workspace string) string {
	if workspace == "" {
		return "/services/" + string(svc) + "/settings"
	}
	return "/services/" + string(svc) + "/workspaces/" + url.PathEscape(workspace) + "/settings"
}

// GetServiceSettings lee los ajustes de svc. Con workspace vacío lee los
// globales; si no, los propios del workspace, y el error satisface IsNotFound
// cuando el workspace no tiene ajustes propios (o no existe).
func (c *Client) GetServiceSettings(ctx context.Context, svc Service, workspace string) (ServiceSettings, error) {
	if !svc.Valid() {
		return nil, fmt.Errorf("geoserver: servicio %q no soportado", svc)
	}
	var env map[string]ServiceSettings
	p := serviceSettingsPath(svc, workspace) + ".json"
	if err := c.do(ctx, http.MethodGet, p, nil, &env, http.StatusOK); err != nil {
		// Según la versión, GeoServer responde a unos ajustes de workspace
		// inexistentes con 404 o con un 500 "No settings for workspace".
		if workspace != "" && isMissingServiceSettings(err) {
			return nil, &APIError{Method: http.MethodGet, Path: p, StatusCode: http.StatusNotFound, Body: err.Error()}
		}
		return nil, err
	}
	s, ok := env[string(svc)]
	if !ok || s == nil {
		if workspace != "" {
			return nil, &APIError{Method: http.MethodGet, Path: p, StatusCode: http.StatusNotFound, Body: "respuesta sin ajustes"}
		}
		return nil, fmt.Errorf("geoserver: GET %s: respuesta sin la clave %q", p, svc)
	}
	return s, nil
}

// PutServiceSettings guarda s como ajustes de svc. Con workspace vacío
// actualiza los globales; si no, crea o actualiza los del workspace. s debe
// ser el documento completo (ver el comentario del paquete sobre el mapa).
func (c *Client) PutServiceSettings(ctx context.Context, svc Service, workspace string, s ServiceSettings) error {
	if !svc.Valid() {
		return fmt.Errorf("geoserver: servicio %q no soportado", svc)
	}
	body := map[string]ServiceSettings{string(svc): s}
	return c.do(ctx, http.MethodPut, serviceSettingsPath(svc, workspace), body, nil, http.StatusOK)
}

// DeleteServiceSettings elimina los ajustes propios de un workspace, que
// vuelve a usar los globales. Los globales no se pueden borrar.
func (c *Client) DeleteServiceSettings(ctx context.Context, svc Service, workspace string) error {
	if !svc.Valid() {
		return fmt.Errorf("geoserver: servicio %q no soportado", svc)
	}
	if workspace == "" {
		return fmt.Errorf("geoserver: los ajustes globales de %s no se pueden borrar", svc)
	}
	err := c.do(ctx, http.MethodDelete, serviceSettingsPath(svc, workspace), nil, nil, http.StatusOK)
	if err != nil && isMissingServiceSettings(err) {
		return &APIError{Method: http.MethodDelete, Path: serviceSettingsPath(svc, workspace), StatusCode: http.StatusNotFound, Body: err.Error()}
	}
	return err
}

// isMissingServiceSettings reconoce la respuesta de GeoServer a unos ajustes
// de workspace que no existen.
func isMissingServiceSettings(err error) bool {
	if IsNotFound(err) {
		return true
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusInternalServerError {
		return false
	}
	for _, msg := range []string{"No settings", "No such", "does not exist", "not found"} {
		if strings.Contains(apiErr.Body, msg) {
			return true
		}
	}
	return false
}
