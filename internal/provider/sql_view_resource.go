package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

var (
	_ resource.Resource                = (*sqlViewResource)(nil)
	_ resource.ResourceWithConfigure   = (*sqlViewResource)(nil)
	_ resource.ResourceWithImportState = (*sqlViewResource)(nil)
)

type sqlViewResource struct {
	client *geoserver.Client
}

type sqlViewGeometry struct {
	Name types.String `tfsdk:"name"`
	Type types.String `tfsdk:"type"`
	SRID types.Int64  `tfsdk:"srid"`
}

type sqlViewParam struct {
	Name            types.String `tfsdk:"name"`
	DefaultValue    types.String `tfsdk:"default_value"`
	RegexpValidator types.String `tfsdk:"regexp_validator"`
}

type sqlViewModel struct {
	ID         types.String     `tfsdk:"id"`
	Workspace  types.String     `tfsdk:"workspace"`
	DataStore  types.String     `tfsdk:"datastore"`
	Name       types.String     `tfsdk:"name"`
	SQL        types.String     `tfsdk:"sql"`
	KeyColumn  types.String     `tfsdk:"key_column"`
	EscapeSQL  types.Bool       `tfsdk:"escape_sql"`
	Geometry   *sqlViewGeometry `tfsdk:"geometry"`
	Parameters []sqlViewParam   `tfsdk:"parameters"`
	Title      types.String     `tfsdk:"title"`
	Abstract   types.String     `tfsdk:"abstract"`
	SRS        types.String     `tfsdk:"srs"`
	Enabled    types.Bool       `tfsdk:"enabled"`
}

// geometryTypes son los tipos de geometría que acepta una vista SQL.
var geometryTypes = []string{"Geometry", "Point", "LineString", "Polygon", "MultiPoint", "MultiLineString",
	"MultiPolygon", "GeometryCollection"}

// NewSQLViewResource returns the geoserver_sql_view resource.
func NewSQLViewResource() resource.Resource { return &sqlViewResource{} }

func (r *sqlViewResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sql_view"
}

func (r *sqlViewResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	requiresReplace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keepComputed := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "A SQL view (virtual table): a query of a JDBC data store (e.g. PostGIS) published as a layer. " +
			"Use `%name%` in the SQL for request parameters declared in `parameters`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Identifier in the form `<workspace>/<datastore>/<name>`.",
				Computed:      true,
				PlanModifiers: keepComputed,
			},
			"workspace": schema.StringAttribute{
				Description:   "Workspace of the data store. Changing it replaces the view.",
				Required:      true,
				PlanModifiers: requiresReplace,
				Validators:    []validator.String{stringvalidator.RegexMatches(workspaceNameRegexp, "must be a valid workspace name")},
			},
			"datastore": schema.StringAttribute{
				Description:   "JDBC data store the query runs on. Changing it replaces the view.",
				Required:      true,
				PlanModifiers: requiresReplace,
				Validators:    []validator.String{stringvalidator.RegexMatches(noSlashRegexp, "must be non-empty and not contain '/'")},
			},
			"name": schema.StringAttribute{
				Description:   "Name of the view and of the published layer. Changing it replaces the view.",
				Required:      true,
				PlanModifiers: requiresReplace,
				Validators: []validator.String{
					stringvalidator.RegexMatches(workspaceNameRegexp,
						"must start with a letter or underscore and contain only letters, digits, '_', '-' and '.'"),
				},
			},
			"sql": schema.StringAttribute{
				Description: "The SELECT query, without a trailing semicolon.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"key_column": schema.StringAttribute{
				Description: "Column with unique values, used as feature id.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"escape_sql": schema.BoolAttribute{
				Description: "Escape SQL special characters in parameter values. Defaults to `false`.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"geometry": schema.SingleNestedAttribute{
				Description: "The geometry column of the query. Needed to filter spatially and to compute bounds.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{Description: "Column name.", Required: true,
						Validators: []validator.String{stringvalidator.LengthAtLeast(1)}},
					"type": schema.StringAttribute{Description: "One of " + strings.Join(geometryTypes, ", ") + ".", Required: true,
						Validators: []validator.String{stringvalidator.OneOf(geometryTypes...)}},
					"srid": schema.Int64Attribute{Description: "Spatial reference id, e.g. `4326`.", Required: true,
						Validators: []validator.Int64{int64validator.AtLeast(0)}},
				},
			},
			"parameters": schema.ListNestedAttribute{
				Description: "Parameters substituted for `%name%` in the SQL.",
				Optional:    true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{Description: "Parameter name.", Required: true,
						Validators: []validator.String{stringvalidator.RegexMatches(workspaceNameRegexp, "must be a valid identifier")}},
					"default_value": schema.StringAttribute{Description: "Value used when a request gives none.", Required: true},
					"regexp_validator": schema.StringAttribute{
						Description: "Regular expression the value must match. Strongly recommended: it prevents SQL injection.",
						Optional:    true},
				}},
			},
			"title": schema.StringAttribute{
				Description:   "Human-readable title. GeoServer defaults it to the view name.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepComputed,
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"abstract": schema.StringAttribute{
				Description: "Longer description of the layer.",
				Optional:    true,
			},
			"srs": schema.StringAttribute{
				Description:   "Declared CRS, e.g. `EPSG:4326`. Defaults to the one derived from `geometry.srid`.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepComputed,
				Validators:    []validator.String{stringvalidator.RegexMatches(srsRegexp, "must look like AUTHORITY:CODE, e.g. EPSG:4326")},
			},
			"enabled": schema.BoolAttribute{
				Description: "Whether the layer is enabled. Defaults to `true`.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
		},
	}
}

func (r *sqlViewResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*geoserver.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("Expected *geoserver.Client, got %T. This is a bug in the provider.", req.ProviderData))
		return
	}
	r.client = client
}

func (m *sqlViewModel) virtualTable() geoserver.VirtualTable {
	vt := geoserver.VirtualTable{
		Name:      m.Name.ValueString(),
		SQL:       m.SQL.ValueString(),
		EscapeSQL: m.EscapeSQL.ValueBool(),
		KeyColumn: m.KeyColumn.ValueString(),
	}
	if g := m.Geometry; g != nil {
		vt.Geometry = []geoserver.VirtualTableGeometry{{Name: g.Name.ValueString(), Type: g.Type.ValueString(), SRID: int(g.SRID.ValueInt64())}}
	}
	for _, p := range m.Parameters {
		vt.Parameters = append(vt.Parameters, geoserver.VirtualTableParam{
			Name: p.Name.ValueString(), DefaultValue: geoserver.FlexString(p.DefaultValue.ValueString()), RegexpValidator: p.RegexpValidator.ValueString()})
	}
	return vt
}

func (m *sqlViewModel) featureType(meta *geoserver.Metadata) geoserver.FeatureType {
	return geoserver.FeatureType{
		Name:       m.Name.ValueString(),
		NativeName: m.Name.ValueString(),
		Title:      m.Title.ValueString(),
		Abstract:   m.Abstract.ValueString(),
		SRS:        m.SRS.ValueString(),
		Enabled:    m.Enabled.ValueBool(),
		Metadata:   meta,
	}
}

func (m *sqlViewModel) fromAPI(ft *geoserver.FeatureType) error {
	vt, err := ft.Metadata.VirtualTable()
	if err != nil {
		return err
	}
	if vt == nil {
		return fmt.Errorf("feature type %q is not a SQL view; manage it with geoserver_featuretype", ft.Name)
	}
	m.ID = types.StringValue(m.Workspace.ValueString() + "/" + m.DataStore.ValueString() + "/" + ft.Name)
	m.Name = types.StringValue(ft.Name)
	// GeoServer añade un salto de línea final al guardar la consulta: se conserva
	// el texto configurado si solo difiere en espacios en los extremos.
	if cur := m.SQL.ValueString(); m.SQL.IsNull() || strings.TrimSpace(cur) != strings.TrimSpace(vt.SQL) {
		m.SQL = types.StringValue(strings.TrimSpace(vt.SQL))
	}
	m.KeyColumn = nullIfEmpty(vt.KeyColumn)
	m.EscapeSQL = types.BoolValue(vt.EscapeSQL)
	m.Geometry = nil
	if len(vt.Geometry) > 0 {
		g := vt.Geometry[0]
		m.Geometry = &sqlViewGeometry{Name: types.StringValue(g.Name), Type: types.StringValue(g.Type), SRID: types.Int64Value(int64(g.SRID))}
	}
	m.Parameters = nil
	for _, p := range vt.Parameters {
		m.Parameters = append(m.Parameters, sqlViewParam{Name: types.StringValue(p.Name),
			DefaultValue: types.StringValue(string(p.DefaultValue)), RegexpValidator: nullIfEmpty(p.RegexpValidator)})
	}
	m.Title = types.StringValue(ft.Title)
	m.Abstract = nullIfEmpty(ft.Abstract)
	m.SRS = types.StringValue(ft.SRS)
	m.Enabled = types.BoolValue(ft.Enabled)
	return nil
}

func (r *sqlViewResource) refresh(ctx context.Context, m *sqlViewModel) error {
	ft, err := r.client.GetFeatureType(ctx, m.Workspace.ValueString(), m.DataStore.ValueString(), m.Name.ValueString())
	if err != nil {
		return err
	}
	return m.fromAPI(ft)
}

func (r *sqlViewResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sqlViewModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	meta := &geoserver.Metadata{}
	if err := meta.SetVirtualTable(plan.virtualTable()); err != nil {
		resp.Diagnostics.AddError("Error building SQL view", err.Error())
		return
	}
	if err := r.client.CreateFeatureType(ctx, plan.Workspace.ValueString(), plan.DataStore.ValueString(), plan.featureType(meta)); err != nil {
		resp.Diagnostics.AddError("Error creating SQL view", err.Error())
		return
	}
	if err := r.refresh(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Error reading SQL view after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *sqlViewResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state sqlViewModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.refresh(ctx, &state)
	if geoserver.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading SQL view", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *sqlViewResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state sqlViewModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ws, ds, name := plan.Workspace.ValueString(), plan.DataStore.ValueString(), plan.Name.ValueString()
	// Lectura-modificación-escritura: se conservan los demás metadatos del recurso.
	cur, err := r.client.GetFeatureType(ctx, ws, ds, name)
	if err != nil {
		resp.Diagnostics.AddError("Error reading SQL view before update", err.Error())
		return
	}
	meta := cur.Metadata
	if meta == nil {
		meta = &geoserver.Metadata{}
	}
	if err := meta.SetVirtualTable(plan.virtualTable()); err != nil {
		resp.Diagnostics.AddError("Error building SQL view", err.Error())
		return
	}
	// Los límites dependen de la consulta y del CRS: se recalculan si cambian.
	recalculate := !plan.SQL.Equal(state.SQL) || !plan.SRS.Equal(state.SRS) || geometryChanged(plan.Geometry, state.Geometry)
	if err := r.client.UpdateFeatureType(ctx, ws, ds, name, plan.featureType(meta), recalculate); err != nil {
		resp.Diagnostics.AddError("Error updating SQL view", err.Error())
		return
	}
	if err := r.refresh(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Error reading SQL view after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func geometryChanged(a, b *sqlViewGeometry) bool {
	if a == nil || b == nil {
		return a != b
	}
	return !a.Name.Equal(b.Name) || !a.Type.Equal(b.Type) || !a.SRID.Equal(b.SRID)
}

func (r *sqlViewResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sqlViewModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Recurse: la capa se crea con la vista y no se borra una sin la otra.
	err := r.client.DeleteFeatureType(ctx, state.Workspace.ValueString(), state.DataStore.ValueString(), state.Name.ValueString(), true)
	if err != nil && !geoserver.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting SQL view", err.Error())
	}
}

func (r *sqlViewResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected \"<workspace>/<datastore>/<name>\", got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("datastore"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), parts[2])...)
}
