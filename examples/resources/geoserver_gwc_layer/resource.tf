resource "geoserver_gwc_layer" "roads" {
  layer = "${geoserver_workspace.acme.name}:${geoserver_featuretype.roads.name}"

  mime_formats = ["image/png8", "image/vnd.jpeg-png"]

  grid_subsets = [
    # Web Mercator, levels 5 to 18 only, cached up to level 16.
    { grid_set = "EPSG:900913", zoom_start = 5, zoom_stop = 18, max_cached_level = 16 },
    # A custom gridset.
    { grid_set = geoserver_gwc_gridset.utm30.name },
  ]

  metatile_width  = 4
  metatile_height = 4
  gutter          = 10

  # Re-render tiles older than a day; let browsers keep them for an hour.
  expire_cache   = 86400
  expire_clients = 3600
}
