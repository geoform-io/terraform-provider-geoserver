package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

var (
	_ resource.Resource                = (*gwcGridSetResource)(nil)
	_ resource.ResourceWithConfigure   = (*gwcGridSetResource)(nil)
	_ resource.ResourceWithImportState = (*gwcGridSetResource)(nil)
)

// gwcDefaultPixelSize es el tamaño de píxel estándar OGC (0,28 mm).
const gwcDefaultPixelSize = 0.00028

type gwcGridSetResource struct {
	client *geoserver.Client
}

type gwcGridSetModel struct {
	ID                types.String  `tfsdk:"id"`
	Name              types.String  `tfsdk:"name"`
	Description       types.String  `tfsdk:"description"`
	SRS               types.Int64   `tfsdk:"srs"`
	Extent            types.List    `tfsdk:"extent"`
	AlignTopLeft      types.Bool    `tfsdk:"align_top_left"`
	Resolutions       types.List    `tfsdk:"resolutions"`
	ScaleDenominators types.List    `tfsdk:"scale_denominators"`
	MetersPerUnit     types.Float64 `tfsdk:"meters_per_unit"`
	PixelSize         types.Float64 `tfsdk:"pixel_size"`
	ScaleNames        types.List    `tfsdk:"scale_names"`
	TileWidth         types.Int64   `tfsdk:"tile_width"`
	TileHeight        types.Int64   `tfsdk:"tile_height"`
	YCoordinateFirst  types.Bool    `tfsdk:"y_coordinate_first"`
}

// NewGWCGridSetResource returns the geoserver_gwc_gridset resource.
func NewGWCGridSetResource() resource.Resource { return &gwcGridSetResource{} }

func (r *gwcGridSetResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_gwc_gridset"
}

func (r *gwcGridSetResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	tileSize := []validator.Int64{int64validator.Between(16, 2048)}
	levels := []validator.List{
		listvalidator.SizeAtLeast(1),
		listvalidator.ValueFloat64sAre(float64validator.AtLeast(0)),
		listvalidator.ExactlyOneOf(path.MatchRoot("resolutions"), path.MatchRoot("scale_denominators")),
	}
	resp.Schema = schema.Schema{
		Description: "A custom GeoWebCache gridset: the tile matrix (CRS, extent, zoom levels and tile size) that " +
			"`geoserver_gwc_layer` caches tiles in. Built-in gridsets such as `EPSG:4326` need no resource.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Same as `name`.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description:   "Gridset name. Changing it replaces the resource.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.NoneOfCaseInsensitive("EPSG:4326", "EPSG:900913", "EPSG:3857", "GlobalCRS84Pixel", "GlobalCRS84Scale", "GoogleCRS84Quad"),
				},
			},
			"description": schema.StringAttribute{
				Description: "Free text description.",
				Optional:    true,
			},
			"srs": schema.Int64Attribute{
				Description: "EPSG code of the gridset CRS, e.g. `25830`.",
				Required:    true,
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"extent": schema.ListAttribute{
				Description: "Gridset bounds, `[minx, miny, maxx, maxy]` in the gridset CRS.",
				ElementType: types.Float64Type,
				Required:    true,
				Validators:  []validator.List{listvalidator.SizeBetween(4, 4)},
			},
			"align_top_left": schema.BoolAttribute{
				Description: "Whether the tile matrix starts at the top left corner of the extent instead of the bottom left. Defaults to `false`.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"resolutions": schema.ListAttribute{
				Description: "Resolution of each zoom level, in CRS units per pixel, from the coarsest to the finest. " +
					"Exactly one of `resolutions` and `scale_denominators` is required.",
				ElementType: types.Float64Type,
				Optional:    true,
				Validators:  levels,
			},
			"scale_denominators": schema.ListAttribute{
				Description: "Scale denominator of each zoom level, from the smallest scale to the largest, e.g. `[25000000, 1000000, 100000]`.",
				ElementType: types.Float64Type,
				Optional:    true,
				Validators:  levels,
			},
			"meters_per_unit": schema.Float64Attribute{
				Description: "Meters per CRS unit. GeoServer computes it from the CRS when unset.",
				Optional:    true,
				Computed:    true,
				Validators:  []validator.Float64{float64validator.AtLeast(0)},
			},
			"pixel_size": schema.Float64Attribute{
				Description: "Pixel size in meters used to convert between scales and resolutions. Defaults to `0.00028` (OGC standard).",
				Optional:    true,
				Computed:    true,
				// Sin float64default: su float64 no es igual al decimal guardado en
				// el estado y provocaría un plan con cambios perpetuo.
				PlanModifiers: []planmodifier.Float64{float64planmodifier.UseStateForUnknown()},
				Validators:    []validator.Float64{float64validator.AtLeast(0)},
			},
			"scale_names": schema.ListAttribute{
				Description: "Name of each zoom level (the WMTS tile matrix identifiers). Must have one entry per level. " +
					"GeoServer names them `<name>:<level>` when unset.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
			},
			"tile_width": schema.Int64Attribute{
				Description: "Tile width in pixels. Defaults to `256`.",
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(256),
				Validators:  tileSize,
			},
			"tile_height": schema.Int64Attribute{
				Description: "Tile height in pixels. Defaults to `256`.",
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(256),
				Validators:  tileSize,
			},
			"y_coordinate_first": schema.BoolAttribute{
				Description: "Whether the CRS has north/east axis order (latitude first). Defaults to `false`.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
		},
	}
}

func (r *gwcGridSetResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := configureClient(req, resp); c != nil {
		r.client = c
	}
}

func floatList(ctx context.Context, l types.List, diags *diag.Diagnostics) []float64 {
	if l.IsNull() || l.IsUnknown() {
		return nil
	}
	var out []float64
	diags.Append(l.ElementsAs(ctx, &out, false)...)
	return out
}

func floatListValue(v []float64) types.List {
	if len(v) == 0 {
		return types.ListNull(types.Float64Type)
	}
	elems := make([]attr.Value, 0, len(v))
	for _, f := range v {
		elems = append(elems, types.Float64Value(f))
	}
	return types.ListValueMust(types.Float64Type, elems)
}

func (m *gwcGridSetModel) gridSet(ctx context.Context) (geoserver.GridSet, diag.Diagnostics) {
	var diags diag.Diagnostics
	g := geoserver.GridSet{
		Name:              m.Name.ValueString(),
		Description:       m.Description.ValueString(),
		SRS:               geoserver.GridSetSRS{Number: int(m.SRS.ValueInt64())},
		Extent:            geoserver.GWCExtent{Coords: floatList(ctx, m.Extent, &diags)},
		AlignTopLeft:      m.AlignTopLeft.ValueBool(),
		Resolutions:       floatList(ctx, m.Resolutions, &diags),
		ScaleDenominators: floatList(ctx, m.ScaleDenominators, &diags),
		PixelSize:         gwcDefaultPixelSize,
		TileWidth:         int(m.TileWidth.ValueInt64()),
		TileHeight:        int(m.TileHeight.ValueInt64()),
		YCoordinateFirst:  m.YCoordinateFirst.ValueBool(),
	}
	if known(m.PixelSize) {
		g.PixelSize = m.PixelSize.ValueFloat64()
	}
	if !m.MetersPerUnit.IsNull() && !m.MetersPerUnit.IsUnknown() {
		v := m.MetersPerUnit.ValueFloat64()
		g.MetersPerUnit = &v
	}
	if !m.ScaleNames.IsNull() && !m.ScaleNames.IsUnknown() {
		diags.Append(m.ScaleNames.ElementsAs(ctx, &g.ScaleNames, false)...)
		levels := len(g.Resolutions) + len(g.ScaleDenominators)
		if len(g.ScaleNames) != levels {
			diags.AddAttributeError(path.Root("scale_names"), "Wrong number of scale names",
				"scale_names must have one entry per zoom level.")
		}
	}
	return g, diags
}

func (m *gwcGridSetModel) fill(g *geoserver.GridSet) {
	m.ID = types.StringValue(g.Name)
	m.Name = types.StringValue(g.Name)
	m.Description = nullIfEmpty(g.Description)
	m.SRS = types.Int64Value(int64(g.SRS.Number))
	m.Extent = floatListValue(g.Extent.Coords)
	m.AlignTopLeft = types.BoolValue(g.AlignTopLeft)
	m.Resolutions = floatListValue(g.Resolutions)
	m.ScaleDenominators = floatListValue(g.ScaleDenominators)
	m.MetersPerUnit = types.Float64Null()
	if g.MetersPerUnit != nil {
		m.MetersPerUnit = types.Float64Value(*g.MetersPerUnit)
	}
	m.PixelSize = types.Float64Value(g.PixelSize)
	names := make([]attr.Value, 0, len(g.ScaleNames))
	for _, n := range g.ScaleNames {
		names = append(names, types.StringValue(n))
	}
	m.ScaleNames = types.ListValueMust(types.StringType, names)
	m.TileWidth = types.Int64Value(int64(g.TileWidth))
	m.TileHeight = types.Int64Value(int64(g.TileHeight))
	m.YCoordinateFirst = types.BoolValue(g.YCoordinateFirst)
}

// write crea o sustituye el gridset y relee lo que GeoServer guardó.
func (r *gwcGridSetResource) write(ctx context.Context, m *gwcGridSetModel) diag.Diagnostics {
	g, diags := m.gridSet(ctx)
	if diags.HasError() {
		return diags
	}
	if err := r.client.PutGridSet(ctx, g); err != nil {
		diags.AddError("Error saving gridset", err.Error())
		return diags
	}
	got, err := r.client.GetGridSet(ctx, g.Name)
	if err != nil {
		diags.AddError("Error reading gridset", err.Error())
		return diags
	}
	m.fill(got)
	return diags
}

func (r *gwcGridSetResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gwcGridSetModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.GetGridSet(ctx, plan.Name.ValueString()); err == nil {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Gridset already exists",
			"A gridset named "+plan.Name.ValueString()+" already exists. Import it with `terraform import` to manage it.")
		return
	} else if !geoserver.IsNotFound(err) {
		resp.Diagnostics.AddError("Error reading gridset", err.Error())
		return
	}
	if resp.Diagnostics.Append(r.write(ctx, &plan)...); resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *gwcGridSetResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state gwcGridSetModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	g, err := r.client.GetGridSet(ctx, state.Name.ValueString())
	if geoserver.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading gridset", err.Error())
		return
	}
	state.fill(g)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *gwcGridSetResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan gwcGridSetModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if resp.Diagnostics.Append(r.write(ctx, &plan)...); resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *gwcGridSetResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state gwcGridSetModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteGridSet(ctx, state.Name.ValueString()); err != nil && !geoserver.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting gridset", err.Error())
	}
}

func (r *gwcGridSetResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("name"), req, resp)
}
