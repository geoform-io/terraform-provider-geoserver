package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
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
	_ resource.Resource                = (*coverageStoreResource)(nil)
	_ resource.ResourceWithConfigure   = (*coverageStoreResource)(nil)
	_ resource.ResourceWithImportState = (*coverageStoreResource)(nil)
)

// coverageStoreKind describe un tipo de coverage store definido por una URL.
// Los recursos geotiff e imagemosaic comparten implementación.
type coverageStoreKind struct {
	suffix      string // sufijo del recurso: geoserver_<suffix>
	apiType     string // tipo en GeoServer; también el nombre legible en mensajes
	description string
	urlDesc     string
}

var (
	geoTIFFKind = coverageStoreKind{
		suffix:      "geotiff_coveragestore",
		apiType:     geoserver.CoverageStoreTypeGeoTIFF,
		description: "A GeoServer coverage store (raster source) backed by a GeoTIFF file.",
		urlDesc: "GeoServer URL of the `.tif` file, as seen by the GeoServer server (not by Terraform), " +
			"e.g. `file:/data/dem.tif` or `file:data/dem.tif` (relative to the data directory).",
	}
	imageMosaicKind = coverageStoreKind{
		suffix:  "imagemosaic_coveragestore",
		apiType: geoserver.CoverageStoreTypeImageMosaic,
		description: "A GeoServer coverage store that serves a directory of georeferenced rasters (granules) as a " +
			"single coverage. The first time it is read, GeoServer writes the mosaic index into that directory, so it " +
			"must be writable unless the index already exists. Destroying the store never deletes the granules or the index.",
		urlDesc: "GeoServer URL of the directory holding the granules, as seen by the GeoServer server (not by " +
			"Terraform), e.g. `file:/data/ortho` or `file:data/ortho` (relative to the data directory).",
	}
)

type coverageStoreResource struct {
	kind   coverageStoreKind
	client *geoserver.Client
}

type coverageStoreModel struct {
	ID          types.String `tfsdk:"id"`
	Workspace   types.String `tfsdk:"workspace"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Enabled     types.Bool   `tfsdk:"enabled"`
	URL         types.String `tfsdk:"url"`
}

// NewGeoTIFFCoverageStoreResource returns the geoserver_geotiff_coveragestore resource.
func NewGeoTIFFCoverageStoreResource() resource.Resource {
	return &coverageStoreResource{kind: geoTIFFKind}
}

// NewImageMosaicCoverageStoreResource returns the geoserver_imagemosaic_coveragestore resource.
func NewImageMosaicCoverageStoreResource() resource.Resource {
	return &coverageStoreResource{kind: imageMosaicKind}
}

func (r *coverageStoreResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind.suffix
}

func (r *coverageStoreResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	requiresReplace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: r.kind.description,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Identifier in the form `<workspace>/<name>`.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"workspace": schema.StringAttribute{
				Description:   "Workspace the store belongs to. Changing it replaces the store.",
				Required:      true,
				PlanModifiers: requiresReplace,
				Validators:    []validator.String{stringvalidator.RegexMatches(workspaceNameRegexp, "must be a valid workspace name")},
			},
			"name": schema.StringAttribute{
				Description:   "Name of the store. Changing it replaces the store.",
				Required:      true,
				PlanModifiers: requiresReplace,
				Validators:    []validator.String{stringvalidator.RegexMatches(noSlashRegexp, "must be non-empty and not contain '/'")},
			},
			"description": schema.StringAttribute{
				Description: "Free-text description of the store.",
				Optional:    true,
			},
			"enabled": schema.BoolAttribute{
				Description: "Whether the store is enabled. Defaults to `true`.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(true),
			},
			"url": schema.StringAttribute{
				Description: r.kind.urlDesc,
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (r *coverageStoreResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *coverageStoreResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan coverageStoreModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.CreateCoverageStore(ctx, plan.Workspace.ValueString(), r.toAPI(&plan)); err != nil {
		resp.Diagnostics.AddError("Error creating "+r.kind.apiType+" coverage store", err.Error())
		return
	}
	r.refresh(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *coverageStoreResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state coverageStoreModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cs, err := r.client.GetCoverageStore(ctx, state.Workspace.ValueString(), state.Name.ValueString())
	if geoserver.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.kind.apiType+" coverage store", err.Error())
		return
	}
	resp.Diagnostics.Append(r.fromAPI(&state, cs)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *coverageStoreResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan coverageStoreModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.UpdateCoverageStore(ctx, plan.Workspace.ValueString(), plan.Name.ValueString(), r.toAPI(&plan)); err != nil {
		resp.Diagnostics.AddError("Error updating "+r.kind.apiType+" coverage store", err.Error())
		return
	}
	r.refresh(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *coverageStoreResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state coverageStoreModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Sin recurse: las coverages publicadas desde el store deben borrarse antes.
	// Los ficheros nunca se purgan.
	err := r.client.DeleteCoverageStore(ctx, state.Workspace.ValueString(), state.Name.ValueString(), false)
	if err != nil && !geoserver.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting "+r.kind.apiType+" coverage store", err.Error())
	}
}

func (r *coverageStoreResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	workspace, name, ok := strings.Cut(req.ID, "/")
	if !ok || workspace == "" || name == "" || strings.Contains(name, "/") {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected \"<workspace>/<name>\", got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace"), workspace)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
}

func (r *coverageStoreResource) refresh(ctx context.Context, m *coverageStoreModel, diags *diag.Diagnostics) {
	cs, err := r.client.GetCoverageStore(ctx, m.Workspace.ValueString(), m.Name.ValueString())
	if err != nil {
		diags.AddError("Error reading "+r.kind.apiType+" coverage store after write", err.Error())
		return
	}
	diags.Append(r.fromAPI(m, cs)...)
}

func (r *coverageStoreResource) toAPI(m *coverageStoreModel) geoserver.CoverageStore {
	return geoserver.CoverageStore{
		Name:        m.Name.ValueString(),
		Description: m.Description.ValueString(),
		Type:        r.kind.apiType,
		Enabled:     m.Enabled.ValueBool(),
		URL:         m.URL.ValueString(),
	}
}

func (r *coverageStoreResource) fromAPI(m *coverageStoreModel, cs *geoserver.CoverageStore) diag.Diagnostics {
	var diags diag.Diagnostics
	if cs.Type != r.kind.apiType {
		diags.AddError(fmt.Sprintf("Not a %s coverage store", r.kind.apiType),
			fmt.Sprintf("Coverage store %q has type %q; manage it with a matching resource.", cs.Name, cs.Type))
		return diags
	}
	m.ID = types.StringValue(m.Workspace.ValueString() + "/" + cs.Name)
	m.Name = types.StringValue(cs.Name)
	if cs.Description == "" {
		m.Description = types.StringNull()
	} else {
		m.Description = types.StringValue(cs.Description)
	}
	m.Enabled = types.BoolValue(cs.Enabled)
	m.URL = types.StringValue(cs.URL)
	return diags
}
