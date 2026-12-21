package provider

import (
	"context"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

// Service rule segments are joined with '.', so they cannot contain one.
var serviceSegmentRegexp = regexp.MustCompile(`^(\*|[A-Za-z][A-Za-z0-9_-]*)$`)

var (
	_ resource.Resource                = (*serviceRuleResource)(nil)
	_ resource.ResourceWithConfigure   = (*serviceRuleResource)(nil)
	_ resource.ResourceWithImportState = (*serviceRuleResource)(nil)
)

type serviceRuleResource struct{ client *geoserver.Client }

type serviceRuleModel struct {
	ID      types.String `tfsdk:"id"`
	Service types.String `tfsdk:"service"`
	Method  types.String `tfsdk:"method"`
	Roles   types.Set    `tfsdk:"roles"`
}

// NewServiceRuleResource returns the geoserver_security_service_rule resource.
func NewServiceRuleResource() resource.Resource { return &serviceRuleResource{} }

func (r *serviceRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_service_rule"
}

func (r *serviceRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	segment := []validator.String{stringvalidator.RegexMatches(serviceSegmentRegexp, "must be `*` or a name without '.'")}
	resp.Schema = schema.Schema{
		Description: "A service access rule: which roles can call an OGC service (WMS, WFS, WCS...) or one of its operations. " +
			"Once a service or operation has a rule, users without one of its roles are denied it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "GeoServer rule key, `<service>.<method>`.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"service": schema.StringAttribute{
				Description: "Service the rule applies to, e.g. `wms`, `wfs`, `wcs`, `wps`, or `*` for all. Changing it replaces the rule.",
				Required:    true, PlanModifiers: replace, Validators: segment,
			},
			"method": schema.StringAttribute{
				Description: "Operation (request) the rule applies to, e.g. `GetMap` or `Transaction`, or `*` (the default) for all. Changing it replaces the rule.",
				Optional:    true, Computed: true, Default: stringdefault.StaticString("*"),
				PlanModifiers: replace, Validators: segment,
			},
			"roles": schema.SetAttribute{
				Description: "Roles granted the access; `*` means everyone.",
				ElementType: types.StringType,
				Required:    true,
			},
		},
	}
}

func (r *serviceRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := configureClient(req, resp); c != nil {
		r.client = c
	}
}

func serviceRuleKey(m serviceRuleModel) string {
	return m.Service.ValueString() + "." + m.Method.ValueString()
}

func (r *serviceRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan serviceRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key := serviceRuleKey(plan)
	if err := r.client.CreateServiceRule(ctx, key, setToSorted(ctx, plan.Roles)); err != nil {
		resp.Diagnostics.AddError("Error creating service rule", err.Error())
		return
	}
	plan.ID = types.StringValue(key)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// findRule looks a key up ignoring case: GeoServer may normalise the case of
// service names.
func findRule(rules map[string]string, key string) (string, bool) {
	if v, ok := rules[key]; ok {
		return v, true
	}
	for k, v := range rules {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return "", false
}

func (r *serviceRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state serviceRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	rules, err := r.client.ServiceRules(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service rule", err.Error())
		return
	}
	key := serviceRuleKey(state)
	val, ok := findRule(rules, key)
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	state.ID = types.StringValue(key)
	state.Roles = sortedToSet(splitRoles(val))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *serviceRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan serviceRuleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key := serviceRuleKey(plan)
	if err := r.client.UpdateServiceRule(ctx, key, setToSorted(ctx, plan.Roles)); err != nil {
		resp.Diagnostics.AddError("Error updating service rule", err.Error())
		return
	}
	plan.ID = types.StringValue(key)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *serviceRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state serviceRuleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// GeoServer answers 409 when the rule is already gone.
	if err := r.client.DeleteServiceRule(ctx, serviceRuleKey(state)); err != nil && !geoserver.IsNotFound(err) && !geoserver.IsConflict(err) {
		resp.Diagnostics.AddError("Error deleting service rule", err.Error())
	}
}

// ImportState imports by rule key: `<service>.<method>`.
func (r *serviceRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.Split(req.ID, ".")
	if len(parts) != 2 || !serviceSegmentRegexp.MatchString(parts[0]) || !serviceSegmentRegexp.MatchString(parts[1]) {
		resp.Diagnostics.AddError("Invalid import ID", "Expected `<service>.<method>`, e.g. `wfs.Transaction` or `wms.*`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("method"), parts[1])...)
}
