data "geoserver_layer" "roads" {
  workspace = "acme"
  name      = "roads"
}

# Configure the tile cache of a layer that Terraform does not manage.
resource "geoserver_gwc_layer" "roads" {
  layer        = data.geoserver_layer.roads.id
  mime_formats = ["image/png"]
}
