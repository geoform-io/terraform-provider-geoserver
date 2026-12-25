package provider

import (
	"context"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

var (
	_ datasource.DataSourceWithConfigure = (*dataStoreDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*coverageStoreDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*wmsStoreDataSource)(nil)
)

const storeIDDescription = "Identifier in the form `<workspace>/<name>`."

type dataStoreDataSource struct{ dataSourceClient }

type dataStoreDataModel struct {
	ID                   types.String      `tfsdk:"id"`
	Workspace            types.String      `tfsdk:"workspace"`
	Name                 types.String      `tfsdk:"name"`
	Type                 types.String      `tfsdk:"type"`
	Description          types.String      `tfsdk:"description"`
	Enabled              types.Bool        `tfsdk:"enabled"`
	ConnectionParameters map[string]string `tfsdk:"connection_parameters"`
}

// NewDataStoreDataSource returns the geoserver_datastore data source.
func NewDataStoreDataSource() datasource.DataSource { return &dataStoreDataSource{} }

func (d *dataStoreDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_datastore"
}

func (d *dataStoreDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads an existing vector data store of any type (PostGIS, GeoPackage, shapefile, Oracle, WFS...), " +
			"including types this provider has no resource for. Fails if it does not exist.",
		Attributes: map[string]schema.Attribute{
			"id":          computedString(storeIDDescription),
			"workspace":   lookupAttr("Workspace of the data store."),
			"name":        lookupAttr("Name of the data store."),
			"type":        computedString("Store type as reported by GeoServer, e.g. `PostGIS`, `GeoPackage` or `Shapefile`."),
			"description": computedString("Description of the store."),
			"enabled":     computedBool("Whether the store is enabled."),
			"connection_parameters": schema.MapAttribute{
				Description: "Connection parameters by GeoServer key, e.g. `host`, `database` or `schema`. " +
					"Passwords and other credentials are left out, so they never reach the state.",
				Computed:    true,
				ElementType: types.StringType,
			},
		},
	}
}

func (d *dataStoreDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m dataStoreDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := scopedID(m.Workspace.ValueString(), m.Name.ValueString())
	ds, err := d.client.GetDataStore(ctx, m.Workspace.ValueString(), m.Name.ValueString())
	if err != nil {
		addReadError(&resp.Diagnostics, "data store", id, err)
		return
	}
	m.ID = types.StringValue(id)
	m.Type = stringOrNull(ds.Type)
	m.Description = stringOrNull(ds.Description)
	m.Enabled = types.BoolValue(ds.Enabled)
	m.ConnectionParameters = publicParameters(ds.ConnectionParameters)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

var (
	// Claves que nombran una credencial: passwd, WFSDataStoreFactory:PASSWORD...
	secretParamKey = regexp.MustCompile(`(?i)passw|pwd|secret|token|credential`)
	// Valores que lo son: cifrados por GeoServer ("crypt1:", "crypt2:", "plain:")
	// o URL con contraseña (p. ej. mongodb://user:pass@host/db).
	secretParamValue = regexp.MustCompile(`^(crypt\d+|plain):|://[^/\s]*:[^/\s]*@`)
)

// publicParameters descarta los parámetros de conexión que contienen
// credenciales, para que no acaben en el estado de Terraform.
func publicParameters(params geoserver.ConnectionParameters) map[string]string {
	out := make(map[string]string, len(params))
	for k, v := range params {
		if !secretParamKey.MatchString(k) && !secretParamValue.MatchString(v) {
			out[k] = v
		}
	}
	return out
}

type coverageStoreDataSource struct{ dataSourceClient }

type coverageStoreDataModel struct {
	ID          types.String `tfsdk:"id"`
	Workspace   types.String `tfsdk:"workspace"`
	Name        types.String `tfsdk:"name"`
	Type        types.String `tfsdk:"type"`
	Description types.String `tfsdk:"description"`
	Enabled     types.Bool   `tfsdk:"enabled"`
	URL         types.String `tfsdk:"url"`
}

// NewCoverageStoreDataSource returns the geoserver_coveragestore data source.
func NewCoverageStoreDataSource() datasource.DataSource { return &coverageStoreDataSource{} }

func (d *coverageStoreDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_coveragestore"
}

func (d *coverageStoreDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads an existing raster store of any type (GeoTIFF, ImageMosaic...). Fails if it does not exist.",
		Attributes: map[string]schema.Attribute{
			"id":          computedString(storeIDDescription),
			"workspace":   lookupAttr("Workspace of the store."),
			"name":        lookupAttr("Name of the store."),
			"type":        computedString("Store type as reported by GeoServer, e.g. `GeoTIFF` or `ImageMosaic`."),
			"description": computedString("Description of the store."),
			"enabled":     computedBool("Whether the store is enabled."),
			"url":         computedString("Location of the data, e.g. `file:/data/dem.tif`."),
		},
	}
}

func (d *coverageStoreDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m coverageStoreDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := scopedID(m.Workspace.ValueString(), m.Name.ValueString())
	cs, err := d.client.GetCoverageStore(ctx, m.Workspace.ValueString(), m.Name.ValueString())
	if err != nil {
		addReadError(&resp.Diagnostics, "coverage store", id, err)
		return
	}
	m.ID = types.StringValue(id)
	m.Type = stringOrNull(cs.Type)
	m.Description = stringOrNull(cs.Description)
	m.Enabled = types.BoolValue(cs.Enabled)
	m.URL = stringOrNull(cs.URL)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type wmsStoreDataSource struct{ dataSourceClient }

type wmsStoreDataModel struct {
	ID              types.String `tfsdk:"id"`
	Workspace       types.String `tfsdk:"workspace"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	CapabilitiesURL types.String `tfsdk:"capabilities_url"`
}

// NewWMSStoreDataSource returns the geoserver_wms_store data source.
func NewWMSStoreDataSource() datasource.DataSource { return &wmsStoreDataSource{} }

func (d *wmsStoreDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_wms_store"
}

func (d *wmsStoreDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads an existing cascaded WMS store. Fails if it does not exist.",
		Attributes: map[string]schema.Attribute{
			"id":               computedString(storeIDDescription),
			"workspace":        lookupAttr("Workspace of the store."),
			"name":             lookupAttr("Name of the store."),
			"description":      computedString("Description of the store."),
			"enabled":          computedBool("Whether the store is enabled."),
			"capabilities_url": computedString("GetCapabilities URL of the remote WMS."),
		},
	}
}

func (d *wmsStoreDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m wmsStoreDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := scopedID(m.Workspace.ValueString(), m.Name.ValueString())
	s, err := d.client.GetWMSStore(ctx, m.Workspace.ValueString(), m.Name.ValueString())
	if err != nil {
		addReadError(&resp.Diagnostics, "WMS store", id, err)
		return
	}
	m.ID = types.StringValue(id)
	m.Description = stringOrNull(s.Description)
	m.Enabled = types.BoolValue(s.Enabled)
	m.CapabilitiesURL = stringOrNull(s.CapabilitiesURL)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
