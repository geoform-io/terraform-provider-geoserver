# Global WMS settings. Only the attributes written here are managed;
# destroying the resource leaves GeoServer as it is.
resource "geoserver_wms_settings" "global" {
  title              = "Mapas de Acme"
  abstract           = "Servicio WMS público de Acme."
  keywords           = ["mapas", "acme"]
  srs                = ["EPSG:4326", "EPSG:3857", "EPSG:25830"]
  bbox_for_each_crs  = true
  max_request_memory = 65536 # KB
  max_rendering_time = 60    # seconds
}

# Settings of one workspace's own WMS (/geoserver/acme/wms). They start as a
# copy of the global settings; destroying the resource deletes them.
resource "geoserver_wms_settings" "acme" {
  workspace = geoserver_workspace.acme.name
  title     = "Mapas del workspace acme"
  srs       = ["EPSG:4326", "EPSG:3857"]
}
