resource "geoserver_wms_store" "remote" {
  workspace        = geoserver_workspace.acme.name
  name             = "remote"
  capabilities_url = "https://example.org/geoserver/wms?service=WMS&version=1.1.1&request=GetCapabilities"

  # Optional HTTP basic auth against the remote server.
  # user     = "reader"
  # password = var.remote_wms_password
}
