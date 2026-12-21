//go:build integration

package geoserver_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
	"github.com/geoform-io/terraform-provider-geoserver/internal/sld"
	"github.com/geoform-io/terraform-provider-geoserver/internal/testenv"
)

func redSquarePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for x := 0; x < 16; x++ {
		for y := 0; y < 16; y++ {
			img.Set(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const iconSLD = `<?xml version="1.0" encoding="UTF-8"?>
<StyledLayerDescriptor version="1.0.0" xmlns="http://www.opengis.net/sld" xmlns:xlink="http://www.w3.org/1999/xlink">
  <NamedLayer><Name>marker</Name><UserStyle><FeatureTypeStyle><Rule>
    <PointSymbolizer><Graphic>
      <ExternalGraphic><OnlineResource xlink:type="simple" xlink:href="icons/marker.png"/><Format>image/png</Format></ExternalGraphic>
      <Size>16</Size>
    </Graphic></PointSymbolizer>
  </Rule></FeatureTypeStyle></UserStyle></NamedLayer>
</StyledLayerDescriptor>`

func TestIntegration_StyleAssets(t *testing.T) {
	ctx := context.Background()
	client := geoserver.NewClient(testenv.URL(), testenv.User(), testenv.Pass())
	const ws = "geoform_it_assets"
	cleanup := func() { _ = client.DeleteWorkspace(ctx, ws, true) }
	cleanup()
	t.Cleanup(cleanup)
	if err := client.CreateWorkspace(ctx, geoserver.Workspace{Name: ws}); err != nil {
		t.Fatal(err)
	}

	// Ciclo de vida: crear, leer, reemplazar, listar, borrar.
	icon := redSquarePNG(t)
	if names, err := client.ListStyleAssets(ctx, ws); err != nil || len(names) != 0 {
		t.Fatalf("list inicial = %v %v", names, err)
	}
	if err := client.PutStyleAsset(ctx, ws, "icons/marker.png", icon); err != nil {
		t.Fatal(err)
	}
	if err := client.PutStyleAsset(ctx, ws, "flat.png", icon); err != nil {
		t.Fatal(err)
	}
	got, err := client.GetStyleAsset(ctx, ws, "icons/marker.png")
	if err != nil || !bytes.Equal(got, icon) {
		t.Fatalf("contenido distinto: len=%d err=%v", len(got), err)
	}
	if err := client.PutStyleAsset(ctx, ws, "flat.png", []byte("v2")); err != nil { // reemplazo
		t.Fatal(err)
	}
	if got, _ := client.GetStyleAsset(ctx, ws, "flat.png"); string(got) != "v2" {
		t.Fatalf("reemplazo no aplicado: %q", got)
	}
	if err := client.CreateStyle(ctx, ws, "marker", iconSLD); err != nil {
		t.Fatal(err)
	}
	// Los ficheros del propio estilo (marker.sld/.xml) no cuentan como recursos.
	if names, err := client.ListStyleAssets(ctx, ws); err != nil || !reflect.DeepEqual(names, []string{"flat.png"}) {
		t.Fatalf("list = %v %v\nrespuesta cruda: %s", names, err, rawListing(t, ws))
	}
	if err := client.DeleteStyleAsset(ctx, ws, "flat.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.GetStyleAsset(ctx, ws, "flat.png"); !geoserver.IsNotFound(err) {
		t.Fatalf("tras borrar se esperaba 404, got %v", err)
	}
	if err := client.DeleteStyleAsset(ctx, ws, "flat.png"); !geoserver.IsNotFound(err) {
		t.Fatalf("borrar de nuevo debía dar 404, got %v", err)
	}

	// Extremo a extremo: el SLD pasa el linter y GeoServer dibuja el icono subido.
	if errs := sld.Errors(sld.Lint([]byte(iconSLD))); len(errs) != 0 {
		t.Fatalf("el SLD de prueba no pasa el linter: %v", errs)
	}
	if err := client.CreateDataStore(ctx, ws, geoserver.GeoPackageDataStore("gpkg", "file:/data/stores/places.gpkg")); err != nil {
		t.Fatal(err)
	}
	if err := client.CreateFeatureType(ctx, ws, "gpkg", geoserver.FeatureType{Name: "places", NativeName: "places", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	q := url.Values{"service": {"WMS"}, "version": {"1.1.1"}, "request": {"GetMap"}, "layers": {"places"}, "styles": {"marker"},
		"bbox": {"-180,-90,180,90"}, "width": {"512"}, "height": {"256"}, "srs": {"EPSG:4326"}, "format": {"image/png"},
		"transparent": {"true"}}
	var red int
	deadline := time.Now().Add(20 * time.Second)
	for {
		red = redPixels(t, testenv.URL()+"/"+ws+"/wms?"+q.Encode())
		if red > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Second)
	}
	if red == 0 {
		t.Fatal("el GetMap no contiene píxeles rojos: GeoServer no usó el icono del recurso")
	}
}

// redPixels devuelve cuántos píxeles predominantemente rojos tiene el PNG de url.
func redPixels(t *testing.T, u string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(testenv.User(), testenv.Pass())
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	img, err := png.Decode(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("la respuesta no es un PNG (status %d): %.300s", resp.StatusCode, body)
	}
	n := 0
	b := img.Bounds()
	for x := b.Min.X; x < b.Max.X; x++ {
		for y := b.Min.Y; y < b.Max.Y; y++ {
			r, g, bl, a := img.At(x, y).RGBA()
			if a > 0 && r>>8 > 200 && g>>8 < 60 && bl>>8 < 60 {
				n++
			}
		}
	}
	return n
}

// rawListing devuelve la respuesta sin interpretar del listado del directorio de estilos.
func rawListing(t *testing.T, ws string) string {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, testenv.URL()+"/rest/resource/workspaces/"+ws+"/styles?operation=default", nil)
	req.SetBasicAuth(testenv.User(), testenv.Pass())
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.Status + " " + resp.Header.Get("Content-Type") + "\n" + string(b)
}
