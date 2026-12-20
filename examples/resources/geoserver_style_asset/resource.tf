# Icon used by an SLD through <OnlineResource xlink:href="icons/marker.png"/>.
resource "geoserver_style_asset" "marker" {
  workspace      = geoserver_workspace.acme.name
  name           = "icons/marker.png"
  content_base64 = filebase64("${path.module}/icons/marker.png")
}

resource "geoserver_style" "poi" {
  workspace  = geoserver_workspace.acme.name
  name       = "poi"
  sld        = file("${path.module}/poi.sld")
  depends_on = [geoserver_style_asset.marker]
}
