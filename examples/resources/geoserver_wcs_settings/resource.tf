resource "geoserver_wcs_settings" "global" {
  title             = "Coberturas de Acme"
  max_input_memory  = 1048576 # KB
  max_output_memory = 262144  # KB
  srs               = ["EPSG:4326", "EPSG:25830"]
}

resource "geoserver_wcs_settings" "acme" {
  workspace           = geoserver_workspace.acme.name
  subsampling_enabled = false
}
