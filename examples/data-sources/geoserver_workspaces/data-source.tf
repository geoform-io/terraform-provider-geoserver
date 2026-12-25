data "geoserver_workspaces" "all" {}

output "workspaces" {
  value = data.geoserver_workspaces.all.names
}
