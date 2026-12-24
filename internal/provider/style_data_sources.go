package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

var (
	_ datasource.DataSourceWithConfigure = (*styleDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*stylesDataSource)(nil)
)

type styleDataSource struct{ dataSourceClient }

type styleDataModel struct {
	ID        types.String `tfsdk:"id"`
	Workspace types.String `tfsdk:"workspace"`
	Name      types.String `tfsdk:"name"`
	Reference types.String `tfsdk:"reference"`
	Format    types.String `tfsdk:"format"`
	Filename  types.String `tfsdk:"filename"`
	SLD       types.String `tfsdk:"sld"`
}

// NewStyleDataSource returns the geoserver_style data source.
func NewStyleDataSource() datasource.DataSource { return &styleDataSource{} }

func (d *styleDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_style"
}

func (d *styleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads an existing style, global (such as GeoServer's own `polygon` or `raster`) or scoped to a workspace. " +
			"Fails if it does not exist.",
		Attributes: map[string]schema.Attribute{
			"id":        computedString("Identifier: `<workspace>/<name>`, or `<name>` for a global style."),
			"workspace": optionalWorkspaceAttr("Workspace of the style. Omit it to read a global style."),
			"name":      lookupAttr("Name of the style."),
			"reference": computedString("The style in the form `default_style` expects: `<style>` or `<workspace>:<style>`."),
			"format":    computedString("Style language: `sld`, or `css`, `ysld`, `mbstyle`... with the matching GeoServer extension."),
			"filename":  computedString("File holding the style in the data directory."),
			"sld":       computedString("SLD document. Null if `format` is not `sld`."),
		},
	}
}

func (d *styleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m styleDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ws, name := m.Workspace.ValueString(), m.Name.ValueString()
	st, err := d.client.GetStyle(ctx, ws, name)
	if err != nil {
		addReadError(&resp.Diagnostics, "style", scopedID(ws, name), err)
		return
	}
	m.ID = types.StringValue(scopedID(ws, name))
	m.Reference = types.StringValue(name)
	if ws != "" {
		m.Reference = types.StringValue(ws + ":" + name)
	}
	m.Format = stringOrNull(st.Format)
	m.Filename = stringOrNull(st.Filename)
	m.SLD = types.StringNull()
	if st.Format == geoserver.StyleFormatSLD {
		doc, err := d.client.GetStyleSLD(ctx, ws, name)
		if err != nil {
			addReadError(&resp.Diagnostics, "SLD of style", scopedID(ws, name), err)
			return
		}
		m.SLD = types.StringValue(doc)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type stylesDataSource struct{ dataSourceClient }

type stylesDataModel struct {
	Workspace types.String `tfsdk:"workspace"`
	Names     []string     `tfsdk:"names"`
}

// NewStylesDataSource returns the geoserver_styles data source.
func NewStylesDataSource() datasource.DataSource { return &stylesDataSource{} }

func (d *stylesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_styles"
}

func (d *stylesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the global styles, or the styles of a workspace. Fails if the workspace does not exist.",
		Attributes: map[string]schema.Attribute{
			"workspace": optionalWorkspaceAttr("Workspace whose styles are listed. Omit it to list the global styles."),
			"names":     computedStrings("Style names without the workspace, sorted alphabetically."),
		},
	}
}

func (d *stylesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m stylesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ws := m.Workspace.ValueString()
	if ws != "" && !d.requireWorkspace(ctx, ws, &resp.Diagnostics) {
		return
	}
	names, err := d.client.ListStyles(ctx, ws)
	if err != nil {
		resp.Diagnostics.AddError("Error listing styles", err.Error())
		return
	}
	m.Names = sortedNames(names)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
