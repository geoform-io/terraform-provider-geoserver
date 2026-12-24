package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

var (
	_ datasource.DataSourceWithConfigure = (*layerDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*layersDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*layerGroupDataSource)(nil)
)

type layerDataSource struct{ dataSourceClient }

type layerDataModel struct {
	ID           types.String `tfsdk:"id"`
	Workspace    types.String `tfsdk:"workspace"`
	Name         types.String `tfsdk:"name"`
	Type         types.String `tfsdk:"type"`
	Store        types.String `tfsdk:"store"`
	NativeName   types.String `tfsdk:"native_name"`
	Title        types.String `tfsdk:"title"`
	Abstract     types.String `tfsdk:"abstract"`
	SRS          types.String `tfsdk:"srs"`
	Enabled      types.Bool   `tfsdk:"enabled"`
	DefaultStyle types.String `tfsdk:"default_style"`
	NativeExtent []float64    `tfsdk:"native_extent"`
	LatLonExtent []float64    `tfsdk:"latlon_extent"`
}

// NewLayerDataSource returns the geoserver_layer data source.
func NewLayerDataSource() datasource.DataSource { return &layerDataSource{} }

func (d *layerDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_layer"
}

func (d *layerDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads an existing published layer of any kind (vector, raster or cascaded) without having to know its store. " +
			"Fails if it does not exist.",
		Attributes: map[string]schema.Attribute{
			"id": computedString("Qualified layer name, `<workspace>:<name>`, as used by OGC requests and by " +
				"`geoserver_gwc_layer`."),
			"workspace":     lookupAttr("Workspace of the layer."),
			"name":          lookupAttr("Name of the layer, without the workspace."),
			"type":          computedString("Kind of layer: `VECTOR`, `RASTER`, `WMS` or `WMTS`."),
			"store":         computedString("Name of the store the layer is published from."),
			"native_name":   computedString("Name of the table, coverage or remote layer in the store."),
			"title":         computedString("Human-readable title."),
			"abstract":      computedString("Longer description of the layer."),
			"srs":           computedString("Declared coordinate reference system, e.g. `EPSG:4326`."),
			"enabled":       computedBool("Whether the layer is enabled."),
			"default_style": computedString("Default style: `<style>` (a global style) or `<workspace>:<style>`. Null for layers without one, such as cascaded layers."),
			"native_extent": extentAttr("Extent in the native CRS, `[minx, miny, maxx, maxy]`."),
			"latlon_extent": extentAttr("Extent in degrees (WGS 84), `[minx, miny, maxx, maxy]`."),
		},
	}
}

func extentAttr(description string) schema.ListAttribute {
	return schema.ListAttribute{Description: description, Computed: true, ElementType: types.Float64Type}
}

// extent devuelve nil (null en Terraform) si GeoServer no calculó el bbox.
func extent(b *geoserver.BoundingBox) []float64 {
	if b == nil {
		return nil
	}
	return []float64{b.MinX, b.MinY, b.MaxX, b.MaxY}
}

func (d *layerDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m layerDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := m.Workspace.ValueString() + ":" + m.Name.ValueString()
	l, err := d.client.GetLayer(ctx, m.Workspace.ValueString(), m.Name.ValueString())
	if err != nil {
		addReadError(&resp.Diagnostics, "layer", id, err)
		return
	}
	m.ID = types.StringValue(id)
	m.Type = stringOrNull(l.Type)
	m.Store = stringOrNull(l.Store)
	m.NativeName = stringOrNull(l.Resource.NativeName)
	m.Title = stringOrNull(l.Resource.Title)
	m.Abstract = stringOrNull(l.Resource.Abstract)
	m.SRS = stringOrNull(l.Resource.SRS)
	m.Enabled = types.BoolValue(l.Resource.Enabled)
	m.DefaultStyle = types.StringNull()
	if ref := l.DefaultStyle; ref != nil {
		m.DefaultStyle = types.StringValue(ref.Name)
		if ref.Workspace != "" {
			m.DefaultStyle = types.StringValue(ref.Workspace + ":" + ref.Name)
		}
	}
	m.NativeExtent = extent(l.Resource.NativeBBox)
	m.LatLonExtent = extent(l.Resource.LatLonBBox)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type layersDataSource struct{ dataSourceClient }

type layersDataModel struct {
	Workspace types.String `tfsdk:"workspace"`
	Names     []string     `tfsdk:"names"`
}

// NewLayersDataSource returns the geoserver_layers data source.
func NewLayersDataSource() datasource.DataSource { return &layersDataSource{} }

func (d *layersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_layers"
}

func (d *layersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the layers published in a workspace. Fails if the workspace does not exist.",
		Attributes: map[string]schema.Attribute{
			"workspace": lookupAttr("Workspace whose layers are listed."),
			"names":     computedStrings("Layer names without the workspace, sorted alphabetically. Layer groups are not included."),
		},
	}
}

func (d *layersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m layersDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || !d.requireWorkspace(ctx, m.Workspace.ValueString(), &resp.Diagnostics) {
		return
	}
	names, err := d.client.ListLayers(ctx, m.Workspace.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Error listing layers", err.Error())
		return
	}
	m.Names = sortedNames(names)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type layerGroupDataSource struct{ dataSourceClient }

type layerGroupDataModel struct {
	ID          types.String `tfsdk:"id"`
	Workspace   types.String `tfsdk:"workspace"`
	Name        types.String `tfsdk:"name"`
	Title       types.String `tfsdk:"title"`
	Mode        types.String `tfsdk:"mode"`
	Layers      []string     `tfsdk:"layers"`
	LayerGroups []string     `tfsdk:"layer_groups"`
}

// NewLayerGroupDataSource returns the geoserver_layer_group data source.
func NewLayerGroupDataSource() datasource.DataSource { return &layerGroupDataSource{} }

func (d *layerGroupDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_layer_group"
}

func (d *layerGroupDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads an existing layer group, global or scoped to a workspace. Fails if it does not exist.",
		Attributes: map[string]schema.Attribute{
			"id":        computedString("Identifier: `<workspace>/<name>`, or `<name>` for a global group."),
			"workspace": optionalWorkspaceAttr("Workspace of the group. Omit it to read a global group."),
			"name":      lookupAttr("Name of the group."),
			"title":     computedString("Human-readable title."),
			"mode":      computedString("Group mode: `SINGLE`, `OPAQUE_CONTAINER`, `NAMED`, `CONTAINER` or `EO`."),
			"layers": computedStrings("Member layers in drawing order, always qualified as `<workspace>:<name>` " +
				"(unlike the `geoserver_layer_group` resource, whose layers belong to its own workspace)."),
			"layer_groups": computedStrings("Nested groups in drawing order: `<workspace>:<name>`, or `<name>` for global groups."),
		},
	}
}

func (d *layerGroupDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m layerGroupDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := scopedID(m.Workspace.ValueString(), m.Name.ValueString())
	g, err := d.client.GetLayerGroup(ctx, m.Workspace.ValueString(), m.Name.ValueString())
	if err != nil {
		addReadError(&resp.Diagnostics, "layer group", id, err)
		return
	}
	m.ID = types.StringValue(id)
	m.Title = stringOrNull(g.Title)
	m.Mode = stringOrNull(g.Mode)
	m.Layers, m.LayerGroups = []string{}, []string{}
	for _, member := range g.Members {
		if member.Type == geoserver.MemberLayerGroup {
			m.LayerGroups = append(m.LayerGroups, member.Name)
		} else {
			m.Layers = append(m.Layers, member.Name)
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
