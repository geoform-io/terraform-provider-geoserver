package provider

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

const paramJNDIReference = "jndiReferenceName"

var _ resource.ResourceWithImportState = (*dataStoreResource[postgisJNDIModel, *postgisJNDIModel])(nil)

type postgisJNDIModel struct {
	dataStoreBase
	JNDIReferenceName types.String `tfsdk:"jndi_reference_name"`
	Schema            types.String `tfsdk:"schema"`
}

// NewPostGISJNDIDataStoreResource returns the geoserver_postgis_jndi_datastore resource.
func NewPostGISJNDIDataStoreResource() resource.Resource {
	notEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	return &dataStoreResource[postgisJNDIModel, *postgisJNDIModel]{kind: dataStoreKind{
		suffix: "postgis_jndi_datastore",
		label:  "PostGIS (JNDI) data store",
		description: "A GeoServer data store backed by a PostGIS database reached through a JNDI connection pool " +
			"defined in the servlet container (e.g. Tomcat), so no credentials are kept in GeoServer or Terraform.",
		apiType: geoserver.DataStoreTypePostGISJNDI,
		attributes: map[string]schema.Attribute{
			"jndi_reference_name": schema.StringAttribute{
				Description: "JNDI name of the connection pool, e.g. `java:comp/env/jdbc/postgres`. GeoServer accepts " +
					"a name that does not exist; the error only shows up when a layer is published.",
				Required:   true,
				Validators: notEmpty,
			},
			"schema": schema.StringAttribute{
				Description: "Database schema. Defaults to `public`.",
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("public"),
				Validators:  notEmpty,
			},
		},
		matches: func(ds *geoserver.DataStore) bool {
			p := ds.ConnectionParameters
			return p[paramDBType] == "postgis" && p[paramJNDIReference] != ""
		},
	}}
}

func (m *postgisJNDIModel) setParams(p geoserver.ConnectionParameters) {
	p[paramDBType] = "postgis"
	p[paramJNDIReference] = m.JNDIReferenceName.ValueString()
	p[paramSchema] = m.Schema.ValueString()
}

func (m *postgisJNDIModel) fromParams(p geoserver.ConnectionParameters) diag.Diagnostics {
	m.JNDIReferenceName = types.StringValue(p[paramJNDIReference])
	m.Schema = types.StringValue(p[paramSchema])
	return nil
}
