package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

// catalogModeID is the fixed id of the singleton geoserver_security_catalog_mode.
const catalogModeID = "catalog"

var (
	_ resource.Resource                = (*catalogModeResource)(nil)
	_ resource.ResourceWithConfigure   = (*catalogModeResource)(nil)
	_ resource.ResourceWithImportState = (*catalogModeResource)(nil)
)

type catalogModeResource struct{ client *geoserver.Client }

type catalogModeModel struct {
	ID   types.String `tfsdk:"id"`
	Mode types.String `tfsdk:"mode"`
}

// NewCatalogModeResource returns the geoserver_security_catalog_mode resource.
func NewCatalogModeResource() resource.Resource { return &catalogModeResource{} }

func (r *catalogModeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_catalog_mode"
}

func (r *catalogModeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The catalog mode: how GeoServer treats layers a user is not allowed to read. " +
			"It is a single global setting, so declare at most one of these resources per GeoServer. " +
			"Destroying it puts GeoServer back on its default mode, `HIDE`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Always `catalog`.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"mode": schema.StringAttribute{
				Description: "`HIDE` hides the layers from capabilities and denies access (GeoServer's default); " +
					"`MIXED` hides them from capabilities but asks for credentials on direct access; " +
					"`CHALLENGE` lists them and asks for credentials when they are used.",
				Required:   true,
				Validators: []validator.String{stringvalidator.OneOf(geoserver.CatalogModeHide, geoserver.CatalogModeMixed, geoserver.CatalogModeChallenge)},
			},
		},
	}
}

func (r *catalogModeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := configureClient(req, resp); c != nil {
		r.client = c
	}
}

func (r *catalogModeResource) write(ctx context.Context, plan *catalogModeModel) error {
	if err := r.client.SetCatalogMode(ctx, plan.Mode.ValueString()); err != nil {
		return err
	}
	plan.ID = types.StringValue(catalogModeID)
	return nil
}

func (r *catalogModeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan catalogModeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Error setting catalog mode", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *catalogModeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state catalogModeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	mode, err := r.client.CatalogMode(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading catalog mode", err.Error())
		return
	}
	state.ID = types.StringValue(catalogModeID)
	state.Mode = types.StringValue(mode)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *catalogModeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan catalogModeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Error setting catalog mode", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete restores GeoServer's default mode.
func (r *catalogModeResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	if err := r.client.SetCatalogMode(ctx, geoserver.CatalogModeHide); err != nil {
		resp.Diagnostics.AddError("Error resetting catalog mode", err.Error())
	}
}

// ImportState accepts any id (conventionally `catalog`): there is only one catalog mode.
func (r *catalogModeResource) ImportState(ctx context.Context, _ resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), catalogModeID)...)
}
