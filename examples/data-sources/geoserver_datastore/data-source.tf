# A data store created outside Terraform.
data "geoserver_datastore" "legacy" {
  workspace = "acme"
  name      = "legacy_pg"
}

# Publish one more of its tables, without importing the store.
resource "geoserver_featuretype" "roads" {
  workspace = data.geoserver_datastore.legacy.workspace
  datastore = data.geoserver_datastore.legacy.name
  name      = "roads"
}

output "legacy_database" {
  value = data.geoserver_datastore.legacy.connection_parameters["database"]
}
