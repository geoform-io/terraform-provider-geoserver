# A global group: omit `workspace`.
data "geoserver_layer_group" "basemap" {
  name = "basemap"
}

# A workspace group.
data "geoserver_layer_group" "acme" {
  workspace = "acme"
  name      = "base"
}

output "basemap_layers" {
  value = data.geoserver_layer_group.basemap.layers
}
