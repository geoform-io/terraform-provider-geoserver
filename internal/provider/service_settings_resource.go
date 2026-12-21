package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

// Los recursos geoserver_wms_settings, geoserver_wfs_settings y
// geoserver_wcs_settings comparten implementación: cada uno es una tabla de
// atributos (settingField) que se traduce a claves del documento JSON de
// ajustes del servicio. Solo se envían los atributos presentes en la
// configuración; el resto del documento se devuelve tal cual lo tiene
// GeoServer, así que nada que el usuario no haya escrito cambia.

// globalSettingsID es el id de los ajustes globales de un servicio; los de un
// workspace usan "workspaces/<nombre>".
const globalSettingsID = "global"

const workspaceSettingsIDPrefix = "workspaces/"

type settingKind int

const (
	settingString settingKind = iota
	settingBool
	settingInt
	settingStringList
)

// settingField enlaza un atributo de Terraform con una clave del documento.
type settingField struct {
	attr string
	key  string
	kind settingKind
	desc string

	stringValidators []validator.String
	intValidators    []validator.Int64
	listValidators   []validator.List
}

// commonSettingFields son los ajustes que tienen WMS, WFS y WCS.
var commonSettingFields = []settingField{
	{attr: "enabled", key: "enabled", kind: settingBool,
		desc: "Whether the service is enabled. A disabled service answers every request with an error."},
	{attr: "title", key: "title", kind: settingString, desc: "Title advertised in the capabilities document."},
	{attr: "abstract", key: "abstrct", kind: settingString, desc: "Abstract advertised in the capabilities document."},
	{attr: "maintainer", key: "maintainer", kind: settingString, desc: "Maintainer of the service."},
	{attr: "online_resource", key: "onlineResource", kind: settingString, desc: "URL of the service's online resource."},
	{attr: "fees", key: "fees", kind: settingString, desc: "Fees for using the service."},
	{attr: "access_constraints", key: "accessConstraints", kind: settingString, desc: "Access constraints of the service."},
	{attr: "keywords", key: "keywords", kind: settingStringList, desc: "Keywords advertised in the capabilities document."},
	{attr: "srs", key: "srs", kind: settingStringList,
		desc: "Coordinate reference systems advertised in the capabilities document, e.g. `[\"EPSG:4326\", \"EPSG:3857\"]`. " +
			"An empty list advertises every CRS GeoServer supports.",
		listValidators: []validator.List{listvalidator.ValueStringsAre(
			stringvalidator.RegexMatches(srsRegexp, "must be a CRS identifier such as EPSG:4326"))}},
	{attr: "cite_compliant", key: "citeCompliant", kind: settingBool,
		desc: "Whether the service strictly follows the OGC CITE compliance tests."},
	{attr: "verbose", key: "verbose", kind: settingBool, desc: "Whether responses are pretty-printed."},
	{attr: "schema_base_url", key: "schemaBaseURL", kind: settingString,
		desc: "Base URL of the OGC schemas referenced in responses."},
}

var nonNegative = []validator.Int64{int64validator.AtLeast(0)}

var wmsSettingFields = []settingField{
	{attr: "bbox_for_each_crs", key: "bboxForEachCRS", kind: settingBool,
		desc: "Whether the capabilities document lists a bounding box for every advertised CRS of each layer."},
	{attr: "interpolation", key: "interpolation", kind: settingString,
		desc:             "Default raster interpolation: `Nearest`, `Bilinear` or `Bicubic`.",
		stringValidators: []validator.String{stringvalidator.OneOf("Nearest", "Bilinear", "Bicubic")}},
	{attr: "dynamic_styling_disabled", key: "dynamicStylingDisabled", kind: settingBool,
		desc: "Whether requests may not carry their own styles (`SLD`, `SLD_BODY`)."},
	{attr: "max_buffer", key: "maxBuffer", kind: settingInt, intValidators: nonNegative,
		desc: "Maximum search radius, in pixels, around a GetFeatureInfo point. `0` means no limit."},
	{attr: "max_request_memory", key: "maxRequestMemory", kind: settingInt, intValidators: nonNegative,
		desc: "Maximum memory, in KB, a GetMap request may use to render. `0` means no limit."},
	{attr: "max_rendering_time", key: "maxRenderingTime", kind: settingInt, intValidators: nonNegative,
		desc: "Maximum time, in seconds, a GetMap request may spend rendering. `0` means no limit."},
	{attr: "max_rendering_errors", key: "maxRenderingErrors", kind: settingInt, intValidators: nonNegative,
		desc: "Maximum rendering errors tolerated before a GetMap request fails. `0` means no limit."},
}

var wfsSettingFields = []settingField{
	{attr: "service_level", key: "serviceLevel", kind: settingString,
		desc:             "Operations offered: `BASIC` (read only), `TRANSACTIONAL` (adds Transaction) or `COMPLETE` (adds LockFeature).",
		stringValidators: []validator.String{stringvalidator.OneOf("BASIC", "TRANSACTIONAL", "COMPLETE")}},
	{attr: "max_features", key: "maxFeatures", kind: settingInt, intValidators: nonNegative,
		desc: "Maximum number of features a GetFeature request returns."},
	{attr: "feature_bounding", key: "featureBounding", kind: settingBool,
		desc: "Whether each returned feature carries its bounding box."},
	{attr: "hits_ignore_max_features", key: "hitsIgnoreMaxFeatures", kind: settingBool,
		desc: "Whether `resultType=hits` requests ignore `max_features`."},
	{attr: "canonical_schema_location", key: "canonicalSchemaLocation", kind: settingBool,
		desc: "Whether responses reference the canonical OGC schema locations instead of local copies."},
	{attr: "encode_feature_member", key: "encodeFeatureMember", kind: settingBool,
		desc: "Whether GML 3 responses use `featureMember` instead of `featureMembers`."},
}

var wcsSettingFields = []settingField{
	{attr: "max_input_memory", key: "maxInputMemory", kind: settingInt,
		desc: "Maximum amount of data, in KB, a GetCoverage request may read. `0` or less means no limit."},
	{attr: "max_output_memory", key: "maxOutputMemory", kind: settingInt,
		desc: "Maximum size, in KB, of a GetCoverage response. `0` or less means no limit."},
	{attr: "subsampling_enabled", key: "subsamplingEnabled", kind: settingBool,
		desc: "Whether GetCoverage requests may subsample the coverage."},
	{attr: "gml_prefixing", key: "gmlPrefixing", kind: settingBool,
		desc: "Whether WCS 1.0 responses prefix GML elements with `gml:`."},
	{attr: "lat_lon", key: "latLon", kind: settingBool,
		desc: "Whether WCS 1.1 responses use latitude/longitude axis order."},
}

var (
	_ resource.Resource                = (*serviceSettingsResource)(nil)
	_ resource.ResourceWithConfigure   = (*serviceSettingsResource)(nil)
	_ resource.ResourceWithImportState = (*serviceSettingsResource)(nil)
)

type serviceSettingsResource struct {
	client  *geoserver.Client
	service geoserver.Service
	label   string
	fields  []settingField
}

// NewWMSSettingsResource returns the geoserver_wms_settings resource.
func NewWMSSettingsResource() resource.Resource {
	return newServiceSettingsResource(geoserver.ServiceWMS, "WMS", wmsSettingFields)
}

// NewWFSSettingsResource returns the geoserver_wfs_settings resource.
func NewWFSSettingsResource() resource.Resource {
	return newServiceSettingsResource(geoserver.ServiceWFS, "WFS", wfsSettingFields)
}

// NewWCSSettingsResource returns the geoserver_wcs_settings resource.
func NewWCSSettingsResource() resource.Resource {
	return newServiceSettingsResource(geoserver.ServiceWCS, "WCS", wcsSettingFields)
}

func newServiceSettingsResource(svc geoserver.Service, label string, extra []settingField) *serviceSettingsResource {
	fields := make([]settingField, 0, len(commonSettingFields)+len(extra))
	fields = append(fields, commonSettingFields...)
	fields = append(fields, extra...)
	return &serviceSettingsResource{service: svc, label: label, fields: fields}
}

func (r *serviceSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + string(r.service) + "_settings"
}

func (r *serviceSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Description: "`global` for the global settings, `workspaces/<workspace>` for a workspace's own settings.",
			Computed:    true,
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
		"workspace": schema.StringAttribute{
			Description: "Workspace whose own " + r.label + " settings are managed. Omit it to manage the global settings. " +
				"Changing it replaces the resource.",
			Optional: true,
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.RequiresReplace(),
			},
			Validators: []validator.String{
				stringvalidator.RegexMatches(workspaceNameRegexp,
					"must start with a letter or underscore and contain only letters, digits, '_', '-' and '.'"),
			},
		},
	}
	for _, f := range r.fields {
		switch f.kind {
		case settingString:
			attrs[f.attr] = schema.StringAttribute{
				Description: f.desc, Optional: true, Computed: true, Validators: f.stringValidators,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			}
		case settingBool:
			attrs[f.attr] = schema.BoolAttribute{
				Description: f.desc, Optional: true, Computed: true,
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			}
		case settingInt:
			attrs[f.attr] = schema.Int64Attribute{
				Description: f.desc, Optional: true, Computed: true, Validators: f.intValidators,
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			}
		case settingStringList:
			attrs[f.attr] = schema.ListAttribute{
				Description: f.desc, ElementType: types.StringType, Optional: true, Computed: true,
				Validators:    f.listValidators,
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			}
		}
	}
	resp.Schema = schema.Schema{
		Description: "Settings of the GeoServer " + r.label + " service, either global or for one workspace. " +
			"Only the attributes set in the configuration are managed; the rest keep the value GeoServer has." +
			"\n\nThe global settings always exist: creating the resource adopts them and destroying it only " +
			"removes it from the state, leaving GeoServer as it is. Workspace settings are created from a copy " +
			"of the global ones, and destroying the resource deletes them, so the workspace falls back to the " +
			"global settings.",
		Attributes: attrs,
	}
}

func (r *serviceSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *serviceSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ws := r.workspaceOf(ctx, req.Plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	current, err := r.client.GetServiceSettings(ctx, r.service, ws)
	if ws != "" && geoserver.IsNotFound(err) {
		// Igual que la interfaz web: los ajustes propios de un workspace
		// empiezan como una copia de los globales.
		current, err = r.client.GetServiceSettings(ctx, r.service, "")
		if err == nil {
			delete(current, "id")
			current["workspace"] = map[string]any{"name": ws}
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.label+" settings", err.Error())
		return
	}
	r.write(ctx, ws, current, req.Config, &resp.State, &resp.Diagnostics)
}

func (r *serviceSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	ws := r.workspaceOf(ctx, req.State, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.client.GetServiceSettings(ctx, r.service, ws)
	if ws != "" && geoserver.IsNotFound(err) {
		// Borrados fuera de Terraform (o el workspace ya no existe).
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.label+" settings", err.Error())
		return
	}
	r.setState(ctx, ws, s, &resp.State, &resp.Diagnostics)
}

func (r *serviceSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	ws := r.workspaceOf(ctx, req.Plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.client.GetServiceSettings(ctx, r.service, ws)
	if err != nil {
		resp.Diagnostics.AddError("Error reading "+r.label+" settings", err.Error())
		return
	}
	r.write(ctx, ws, current, req.Config, &resp.State, &resp.Diagnostics)
}

func (r *serviceSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	ws := r.workspaceOf(ctx, req.State, &resp.Diagnostics)
	if resp.Diagnostics.HasError() || ws == "" {
		// Los ajustes globales no se pueden borrar: solo se olvidan.
		return
	}
	err := r.client.DeleteServiceSettings(ctx, r.service, ws)
	if err != nil && !geoserver.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting "+r.label+" settings", err.Error())
	}
}

func (r *serviceSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	ws, err := parseServiceSettingsID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	if ws == "" {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace"), types.StringNull())...)
	} else {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("workspace"), ws)...)
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), serviceSettingsID(ws))...)
}

// parseServiceSettingsID acepta "global", "workspaces/<ws>" o, por comodidad,
// el nombre del workspace a secas.
func parseServiceSettingsID(id string) (string, error) {
	switch {
	case id == globalSettingsID:
		return "", nil
	case strings.HasPrefix(id, workspaceSettingsIDPrefix):
		id = strings.TrimPrefix(id, workspaceSettingsIDPrefix)
	}
	if !workspaceNameRegexp.MatchString(id) {
		return "", fmt.Errorf("expected \"global\" or \"workspaces/<workspace>\", got %q", id)
	}
	return id, nil
}

func serviceSettingsID(ws string) string {
	if ws == "" {
		return globalSettingsID
	}
	return workspaceSettingsIDPrefix + ws
}

// attrGetter is satisfied by tfsdk.Plan, tfsdk.State and tfsdk.Config.
type attrGetter interface {
	GetAttribute(ctx context.Context, p path.Path, target any) diag.Diagnostics
}

func (r *serviceSettingsResource) workspaceOf(ctx context.Context, src attrGetter, diags *diag.Diagnostics) string {
	var ws types.String
	diags.Append(src.GetAttribute(ctx, path.Root("workspace"), &ws)...)
	return ws.ValueString()
}

// write aplica sobre doc los atributos presentes en la configuración, lo
// guarda y deja en el estado lo que GeoServer tiene después de escribir.
func (r *serviceSettingsResource) write(ctx context.Context, ws string, doc geoserver.ServiceSettings,
	cfg tfsdk.Config, state *tfsdk.State, diags *diag.Diagnostics) {
	r.applyConfig(ctx, cfg, doc, diags)
	if diags.HasError() {
		return
	}
	if err := r.client.PutServiceSettings(ctx, r.service, ws, doc); err != nil {
		diags.AddError("Error saving "+r.label+" settings", err.Error())
		return
	}
	saved, err := r.client.GetServiceSettings(ctx, r.service, ws)
	if err != nil {
		diags.AddError("Error reading "+r.label+" settings after write", err.Error())
		return
	}
	r.setState(ctx, ws, saved, state, diags)
}

// applyConfig copia a doc cada atributo con valor en la configuración.
func (r *serviceSettingsResource) applyConfig(ctx context.Context, cfg tfsdk.Config, doc geoserver.ServiceSettings, diags *diag.Diagnostics) {
	for _, f := range r.fields {
		p := path.Root(f.attr)
		switch f.kind {
		case settingString:
			var v types.String
			diags.Append(cfg.GetAttribute(ctx, p, &v)...)
			if !v.IsNull() && !v.IsUnknown() {
				doc[f.key] = v.ValueString()
			}
		case settingBool:
			var v types.Bool
			diags.Append(cfg.GetAttribute(ctx, p, &v)...)
			if !v.IsNull() && !v.IsUnknown() {
				doc[f.key] = v.ValueBool()
			}
		case settingInt:
			var v types.Int64
			diags.Append(cfg.GetAttribute(ctx, p, &v)...)
			if !v.IsNull() && !v.IsUnknown() {
				doc[f.key] = v.ValueInt64()
			}
		case settingStringList:
			var v types.List
			diags.Append(cfg.GetAttribute(ctx, p, &v)...)
			if v.IsNull() || v.IsUnknown() {
				continue
			}
			var items []string
			diags.Append(v.ElementsAs(ctx, &items, false)...)
			if items == nil {
				items = []string{}
			}
			doc[f.key] = map[string]any{"string": items}
		}
	}
}

// setState guarda en state el id, el workspace y todos los atributos leídos de doc.
func (r *serviceSettingsResource) setState(ctx context.Context, ws string, doc geoserver.ServiceSettings,
	state *tfsdk.State, diags *diag.Diagnostics) {
	diags.Append(state.SetAttribute(ctx, path.Root("id"), serviceSettingsID(ws))...)
	if ws == "" {
		diags.Append(state.SetAttribute(ctx, path.Root("workspace"), types.StringNull())...)
	} else {
		diags.Append(state.SetAttribute(ctx, path.Root("workspace"), ws)...)
	}
	for _, f := range r.fields {
		p := path.Root(f.attr)
		switch f.kind {
		case settingString:
			diags.Append(state.SetAttribute(ctx, p, settingStringValue(doc[f.key]))...)
		case settingBool:
			diags.Append(state.SetAttribute(ctx, p, settingBoolValue(doc[f.key]))...)
		case settingInt:
			diags.Append(state.SetAttribute(ctx, p, settingIntValue(doc[f.key]))...)
		case settingStringList:
			items := settingStringListValue(doc[f.key])
			elems := make([]attr.Value, len(items))
			for i, s := range items {
				elems[i] = types.StringValue(s)
			}
			diags.Append(state.SetAttribute(ctx, p, types.ListValueMust(types.StringType, elems))...)
		}
	}
}

// Conversión desde el JSON de GeoServer. Una clave ausente equivale al valor
// cero: GeoServer omite las cadenas vacías, las listas vacías y algunos
// valores por defecto.

func settingStringValue(v any) string {
	s, _ := v.(string)
	return s
}

func settingBoolValue(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return t == "true"
	}
	return false
}

func settingIntValue(v any) int64 {
	switch t := v.(type) {
	case float64:
		return int64(t)
	case int64:
		return t
	case int:
		return int64(t)
	}
	return 0
}

// settingStringListValue lee una lista con el formato de XStream:
// {"string": ["a", "b"]}, {"string": "a"} si solo tiene un elemento, y
// ausente o "" si está vacía.
func settingStringListValue(v any) []string {
	m, ok := v.(map[string]any)
	if !ok {
		return []string{}
	}
	switch t := m["string"].(type) {
	case string:
		return []string{t}
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return []string{}
}
