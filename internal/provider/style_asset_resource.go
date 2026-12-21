package provider

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"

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
	_ resource.Resource                = (*styleAssetResource)(nil)
	_ resource.ResourceWithConfigure   = (*styleAssetResource)(nil)
	_ resource.ResourceWithImportState = (*styleAssetResource)(nil)
)

type styleAssetResource struct {
	client *geoserver.Client
}

type styleAssetModel struct {
	ID            types.String `tfsdk:"id"`
	Workspace     types.String `tfsdk:"workspace"`
	Name          types.String `tfsdk:"name"`
	ContentBase64 types.String `tfsdk:"content_base64"`
	ContentSHA256 types.String `tfsdk:"content_sha256"`
}

// NewStyleAssetResource returns the geoserver_style_asset resource.
func NewStyleAssetResource() resource.Resource { return &styleAssetResource{} }

func (r *styleAssetResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_style_asset"
}

func (r *styleAssetResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	requiresReplace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A support file of the styles of a workspace (icon, SVG, font...), stored in the workspace's `styles` " +
			"directory. An SLD references it with a relative path, e.g. `<OnlineResource xlink:href=\"icons/marker.png\"/>`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "Identifier in the form `<workspace>/<name>`.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"workspace": schema.StringAttribute{
				Description:   "Workspace owning the file. Changing it replaces the resource.",
				Required:      true,
				PlanModifiers: requiresReplace,
				Validators:    []validator.String{stringvalidator.RegexMatches(workspaceNameRegexp, "must be a valid workspace name")},
			},
			"name": schema.StringAttribute{
				Description: "Relative path inside the styles directory, e.g. `marker.png` or `icons/marker.png`. " +
					"Style definition files (`.sld`, `.xml`, `.css`...) are managed with `geoserver_style`. Changing it replaces the resource.",
				Required:      true,
				PlanModifiers: requiresReplace,
			},
			"content_base64": schema.StringAttribute{
				Description: "File content, base64-encoded, e.g. `filebase64(\"marker.png\")`.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"content_sha256": schema.StringAttribute{
				Description: "Hex SHA-256 of the content.",
				Computed:    true,
			},
		},
	}
}

func (r *styleAssetResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *styleAssetResource) write(ctx context.Context, m *styleAssetModel) error {
	raw, err := base64.StdEncoding.DecodeString(m.ContentBase64.ValueString())
	if err != nil {
		return fmt.Errorf("content_base64 is not valid base64: %w", err)
	}
	if err := r.client.PutStyleAsset(ctx, m.Workspace.ValueString(), m.Name.ValueString(), raw); err != nil {
		return err
	}
	m.fill(raw)
	return nil
}

// fill rellena los atributos derivados del contenido.
func (m *styleAssetModel) fill(raw []byte) {
	sum := sha256.Sum256(raw)
	m.ID = types.StringValue(m.Workspace.ValueString() + "/" + m.Name.ValueString())
	m.ContentSHA256 = types.StringValue(hex.EncodeToString(sum[:]))
}

func (r *styleAssetResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan styleAssetModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := geoserver.ValidStyleAssetName(plan.Name.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Invalid name", err.Error())
		return
	}
	if err := r.write(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Error creating style asset", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *styleAssetResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state styleAssetModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	raw, err := r.client.GetStyleAsset(ctx, state.Workspace.ValueString(), state.Name.ValueString())
	if geoserver.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading style asset", err.Error())
		return
	}
	// Solo se sustituye el contenido si realmente difiere (deriva o import).
	if cur, err := base64.StdEncoding.DecodeString(state.ContentBase64.ValueString()); err != nil || string(cur) != string(raw) {
		state.ContentBase64 = types.StringValue(base64.StdEncoding.EncodeToString(raw))
	}
	state.fill(raw)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *styleAssetResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan styleAssetModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Error updating style asset", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *styleAssetResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state styleAssetModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.DeleteStyleAsset(ctx, state.Workspace.ValueString(), state.Name.ValueString())
	if err != nil && !geoserver.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting style asset", err.Error())
	}
}

func (r *styleAssetResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	workspace, name, ok := strings.Cut(req.ID, "/")
	if !ok || workspace == "" || name == "" {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected \"<workspace>/<name>\" (name may contain '/'), got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace"), workspace)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
}
