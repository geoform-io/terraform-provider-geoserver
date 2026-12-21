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

var (
	_ resource.Resource                = (*groupResource)(nil)
	_ resource.ResourceWithConfigure   = (*groupResource)(nil)
	_ resource.ResourceWithImportState = (*groupResource)(nil)
)

type groupResource struct{ client *geoserver.Client }

type groupModel struct {
	ID      types.String `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	Members types.Set    `tfsdk:"members"`
	Roles   types.Set    `tfsdk:"roles"`
}

// NewGroupResource returns the geoserver_security_group resource.
func NewGroupResource() resource.Resource { return &groupResource{} }

func (r *groupResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_group"
}

func (r *groupResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A GeoServer user group (default user/group service), its members and the roles its members inherit.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Identifier of the group; equal to its name.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Description:   "Group name. Changing it replaces the group.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators: []validator.String{stringvalidator.RegexMatches(userNameRegexp,
					"must contain only letters, digits, '_', '-', '.' and '@'")},
			},
			"members": schema.SetAttribute{
				Description: "Users that belong to the group. When set, the list is authoritative: users not listed are removed from the group. " +
					"When omitted, membership is left as it is. Users are not created implicitly: manage them with `geoserver_security_user`.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
			},
			"roles": schema.SetAttribute{
				Description: "Roles assigned to the group; every member inherits them. When set, the list is authoritative; when omitted, " +
					"assignments are left as they are. Roles are not created implicitly: manage them with `geoserver_security_role`.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
			},
		},
	}
}

func (r *groupResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := configureClient(req, resp); c != nil {
		r.client = c
	}
}

// reconcile adds what is wanted and missing, then removes what is present and
// not wanted.
func reconcile(have, want []string, add, remove func(string) error) error {
	has, wants := map[string]bool{}, map[string]bool{}
	for _, x := range have {
		has[x] = true
	}
	for _, x := range want {
		wants[x] = true
		if !has[x] {
			if err := add(x); err != nil {
				return err
			}
		}
	}
	for _, x := range have {
		if !wants[x] {
			if err := remove(x); err != nil {
				return err
			}
		}
	}
	return nil
}

// sync makes GeoServer match m. Members and roles left unknown (not
// configured) are not touched.
func (r *groupResource) sync(ctx context.Context, m *groupModel, create bool) error {
	group := m.Name.ValueString()
	if create {
		if err := r.client.CreateGroup(ctx, group); err != nil {
			return err
		}
	}
	if !m.Members.IsUnknown() {
		var have []string
		if !create {
			var err error
			if have, err = r.client.GroupUsers(ctx, group); err != nil {
				return err
			}
		}
		if err := reconcile(have, setToSorted(ctx, m.Members),
			func(u string) error { return r.client.AddUserToGroup(ctx, u, group) },
			func(u string) error { return r.client.RemoveUserFromGroup(ctx, u, group) }); err != nil {
			return err
		}
	}
	if !m.Roles.IsUnknown() {
		var have []string
		if !create {
			var err error
			if have, err = r.client.GroupRoles(ctx, group); err != nil {
				return err
			}
		}
		if err := reconcile(have, setToSorted(ctx, m.Roles),
			func(role string) error { return r.client.AssignGroupRole(ctx, group, role) },
			func(role string) error { return r.client.UnassignGroupRole(ctx, group, role) }); err != nil {
			return err
		}
	}
	return nil
}

// refresh reads members and roles back. found is false when the group no longer exists.
func (r *groupResource) refresh(ctx context.Context, m *groupModel) (found bool, err error) {
	group := m.Name.ValueString()
	if ok, err := r.client.GroupExists(ctx, group); err != nil || !ok {
		return false, err
	}
	members, err := r.client.GroupUsers(ctx, group)
	if err != nil {
		return true, err
	}
	roles, err := r.client.GroupRoles(ctx, group)
	if err != nil {
		return true, err
	}
	m.ID = types.StringValue(group)
	m.Members = sortedToSet(members)
	m.Roles = sortedToSet(roles)
	return true, nil
}

func (r *groupResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan groupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.sync(ctx, &plan, true); err != nil {
		resp.Diagnostics.AddError("Error creating group", err.Error())
		return
	}
	if found, err := r.refresh(ctx, &plan); err != nil || !found {
		resp.Diagnostics.AddError("Error reading group after write", errOrMissing(err, "group "+plan.Name.ValueString()))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *groupResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state groupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := r.refresh(ctx, &state)
	if err != nil {
		resp.Diagnostics.AddError("Error reading group", err.Error())
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *groupResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan groupModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.sync(ctx, &plan, false); err != nil {
		resp.Diagnostics.AddError("Error updating group", err.Error())
		return
	}
	if found, err := r.refresh(ctx, &plan); err != nil || !found {
		resp.Diagnostics.AddError("Error reading group after write", errOrMissing(err, "group "+plan.Name.ValueString()))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *groupResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state groupModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	group := state.Name.ValueString()
	// Role assignments live in the role service, not in the group: drop them
	// first so a group created later with the same name starts clean.
	if roles, err := r.client.GroupRoles(ctx, group); err == nil {
		for _, role := range roles {
			if err := r.client.UnassignGroupRole(ctx, group, role); err != nil && !geoserver.IsNotFound(err) {
				resp.Diagnostics.AddError("Error removing role from group", err.Error())
				return
			}
		}
	}
	if err := r.client.DeleteGroup(ctx, group); err != nil && !geoserver.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting group", err.Error())
	}
}

func (r *groupResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}

func errOrMissing(err error, what string) string {
	if err != nil {
		return err.Error()
	}
	return what + " not found right after writing it"
}
