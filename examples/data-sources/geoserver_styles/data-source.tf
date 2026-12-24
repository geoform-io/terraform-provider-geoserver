# Global styles.
data "geoserver_styles" "global" {}

# Styles of a workspace.
data "geoserver_styles" "acme" {
  workspace = "acme"
}
