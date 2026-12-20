resource "geoserver_wms_layer" "roads" {
  workspace   = geoserver_workspace.acme.name
  wmsstore    = geoserver_wms_store.remote.name
  name        = "roads"
  native_name = "topp:roads" # layer name on the remote server
  title       = "Roads (remote)"
}
