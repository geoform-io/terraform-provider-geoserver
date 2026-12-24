package provider

import (
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

// Parámetros de conexión del data store WFS de GeoServer.
const (
	paramWFSURL         = "WFSDataStoreFactory:GET_CAPABILITIES_URL"
	paramWFSUser        = "WFSDataStoreFactory:USERNAME"
	paramWFSPassword    = "WFSDataStoreFactory:PASSWORD" // #nosec G101 -- nombre del parámetro, no una credencial
	paramWFSTimeout     = "WFSDataStoreFactory:TIMEOUT"
	paramWFSMaxFeatures = "WFSDataStoreFactory:MAXFEATURES"
)

var _ resource.ResourceWithImportState = (*dataStoreResource[wfsDataStoreModel, *wfsDataStoreModel])(nil)

type wfsDataStoreModel struct {
	dataStoreBase
	CapabilitiesURL types.String `tfsdk:"capabilities_url"`
	User            types.String `tfsdk:"user"`
	Password        types.String `tfsdk:"password"`
	TimeoutMS       types.Int64  `tfsdk:"timeout_ms"`
	MaxFeatures     types.Int64  `tfsdk:"max_features"`
}

// NewWFSDataStoreResource returns the geoserver_wfs_datastore resource.
func NewWFSDataStoreResource() resource.Resource {
	return &dataStoreResource[wfsDataStoreModel, *wfsDataStoreModel]{kind: dataStoreKind{
		suffix: "wfs_datastore",
		label:  "WFS data store",
		description: "A cascaded WFS store: a remote WFS server whose feature types GeoServer republishes " +
			"(with `geoserver_featuretype`).",
		apiType: geoserver.DataStoreTypeWFS,
		attributes: map[string]schema.Attribute{
			"capabilities_url": schema.StringAttribute{
				Description: "URL of the remote server's `GetCapabilities` document, as reachable from GeoServer, " +
					"e.g. `https://example.org/geoserver/wfs?service=WFS&version=1.1.0&request=GetCapabilities`.",
				Required:   true,
				Validators: []validator.String{stringvalidator.RegexMatches(httpURLRegexp, "must be an http:// or https:// URL")},
			},
			"user": schema.StringAttribute{
				Description: "HTTP basic-auth user for the remote server. Requires `password`.",
				Optional:    true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("password")),
				},
			},
			"password": schema.StringAttribute{
				Description: "HTTP basic-auth password for the remote server. GeoServer only returns it encrypted, so " +
					"changes made outside Terraform are not detected, and it is empty after an import until set. Requires `user`.",
				Optional:  true,
				Sensitive: true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.AlsoRequires(path.MatchRoot("user")),
				},
			},
			"timeout_ms": schema.Int64Attribute{
				Description: "Timeout of the requests to the remote server, in milliseconds. If unset, GeoServer applies " +
					"its own default, which is short for slow servers.",
				Optional:   true,
				Validators: []validator.Int64{int64validator.Between(1, 2147483647)},
			},
			"max_features": schema.Int64Attribute{
				Description: "Maximum number of features requested from the remote server per query. Unlimited if unset.",
				Optional:    true,
				Validators:  []validator.Int64{int64validator.Between(1, 2147483647)},
			},
		},
		matches: func(ds *geoserver.DataStore) bool { return ds.ConnectionParameters[paramWFSURL] != "" },
	}}
}

func (m *wfsDataStoreModel) setParams(p geoserver.ConnectionParameters) {
	p[paramWFSURL] = m.CapabilitiesURL.ValueString()
	setOrDelete(p, paramWFSUser, m.User.ValueString())
	setOrDelete(p, paramWFSPassword, m.Password.ValueString())
	setOrDelete(p, paramWFSTimeout, int64Param(m.TimeoutMS))
	setOrDelete(p, paramWFSMaxFeatures, int64Param(m.MaxFeatures))
}

// fromParams no toca la contraseña: GeoServer solo la devuelve cifrada.
func (m *wfsDataStoreModel) fromParams(p geoserver.ConnectionParameters) diag.Diagnostics {
	var diags diag.Diagnostics
	m.CapabilitiesURL = types.StringValue(p[paramWFSURL])
	m.User = nullIfEmpty(p[paramWFSUser])
	m.TimeoutMS = parseInt64Param(p, paramWFSTimeout, &diags)
	m.MaxFeatures = parseInt64Param(p, paramWFSMaxFeatures, &diags)
	return diags
}

func setOrDelete(p geoserver.ConnectionParameters, key, value string) {
	if value == "" {
		delete(p, key)
		return
	}
	p[key] = value
}

// int64Param devuelve "" si v no tiene valor.
func int64Param(v types.Int64) string {
	if v.IsNull() || v.IsUnknown() {
		return ""
	}
	return strconv.FormatInt(v.ValueInt64(), 10)
}

// parseInt64Param lee un parámetro numérico; ausente es null. La consola de
// GeoServer guarda 0 en maxFeatures para "sin límite", que también es null.
func parseInt64Param(p geoserver.ConnectionParameters, key string, diags *diag.Diagnostics) types.Int64 {
	if p[key] == "" {
		return types.Int64Null()
	}
	n, err := strconv.ParseInt(p[key], 10, 64)
	if err != nil {
		diags.AddError("Unexpected connection parameter", fmt.Sprintf("%s has non-numeric value %q.", key, p[key]))
		return types.Int64Null()
	}
	if n == 0 {
		return types.Int64Null()
	}
	return types.Int64Value(n)
}
