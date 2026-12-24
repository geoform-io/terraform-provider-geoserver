# A global style.
data "geoserver_style" "polygon" {
  name = "polygon"
}

# A workspace style.
data "geoserver_style" "roads" {
  workspace = "acme"
  name      = "roads"
}

resource "geoserver_featuretype" "roads" {
  workspace     = "acme"
  datastore     = "legacy_pg"
  name          = "roads"
  default_style = data.geoserver_style.roads.reference
}
