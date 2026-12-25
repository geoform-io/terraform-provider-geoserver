data "geoserver_coveragestore" "dem" {
  workspace = "acme"
  name      = "dem"
}

resource "geoserver_coverage" "relief" {
  workspace     = data.geoserver_coveragestore.dem.workspace
  coveragestore = data.geoserver_coveragestore.dem.name
  name          = "relief"
  native_name   = "dem"
}
