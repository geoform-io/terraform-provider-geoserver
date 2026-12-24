# The pool is defined in the servlet container, e.g. a <Resource name="jdbc/postgres" ...>
# in Tomcat's context.xml. No credentials reach GeoServer's catalog or the Terraform state.
resource "geoserver_postgis_jndi_datastore" "roads" {
  workspace           = geoserver_workspace.acme.name
  name                = "roads"
  jndi_reference_name = "java:comp/env/jdbc/postgres"
  schema              = "geodata"
}

resource "geoserver_featuretype" "roads" {
  workspace = geoserver_workspace.acme.name
  datastore = geoserver_postgis_jndi_datastore.roads.name
  name      = "roads"
  srs       = "EPSG:4326"
}
