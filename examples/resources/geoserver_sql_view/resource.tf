resource "geoserver_sql_view" "big_cities" {
  workspace  = geoserver_workspace.acme.name
  datastore  = geoserver_postgis_datastore.pg.name
  name       = "big_cities"
  sql        = "select id, name, population, geom from geodata.cities where population > %min%"
  key_column = "id"

  geometry = {
    name = "geom"
    type = "Point"
    srid = 4326
  }

  # Always constrain parameters with a regexp: it is what prevents SQL injection.
  parameters = [{
    name             = "min"
    default_value    = "700000"
    regexp_validator = "^[0-9]+$"
  }]

  title = "Big cities"
}
