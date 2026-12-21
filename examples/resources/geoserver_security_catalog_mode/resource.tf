# List protected layers in the capabilities documents and ask for credentials
# when someone uses them.
resource "geoserver_security_catalog_mode" "this" {
  mode = "CHALLENGE"
}
