resource "geoserver_wfs_settings" "global" {
  title         = "Descargas de Acme"
  service_level = "BASIC" # read only
  max_features  = 10000
  srs           = ["EPSG:4326", "EPSG:3857"]
}

# Turn WFS off for one workspace.
resource "geoserver_wfs_settings" "acme" {
  workspace = geoserver_workspace.acme.name
  enabled   = false
}
