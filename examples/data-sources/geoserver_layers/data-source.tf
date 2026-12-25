data "geoserver_layers" "acme" {
  workspace = "acme"
}

# Cache every layer already published in the workspace.
resource "geoserver_gwc_layer" "acme" {
  for_each = toset(data.geoserver_layers.acme.names)

  layer = "acme:${each.key}"
}
