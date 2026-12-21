# Every member of the group inherits its roles.
resource "geoserver_security_group" "editors" {
  name    = "editors"
  members = [geoserver_security_user.alice.name, geoserver_security_user.bob.name]
  roles   = [geoserver_security_role.editor.name]
}
