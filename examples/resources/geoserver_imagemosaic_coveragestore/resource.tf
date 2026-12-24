resource "geoserver_imagemosaic_coveragestore" "ortho" {
  workspace = geoserver_workspace.acme.name
  name      = "ortho"
  url       = "file:/data/ortho"
}

# The coverage inside a mosaic is named after its directory by default.
resource "geoserver_coverage" "ortho" {
  workspace     = geoserver_workspace.acme.name
  coveragestore = geoserver_imagemosaic_coveragestore.ortho.name
  name          = "orthophoto"
  native_name   = "ortho"
  srs           = "EPSG:25830"
}
