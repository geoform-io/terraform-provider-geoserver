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
	_ resource.Resource                = (*wmsLayerResource)(nil)
	_ resource.ResourceWithConfigure   = (*wmsLayerResource)(nil)
	_ resource.ResourceWithImportState = (*wmsLayerResource)(nil)
)

type wmsLayerResource struct {
	client *geoserver.Client
}

type wmsLayerModel struct {
	ID         types.String `tfsdk:"id"`
	Workspace  types.String `tfsdk:"workspace"`
	WMSStore   types.String `tfsdk:"wmsstore"`
	Name       types.String `tfsdk:"name"`
	NativeName types.String `tfsdk:"native_name"`
	Title      types.String `tfsdk:"title"`
	Abstract   types.String `tfsdk:"abstract"`
	SRS        types.String `tfsdk:"srs"`
	Enabled    types.Bool   `tfsdk:"enabled"`
}

// NewWMSLayerResource returns the geoserver_wms_layer resource.
func NewWMSLayerResource() resource.Resource {
	return &wmsLayerResource{}
}

func (r *wmsLayerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_wms_layer"
}

func (r *wmsLayerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	requiresReplace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keepComputed := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}

	resp.Schema = schema.Schema{
		Description: "A layer of a remote WMS server published through a `geoserver_wms_store` (cascaded WMS). GeoServer creates the matching layer automatically.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Identifier in the form `<workspace>/<wmsstore>/<name>`.",
				Computed:      true,
				PlanModifiers: keepComputed,
			},
			"workspace": schema.StringAttribute{
				Description:   "Workspace of the WMS store. Changing it replaces the layer.",
				Required:      true,
				PlanModifiers: requiresReplace,
				Validators:    []validator.String{stringvalidator.RegexMatches(workspaceNameRegexp, "must be a valid workspace name")},
			},
			"wmsstore": schema.StringAttribute{
				Description:   "WMS store the layer comes from. Changing it replaces the layer.",
				Required:      true,
				PlanModifiers: requiresReplace,
				Validators:    []validator.String{stringvalidator.RegexMatches(noSlashRegexp, "must be non-empty and not contain '/'")},
			},
			"name": schema.StringAttribute{
				Description:   "Published layer name. Changing it replaces the layer.",
				Required:      true,
				PlanModifiers: requiresReplace,
				Validators: []validator.String{
					stringvalidator.RegexMatches(workspaceNameRegexp,
						"must start with a letter or underscore and contain only letters, digits, '_', '-' and '.'"),
				},
			},
			"native_name": schema.StringAttribute{
				Description: "Name of the layer on the remote WMS server. " +
					"Defaults to `name`. Changing it replaces the layer.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"title": schema.StringAttribute{
				Description:   "Human-readable title. GeoServer defaults it to the layer name.",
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
				Description:   "Declared coordinate reference system, e.g. `EPSG:4326`. Defaults to the remote layer's native CRS.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepComputed,
				Validators: []validator.String{
					stringvalidator.RegexMatches(srsRegexp, "must look like AUTHORITY:CODE, e.g. EPSG:4326"),
				},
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

func (r *wmsLayerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *wmsLayerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan wmsLayerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	l := plan.toAPI()
	l.NativeName = plan.NativeName.ValueString()
	if l.NativeName == "" {
		l.NativeName = l.Name
	}
	if err := r.client.CreateWMSLayer(ctx, plan.Workspace.ValueString(), plan.WMSStore.ValueString(), l); err != nil {
		resp.Diagnostics.AddError("Error creating WMS layer", err.Error())
		return
	}
	r.refresh(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *wmsLayerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state wmsLayerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	l, err := r.client.GetWMSLayer(ctx, state.Workspace.ValueString(), state.WMSStore.ValueString(), state.Name.ValueString())
	if geoserver.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading WMS layer", err.Error())
		return
	}
	state.fromAPI(l)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *wmsLayerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan wmsLayerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.UpdateWMSLayer(ctx, plan.Workspace.ValueString(), plan.WMSStore.ValueString(),
		plan.Name.ValueString(), plan.toAPI())
	if err != nil {
		resp.Diagnostics.AddError("Error updating WMS layer", err.Error())
		return
	}
	r.refresh(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *wmsLayerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state wmsLayerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Recurse: GeoServer crea una capa por cada capa en cascada y no borra una sin la otra.
	err := r.client.DeleteWMSLayer(ctx, state.Workspace.ValueString(), state.WMSStore.ValueString(),
		state.Name.ValueString(), true)
	if err != nil && !geoserver.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting WMS layer", err.Error())
	}
}

func (r *wmsLayerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected \"<workspace>/<wmsstore>/<name>\", got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("wmsstore"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), parts[2])...)
}

func (r *wmsLayerResource) refresh(ctx context.Context, m *wmsLayerModel, diags *diag.Diagnostics) {
	l, err := r.client.GetWMSLayer(ctx, m.Workspace.ValueString(), m.WMSStore.ValueString(), m.Name.ValueString())
	if err != nil {
		diags.AddError("Error reading WMS layer after write", err.Error())
		return
	}
	m.fromAPI(l)
}

func (m *wmsLayerModel) toAPI() geoserver.WMSLayer {
	return geoserver.WMSLayer{
		Name:     m.Name.ValueString(),
		Title:    m.Title.ValueString(),
		Abstract: m.Abstract.ValueString(),
		SRS:      m.SRS.ValueString(),
		Enabled:  m.Enabled.ValueBool(),
	}
}

func (m *wmsLayerModel) fromAPI(l *geoserver.WMSLayer) {
	m.ID = types.StringValue(m.Workspace.ValueString() + "/" + m.WMSStore.ValueString() + "/" + l.Name)
	m.Name = types.StringValue(l.Name)
	m.NativeName = types.StringValue(l.NativeName)
	m.Title = types.StringValue(l.Title)
	if l.Abstract == "" {
		m.Abstract = types.StringNull()
	} else {
		m.Abstract = types.StringValue(l.Abstract)
	}
	m.SRS = types.StringValue(l.SRS)
	m.Enabled = types.BoolValue(l.Enabled)
}
