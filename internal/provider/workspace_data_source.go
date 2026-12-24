package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
)

var (
	_ datasource.DataSourceWithConfigure = (*workspaceDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*workspacesDataSource)(nil)
)

type workspaceDataSource struct{ dataSourceClient }

// NewWorkspaceDataSource returns the geoserver_workspace data source.
func NewWorkspaceDataSource() datasource.DataSource { return &workspaceDataSource{} }

func (d *workspaceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workspace"
}

func (d *workspaceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads an existing workspace. Fails if it does not exist.",
		Attributes: map[string]schema.Attribute{
			"id":       computedString("Identifier of the workspace; equal to its name."),
			"name":     lookupAttr("Name of the workspace."),
			"isolated": computedBool("Whether the workspace is isolated: its layers are only visible through workspace-specific services."),
		},
	}
}

func (d *workspaceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m workspaceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ws, err := d.client.GetWorkspace(ctx, m.Name.ValueString())
	if err != nil {
		addReadError(&resp.Diagnostics, "workspace", m.Name.ValueString(), err)
		return
	}
	m.fromAPI(ws)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type workspacesDataSource struct{ dataSourceClient }

type workspacesDataModel struct {
	Names []string `tfsdk:"names"`
}

// NewWorkspacesDataSource returns the geoserver_workspaces data source.
func NewWorkspacesDataSource() datasource.DataSource { return &workspacesDataSource{} }

func (d *workspacesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workspaces"
}

func (d *workspacesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the workspaces of the GeoServer.",
		Attributes: map[string]schema.Attribute{
			"names": computedStrings("Workspace names, sorted alphabetically."),
		},
	}
}

func (d *workspacesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	names, err := d.client.ListWorkspaces(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error listing workspaces", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &workspacesDataModel{Names: sortedNames(names)})...)
}
