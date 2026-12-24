data "geoserver_wms_store" "remote" {
  workspace = "acme"
  name      = "remote"
}

resource "geoserver_wms_layer" "ortho" {
  workspace   = data.geoserver_wms_store.remote.workspace
  wmsstore    = data.geoserver_wms_store.remote.name
  name        = "ortho"
  native_name = "OI.OrthoimageCoverage"
}
