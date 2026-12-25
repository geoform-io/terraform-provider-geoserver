package provider

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

// dataSourceClient aporta a cada data source el cliente configurado en el provider.
type dataSourceClient struct {
	client *geoserver.Client
}

func (d *dataSourceClient) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*geoserver.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data",
			fmt.Sprintf("Expected *geoserver.Client, got %T. This is a bug in the provider.", req.ProviderData))
		return
	}
	d.client = client
}

// requireWorkspace comprueba que el workspace existe: GeoServer responde a
// algunos listados con una lista vacía en lugar de un 404, y una errata en el
// nombre pasaría por un workspace sin contenido.
func (d *dataSourceClient) requireWorkspace(ctx context.Context, name string, diags *diag.Diagnostics) bool {
	if _, err := d.client.GetWorkspace(ctx, name); err != nil {
		addReadError(diags, "workspace", name, err)
		return false
	}
	return true
}

// addReadError explica por qué no se pudo leer un objeto. A diferencia de un
// recurso, un data source que no existe es un error.
func addReadError(diags *diag.Diagnostics, kind, id string, err error) {
	if geoserver.IsNotFound(err) {
		diags.AddError("GeoServer "+kind+" not found",
			fmt.Sprintf("There is no %s %q, or the configured user cannot see it. "+
				"Data sources only read objects that already exist.", kind, id))
		return
	}
	diags.AddError("Error reading "+kind, err.Error())
}

// lookupAttr es un argumento obligatorio que identifica el objeto a leer. No
// exige el formato de los recursos: el objeto pudo crearse por otras vías.
func lookupAttr(description string) schema.StringAttribute {
	return schema.StringAttribute{Description: description, Required: true, Validators: lookupValidators()}
}

// optionalWorkspaceAttr es el workspace de objetos que también pueden ser globales.
func optionalWorkspaceAttr(description string) schema.StringAttribute {
	return schema.StringAttribute{Description: description, Optional: true, Validators: lookupValidators()}
}

func lookupValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(noSlashRegexp, "must be non-empty and not contain '/'")}
}

func computedString(description string) schema.StringAttribute {
	return schema.StringAttribute{Description: description, Computed: true}
}

func computedBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{Description: description, Computed: true}
}

func computedStrings(description string) schema.ListAttribute {
	return schema.ListAttribute{Description: description, Computed: true, ElementType: types.StringType}
}

// stringOrNull representa como null los textos que GeoServer no devuelve.
func stringOrNull(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

// scopedID es "<workspace>/<name>", o solo el nombre en los objetos globales.
func scopedID(workspace, name string) string {
	if workspace == "" {
		return name
	}
	return workspace + "/" + name
}

// sortedNames ordena un listado, porque GeoServer no garantiza el orden.
func sortedNames(names []string) []string {
	out := append([]string{}, names...)
	slices.Sort(out)
	return out
}
