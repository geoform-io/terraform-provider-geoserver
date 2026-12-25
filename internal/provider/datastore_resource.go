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

// dataStoreBase son los atributos comunes a todos los data stores vectoriales.
// Cada modelo lo incluye embebido y añade sus parámetros de conexión.
type dataStoreBase struct {
	ID          types.String `tfsdk:"id"`
	Workspace   types.String `tfsdk:"workspace"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Enabled     types.Bool   `tfsdk:"enabled"`
}

func (b *dataStoreBase) common() *dataStoreBase { return b }

// dataStoreModel es un modelo M con sus atributos comunes y la traducción de
// los específicos a parámetros de conexión de GeoServer.
type dataStoreModel[M any] interface {
	*M
	common() *dataStoreBase
	// setParams escribe en p los parámetros gestionados y borra los que el
	// plan deja sin valor; el resto de p no se toca.
	setParams(p geoserver.ConnectionParameters)
	// fromParams copia al modelo los parámetros leídos de GeoServer.
	fromParams(p geoserver.ConnectionParameters) diag.Diagnostics
}

// dataStoreKind describe un tipo de data store vectorial.
type dataStoreKind struct {
	suffix      string // sufijo del recurso: geoserver_<suffix>
	label       string // nombre legible en mensajes
	description string
	apiType     string // campo type de GeoServer
	// attributes son los atributos propios del tipo, sin los comunes.
	attributes map[string]schema.Attribute
	// matches indica si el data store de GeoServer es de este tipo.
	matches func(ds *geoserver.DataStore) bool
}

// dataStoreResource implementa el ciclo de vida de un data store cuyo modelo es M.
type dataStoreResource[M any, P dataStoreModel[M]] struct {
	kind   dataStoreKind
	client *geoserver.Client
}

func (r *dataStoreResource[M, P]) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind.suffix
}

func (r *dataStoreResource[M, P]) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	requiresReplace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	attrs := map[string]schema.Attribute{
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
	}
	for name, a := range r.kind.attributes {
		attrs[name] = a
	}
	resp.Schema = schema.Schema{Description: r.kind.description, Attributes: attrs}
}

func (r *dataStoreResource[M, P]) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *dataStoreResource[M, P]) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan M
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.CreateDataStore(ctx, P(&plan).common().Workspace.ValueString(), r.toAPI(&plan, nil)); err != nil {
		resp.Diagnostics.AddError("Error creating "+r.kind.label, err.Error())
		return
	}
	r.refresh(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *dataStoreResource[M, P]) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state M
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b := P(&state).common()
	ds, err := r.client.GetDataStore(ctx, b.Workspace.ValueString(), b.Name.ValueString())
	if geoserver.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.kind.label, err.Error())
		return
	}
	resp.Diagnostics.Append(r.fromAPI(&state, ds)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *dataStoreResource[M, P]) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan M
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b := P(&plan).common()
	workspace, name := b.Workspace.ValueString(), b.Name.ValueString()

	// Conserva los parámetros que este recurso no gestiona (el PUT reemplaza todo).
	current, err := r.client.GetDataStore(ctx, workspace, name)
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.kind.label+" before update", err.Error())
		return
	}
	if err := r.client.UpdateDataStore(ctx, workspace, name, r.toAPI(&plan, current.ConnectionParameters)); err != nil {
		resp.Diagnostics.AddError("Error updating "+r.kind.label, err.Error())
		return
	}
	r.refresh(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *dataStoreResource[M, P]) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state M
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Sin recurse: las capas publicadas desde el store deben borrarse antes.
	b := P(&state).common()
	err := r.client.DeleteDataStore(ctx, b.Workspace.ValueString(), b.Name.ValueString(), false)
	if err != nil && !geoserver.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting "+r.kind.label, err.Error())
	}
}

func (r *dataStoreResource[M, P]) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	workspace, name, ok := strings.Cut(req.ID, "/")
	if !ok || workspace == "" || name == "" || strings.Contains(name, "/") {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected \"<workspace>/<name>\", got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace"), workspace)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), name)...)
}

func (r *dataStoreResource[M, P]) refresh(ctx context.Context, m *M, diags *diag.Diagnostics) {
	b := P(m).common()
	ds, err := r.client.GetDataStore(ctx, b.Workspace.ValueString(), b.Name.ValueString())
	if err != nil {
		diags.AddError("Error reading "+r.kind.label+" after write", err.Error())
		return
	}
	diags.Append(r.fromAPI(m, ds)...)
}

// toAPI construye el cuerpo de la petición sobreponiendo los parámetros
// gestionados a base.
func (r *dataStoreResource[M, P]) toAPI(m *M, base geoserver.ConnectionParameters) geoserver.DataStore {
	params := make(geoserver.ConnectionParameters, len(base)+5)
	for k, v := range base {
		params[k] = v
	}
	P(m).setParams(params)
	b := P(m).common()
	return geoserver.DataStore{
		Name:                 b.Name.ValueString(),
		Description:          b.Description.ValueString(),
		Type:                 r.kind.apiType,
		Enabled:              b.Enabled.ValueBool(),
		ConnectionParameters: params,
	}
}

func (r *dataStoreResource[M, P]) fromAPI(m *M, ds *geoserver.DataStore) diag.Diagnostics {
	var diags diag.Diagnostics
	if !r.kind.matches(ds) {
		diags.AddError("Not a "+r.kind.label,
			fmt.Sprintf("Data store %q has type %q; manage it with a matching resource.", ds.Name, ds.Type))
		return diags
	}
	b := P(m).common()
	b.ID = types.StringValue(b.Workspace.ValueString() + "/" + ds.Name)
	b.Name = types.StringValue(ds.Name)
	b.Description = nullIfEmpty(ds.Description)
	b.Enabled = types.BoolValue(ds.Enabled)
	diags.Append(P(m).fromParams(ds.ConnectionParameters)...)
	return diags
}
