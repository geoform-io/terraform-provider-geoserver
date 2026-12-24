resource "geoserver_shapefile_directory_datastore" "shapes" {
  workspace = geoserver_workspace.acme.name
  name      = "shapes"
  directory = "file:/data/stores"
}

# Each .shp file is a table named after the file, without extension.
resource "geoserver_featuretype" "places" {
  workspace = geoserver_workspace.acme.name
  datastore = geoserver_shapefile_directory_datastore.shapes.name
  name      = "places"
  srs       = "EPSG:4326"
}
