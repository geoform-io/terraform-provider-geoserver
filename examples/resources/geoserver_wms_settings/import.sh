# Global settings are imported as "global"; a workspace's own settings as
# "workspaces/<workspace>".
terraform import geoserver_wms_settings.global global
terraform import geoserver_wms_settings.acme workspaces/acme
