# Only editors can use WFS-T.
resource "geoserver_security_service_rule" "wfs_transaction" {
  service = "wfs"
  method  = "Transaction"
  roles   = [geoserver_security_role.editor.name]
}

# Only authenticated users can use WPS at all.
resource "geoserver_security_service_rule" "wps" {
  service = "wps"
  roles   = ["ROLE_AUTHENTICATED"]
}
