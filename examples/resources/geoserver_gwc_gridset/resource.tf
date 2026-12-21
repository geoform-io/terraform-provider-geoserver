# UTM 30N gridset for Spain, with named zoom levels (the WMTS tile matrix ids).
resource "geoserver_gwc_gridset" "utm30" {
  name               = "UTM30N"
  description        = "ETRS89 / UTM zone 30N"
  srs                = 25830
  extent             = [-500000, 3500000, 1500000, 5500000]
  scale_denominators = [8000000, 4000000, 2000000, 1000000, 500000, 250000, 100000, 50000, 25000]
  tile_width         = 256
  tile_height        = 256
}
