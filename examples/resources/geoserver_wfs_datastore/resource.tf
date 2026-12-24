resource "geoserver_wfs_datastore" "remote" {
  workspace        = geoserver_workspace.acme.name
  name             = "remote"
  capabilities_url = "https://example.org/geoserver/wfs?service=WFS&version=1.1.0&request=GetCapabilities"
  timeout_ms       = 20000

  # Optional HTTP basic auth against the remote server.
  # user     = "reader"
  # password = var.remote_wfs_password
}

# GeoServer names remote feature types <prefix>_<name>: topp:roads becomes topp_roads.
resource "geoserver_featuretype" "remote_roads" {
  workspace   = geoserver_workspace.acme.name
  datastore   = geoserver_wfs_datastore.remote.name
  name        = "roads"
  native_name = "topp_roads"
  srs         = "EPSG:4326"
}
