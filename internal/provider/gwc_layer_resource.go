package provider

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

var (
	_ resource.Resource                = (*gwcLayerResource)(nil)
	_ resource.ResourceWithConfigure   = (*gwcLayerResource)(nil)
	_ resource.ResourceWithImportState = (*gwcLayerResource)(nil)
)

// Valores por defecto de GeoServer para una capa cacheada nueva.
var (
	gwcDefaultFormats  = []string{"image/png", "image/jpeg"}
	gwcDefaultGridSets = []string{"EPSG:4326", "EPSG:900913"}
)

type gwcLayerResource struct {
	client *geoserver.Client
}

type gwcLayerModel struct {
	ID             types.String `tfsdk:"id"`
	Layer          types.String `tfsdk:"layer"`
	Enabled        types.Bool   `tfsdk:"enabled"`
	MimeFormats    types.Set    `tfsdk:"mime_formats"`
	GridSubsets    types.Set    `tfsdk:"grid_subsets"`
	MetatileWidth  types.Int64  `tfsdk:"metatile_width"`
	MetatileHeight types.Int64  `tfsdk:"metatile_height"`
	Gutter         types.Int64  `tfsdk:"gutter"`
	ExpireCache    types.Int64  `tfsdk:"expire_cache"`
	ExpireClients  types.Int64  `tfsdk:"expire_clients"`
	InMemoryCached types.Bool   `tfsdk:"in_memory_cached"`
	BlobStoreID    types.String `tfsdk:"blob_store_id"`
}

type gridSubsetModel struct {
	GridSet        types.String `tfsdk:"grid_set"`
	Extent         types.List   `tfsdk:"extent"`
	ZoomStart      types.Int64  `tfsdk:"zoom_start"`
	ZoomStop       types.Int64  `tfsdk:"zoom_stop"`
	MinCachedLevel types.Int64  `tfsdk:"min_cached_level"`
	MaxCachedLevel types.Int64  `tfsdk:"max_cached_level"`
}

var gridSubsetAttrTypes = map[string]attr.Type{
	"grid_set":         types.StringType,
	"extent":           types.ListType{ElemType: types.Float64Type},
	"zoom_start":       types.Int64Type,
	"zoom_stop":        types.Int64Type,
	"min_cached_level": types.Int64Type,
	"max_cached_level": types.Int64Type,
}

var gridSubsetObjectType = types.ObjectType{AttrTypes: gridSubsetAttrTypes}

// NewGWCLayerResource returns the geoserver_gwc_layer resource.
func NewGWCLayerResource() resource.Resource { return &gwcLayerResource{} }

func (r *gwcLayerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_gwc_layer"
}

func (r *gwcLayerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	level := []validator.Int64{int64validator.Between(0, 64)}
	resp.Schema = schema.Schema{
		Description: "Tile caching (GeoWebCache) settings of a GeoServer layer or layer group: cached formats, " +
			"gridsets, metatiling and expiration. By default GeoServer creates these settings when a layer is published; " +
			"this resource takes them over. Destroying it disables tile caching for the layer and deletes its cached tiles; " +
			"the layer itself is not touched.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Same as `layer`.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"layer": schema.StringAttribute{
				Description: "Layer to cache: `<workspace>:<layer>` for a layer, or the layer group name " +
					"(`<workspace>:<group>` for a workspace group). Changing it replaces the resource.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"enabled": schema.BoolAttribute{
				Description: "Whether tiles of this layer are cached and served. Defaults to `true`.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"mime_formats": schema.SetAttribute{
				Description: "Cached formats, e.g. `image/png`, `image/png8`, `image/jpeg`, `image/vnd.jpeg-png` " +
					"or `application/vnd.mapbox-vector-tile`. Unset keeps the formats GeoServer configured when the layer " +
					"was published (its caching defaults), or `image/png` and `image/jpeg` if the layer had no tile cache.",
				ElementType:   types.StringType,
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				Validators:    []validator.Set{setvalidator.SizeAtLeast(1)},
			},
			"grid_subsets": schema.SetNestedAttribute{
				Description: "Gridsets the layer is cached in, optionally limited to an extent and a range of zoom levels. " +
					"Unset keeps the gridsets GeoServer configured when the layer was published, or `EPSG:4326` and " +
					"`EPSG:900913` if the layer had no tile cache.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				Validators:    []validator.Set{setvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"grid_set": schema.StringAttribute{
							Description: "Gridset name, either built in (`EPSG:4326`, `EPSG:900913`, `GoogleCRS84Quad`...) or a `geoserver_gwc_gridset`.",
							Required:    true,
							Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"extent": schema.ListAttribute{
							Description: "Area to cache, `[minx, miny, maxx, maxy]` in the gridset CRS. Unset uses the layer " +
								"bounds at the time the cache is saved; GeoServer stores them, but they are not reported as a change. " +
								"After an import the stored extent shows up, and removing it from the plan is harmless.",
							ElementType: types.Float64Type,
							Optional:    true,
							Validators:  []validator.List{listvalidator.SizeBetween(4, 4)},
						},
						"zoom_start": schema.Int64Attribute{
							Description: "First zoom level published. Defaults to the first level of the gridset.",
							Optional:    true,
							Validators:  level,
						},
						"zoom_stop": schema.Int64Attribute{
							Description: "Last zoom level published. Defaults to the last level of the gridset.",
							Optional:    true,
							Validators:  level,
						},
						"min_cached_level": schema.Int64Attribute{
							Description: "First zoom level stored in the cache; levels outside the cached range are rendered on every request.",
							Optional:    true,
							Validators:  level,
						},
						"max_cached_level": schema.Int64Attribute{
							Description: "Last zoom level stored in the cache.",
							Optional:    true,
							Validators:  level,
						},
					},
				},
			},
			"metatile_width": schema.Int64Attribute{
				Description: "Metatiling factor in tiles across (tiles rendered together in one request). Defaults to `4`.",
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(4),
				Validators:  []validator.Int64{int64validator.Between(1, 64)},
			},
			"metatile_height": schema.Int64Attribute{
				Description: "Metatiling factor in tiles down. Defaults to `4`.",
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(4),
				Validators:  []validator.Int64{int64validator.Between(1, 64)},
			},
			"gutter": schema.Int64Attribute{
				Description: "Extra pixels rendered around each metatile to avoid labels and symbols cut at tile edges. Defaults to `0`.",
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(0),
				Validators:  []validator.Int64{int64validator.AtLeast(0)},
			},
			"expire_cache": schema.Int64Attribute{
				Description: "Seconds a cached tile stays valid on the server before it is rendered again. " +
					"`0` keeps tiles forever (the default), `-1` disables server caching and `-2` never expires.",
				Optional:   true,
				Computed:   true,
				Default:    int64default.StaticInt64(0),
				Validators: []validator.Int64{int64validator.AtLeast(-2)},
			},
			"expire_clients": schema.Int64Attribute{
				Description: "Seconds clients may cache a tile (`Cache-Control: max-age`). `0` uses the expiration sent by " +
					"the WMS backend (3600 s when unknown, the default) and `-1` sends no-cache headers.",
				Optional:   true,
				Computed:   true,
				Default:    int64default.StaticInt64(0),
				Validators: []validator.Int64{int64validator.AtLeast(-1)},
			},
			"in_memory_cached": schema.BoolAttribute{
				Description: "Whether tiles also go through the in-memory tile cache, when that cache is enabled in the " +
					"caching defaults. Unset keeps the value GeoServer chose.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"blob_store_id": schema.StringAttribute{
				Description: "Blob store holding the tiles. Unset uses the default blob store.",
				Optional:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (r *gwcLayerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := configureClient(req, resp); c != nil {
		r.client = c
	}
}

// apply copia el plan sobre l, conservando lo que la capa ya tenía y el
// recurso no gestiona (filtros de parámetros, reglas por nivel...).
func (m *gwcLayerModel) apply(ctx context.Context, l *geoserver.GWCLayer) diag.Diagnostics {
	var diags diag.Diagnostics
	l.Name = m.Layer.ValueString()
	l.Enabled = m.Enabled.ValueBool()
	if !m.InMemoryCached.IsNull() && !m.InMemoryCached.IsUnknown() {
		inMem := m.InMemoryCached.ValueBool()
		l.InMemoryCached = &inMem
	}
	l.BlobStoreID = m.BlobStoreID.ValueString()
	if known(m.MimeFormats) {
		l.MimeFormats = setToSorted(ctx, m.MimeFormats)
	} else if len(l.MimeFormats) == 0 {
		l.MimeFormats = append([]string(nil), gwcDefaultFormats...)
	}
	l.MetaWidthHeight = []int{int(m.MetatileWidth.ValueInt64()), int(m.MetatileHeight.ValueInt64())}
	l.Gutter = int(m.Gutter.ValueInt64())
	l.ExpireCache = int(m.ExpireCache.ValueInt64())
	l.ExpireClients = int(m.ExpireClients.ValueInt64())

	if !known(m.GridSubsets) {
		if len(l.GridSubsets) == 0 {
			for _, name := range gwcDefaultGridSets {
				l.GridSubsets = append(l.GridSubsets, geoserver.GWCGridSubset{GridSetName: name})
			}
		}
		return diags
	}
	var subsets []gridSubsetModel
	diags.Append(m.GridSubsets.ElementsAs(ctx, &subsets, false)...)
	l.GridSubsets = l.GridSubsets[:0]
	for _, s := range subsets {
		gs := geoserver.GWCGridSubset{
			GridSetName:    s.GridSet.ValueString(),
			ZoomStart:      intPtr(s.ZoomStart),
			ZoomStop:       intPtr(s.ZoomStop),
			MinCachedLevel: intPtr(s.MinCachedLevel),
			MaxCachedLevel: intPtr(s.MaxCachedLevel),
		}
		if !s.Extent.IsNull() && !s.Extent.IsUnknown() {
			var coords []float64
			diags.Append(s.Extent.ElementsAs(ctx, &coords, false)...)
			gs.Extent = &geoserver.GWCExtent{Coords: coords}
		}
		l.GridSubsets = append(l.GridSubsets, gs)
	}
	sort.Slice(l.GridSubsets, func(i, j int) bool { return l.GridSubsets[i].GridSetName < l.GridSubsets[j].GridSetName })
	return diags
}

// fill vuelca en el modelo lo que devuelve GeoServer. Un gridset sin extent en
// el modelo anterior (plan o estado) se queda sin él: GeoServer guarda ahí los
// límites de la capa, que no son un cambio del usuario. Sin modelo anterior
// (import, o gridsets sin configurar) se refleja el extent guardado.
func (m *gwcLayerModel) fill(ctx context.Context, l *geoserver.GWCLayer) {
	noExtent := map[string]bool{}
	if known(m.GridSubsets) {
		var prior []gridSubsetModel
		_ = m.GridSubsets.ElementsAs(ctx, &prior, false)
		for _, p := range prior {
			if p.Extent.IsNull() {
				noExtent[p.GridSet.ValueString()] = true
			}
		}
	}
	m.ID = types.StringValue(l.Name)
	m.Layer = types.StringValue(l.Name)
	m.Enabled = types.BoolValue(l.Enabled)
	m.InMemoryCached = types.BoolValue(l.InMemoryCached != nil && *l.InMemoryCached)
	m.BlobStoreID = nullIfEmpty(l.BlobStoreID)
	m.MimeFormats = sortedToSet(l.MimeFormats)
	w, h := int64(4), int64(4)
	if len(l.MetaWidthHeight) == 2 {
		w, h = int64(l.MetaWidthHeight[0]), int64(l.MetaWidthHeight[1])
	}
	m.MetatileWidth, m.MetatileHeight = types.Int64Value(w), types.Int64Value(h)
	m.Gutter = types.Int64Value(int64(l.Gutter))
	m.ExpireCache = types.Int64Value(int64(l.ExpireCache))
	m.ExpireClients = types.Int64Value(int64(l.ExpireClients))
	elems := make([]attr.Value, 0, len(l.GridSubsets))
	for _, gs := range l.GridSubsets {
		if noExtent[gs.GridSetName] {
			gs.Extent = nil
		}
		elems = append(elems, gridSubsetObject(gs))
	}
	m.GridSubsets = types.SetValueMust(gridSubsetObjectType, elems)
}

func gridSubsetObject(gs geoserver.GWCGridSubset) types.Object {
	extent := types.ListNull(types.Float64Type)
	if gs.Extent != nil && len(gs.Extent.Coords) > 0 {
		vals := make([]attr.Value, 0, len(gs.Extent.Coords))
		for _, c := range gs.Extent.Coords {
			vals = append(vals, types.Float64Value(c))
		}
		extent = types.ListValueMust(types.Float64Type, vals)
	}
	return types.ObjectValueMust(gridSubsetAttrTypes, map[string]attr.Value{
		"grid_set":         types.StringValue(gs.GridSetName),
		"extent":           extent,
		"zoom_start":       int64Val(gs.ZoomStart),
		"zoom_stop":        int64Val(gs.ZoomStop),
		"min_cached_level": int64Val(gs.MinCachedLevel),
		"max_cached_level": int64Val(gs.MaxCachedLevel),
	})
}

// known indica si un valor del plan es conocido y no nulo.
func known(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }

func intPtr(v types.Int64) *int {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	i := int(v.ValueInt64())
	return &i
}

func int64Val(p *int) types.Int64 {
	if p == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*p))
}

// write crea o sustituye la caché de la capa y relee lo que GeoServer guardó.
func (r *gwcLayerResource) write(ctx context.Context, m *gwcLayerModel) (diags diag.Diagnostics) {
	name := m.Layer.ValueString()
	l, err := r.client.GetGWCLayer(ctx, name)
	switch {
	case geoserver.IsNotFound(err):
		l = &geoserver.GWCLayer{}
	case err != nil:
		diags.AddError("Error reading tile layer", err.Error())
		return diags
	}
	if diags.Append(m.apply(ctx, l)...); diags.HasError() {
		return diags
	}
	if err := r.client.PutGWCLayer(ctx, *l); err != nil {
		diags.AddError("Error saving tile layer", err.Error())
		return diags
	}
	got, err := r.client.GetGWCLayer(ctx, name)
	if err != nil {
		diags.AddError("Error reading tile layer", err.Error())
		return diags
	}
	m.fill(ctx, got)
	return diags
}

func (r *gwcLayerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan gwcLayerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if resp.Diagnostics.Append(r.write(ctx, &plan)...); resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *gwcLayerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state gwcLayerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	l, err := r.client.GetGWCLayer(ctx, state.Layer.ValueString())
	if geoserver.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading tile layer", err.Error())
		return
	}
	state.fill(ctx, l)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *gwcLayerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan gwcLayerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if resp.Diagnostics.Append(r.write(ctx, &plan)...); resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *gwcLayerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state gwcLayerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteGWCLayer(ctx, state.Layer.ValueString()); err != nil && !geoserver.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting tile layer", err.Error())
	}
}

func (r *gwcLayerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected the layer name, e.g. \"<workspace>:<layer>\", got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("layer"), req.ID)...)
}
