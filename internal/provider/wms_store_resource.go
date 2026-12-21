package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

// httpURLRegexp acepta URLs http(s) sin espacios.
var httpURLRegexp = regexp.MustCompile(`^https?://[^\s]+$`)

var (
	_ resource.Resource                = (*wmsStoreResource)(nil)
	_ resource.ResourceWithConfigure   = (*wmsStoreResource)(nil)
	_ resource.ResourceWithImportState = (*wmsStoreResource)(nil)
)

type wmsStoreResource struct {
	client *geoserver.Client
}

type wmsStoreModel struct {
	ID              types.String `tfsdk:"id"`
	Workspace       types.String `tfsdk:"workspace"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	CapabilitiesURL types.String `tfsdk:"capabilities_url"`
	User            types.String `tfsdk:"user"`
	Password        types.String `tfsdk:"password"`
	MaxConnections  types.Int64  `tfsdk:"max_connections"`
	ReadTimeout     types.Int64  `tfsdk:"read_timeout"`
	ConnectTimeout  types.Int64  `tfsdk:"connect_timeout"`
}

// NewWMSStoreResource returns the geoserver_wms_store resource.
func NewWMSStoreResource() resource.Resource {
	return &wmsStoreResource{}
}

func (r *wmsStoreResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_wms_store"
}

func (r *wmsStoreResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	requiresReplace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keepInt := []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}
	positive := []validator.Int64{int64validator.AtLeast(1)}

	resp.Schema = schema.Schema{
		Description: "A cascaded WMS store: a remote WMS server whose layers GeoServer republishes (see `geoserver_wms_layer`).",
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
			"capabilities_url": schema.StringAttribute{
				Description: "URL of the remote server's `GetCapabilities` document, as reachable from GeoServer, " +
					"e.g. `https://example.org/geoserver/wms?service=WMS&request=GetCapabilities`.",
				Required: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(httpURLRegexp, "must be an http:// or https:// URL"),
				},
			},
			"user": schema.StringAttribute{
				Description: "HTTP basic-auth user for the remote server.",
				Optional:    true,
			},
			"password": schema.StringAttribute{
				Description: "HTTP basic-auth password for the remote server. GeoServer never returns it, so " +
					"changes made outside Terraform are not detected.",
				Optional:  true,
				Sensitive: true,
			},
			"max_connections": schema.Int64Attribute{
				Description:   "Maximum concurrent connections to the remote server. Chosen by GeoServer if unset.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepInt,
				Validators:    positive,
			},
			"read_timeout": schema.Int64Attribute{
				Description:   "Read timeout in seconds. Chosen by GeoServer if unset.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepInt,
				Validators:    positive,
			},
			"connect_timeout": schema.Int64Attribute{
				Description:   "Connect timeout in seconds. Chosen by GeoServer if unset.",
				Optional:      true,
				Computed:      true,
				PlanModifiers: keepInt,
				Validators:    positive,
			},
		},
	}
}

func (r *wmsStoreResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *wmsStoreResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan wmsStoreModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.CreateWMSStore(ctx, plan.Workspace.ValueString(), plan.toAPI()); err != nil {
		resp.Diagnostics.AddError("Error creating WMS store", err.Error())
		return
	}
	r.refresh(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *wmsStoreResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state wmsStoreModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.client.GetWMSStore(ctx, state.Workspace.ValueString(), state.Name.ValueString())
	if geoserver.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading WMS store", err.Error())
		return
	}
	state.fromAPI(s)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *wmsStoreResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan wmsStoreModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.UpdateWMSStore(ctx, plan.Workspace.ValueString(), plan.Name.ValueString(), plan.toAPI()); err != nil {
		resp.Diagnostics.AddError("Error updating WMS store", err.Error())
		return
	}
	r.refresh(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *wmsStoreResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state wmsStoreModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Sin recurse: las capas publicadas desde el store deben borrarse antes.
	err := r.client.DeleteWMSStore(ctx, state.Workspace.ValueString(), state.Name.ValueString(), false)
	if err != nil && !geoserver.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting WMS store", err.Error())
	}
}

func (r *wmsStoreResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	workspace, name, ok := strings.Cut(req.ID, "/")
	if !ok || workspace == "" || name == "" || strings.Contains(name, "/") {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected \"<workspace>/<name>\", got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace"), workspace)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
}

func (r *wmsStoreResource) refresh(ctx context.Context, m *wmsStoreModel, diags *diag.Diagnostics) {
	s, err := r.client.GetWMSStore(ctx, m.Workspace.ValueString(), m.Name.ValueString())
	if err != nil {
		diags.AddError("Error reading WMS store after write", err.Error())
		return
	}
	m.fromAPI(s)
}

func (m *wmsStoreModel) toAPI() geoserver.WMSStore {
	return geoserver.WMSStore{
		Name:            m.Name.ValueString(),
		Description:     m.Description.ValueString(),
		Type:            geoserver.WMSStoreType,
		Enabled:         m.Enabled.ValueBool(),
		CapabilitiesURL: m.CapabilitiesURL.ValueString(),
		User:            m.User.ValueString(),
		Password:        m.Password.ValueString(),
		MaxConnections:  int(m.MaxConnections.ValueInt64()),
		ReadTimeout:     int(m.ReadTimeout.ValueInt64()),
		ConnectTimeout:  int(m.ConnectTimeout.ValueInt64()),
	}
}

// fromAPI copia el estado remoto al modelo. La contraseña no se toca: GeoServer
// no la devuelve y se conserva la del plan o del estado.
func (m *wmsStoreModel) fromAPI(s *geoserver.WMSStore) {
	m.ID = types.StringValue(m.Workspace.ValueString() + "/" + s.Name)
	m.Name = types.StringValue(s.Name)
	m.Description = nullIfEmpty(s.Description)
	m.Enabled = types.BoolValue(s.Enabled)
	m.CapabilitiesURL = types.StringValue(s.CapabilitiesURL)
	m.User = nullIfEmpty(s.User)
	m.MaxConnections = types.Int64Value(int64(s.MaxConnections))
	m.ReadTimeout = types.Int64Value(int64(s.ReadTimeout))
	m.ConnectTimeout = types.Int64Value(int64(s.ConnectTimeout))
}

func nullIfEmpty(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}
