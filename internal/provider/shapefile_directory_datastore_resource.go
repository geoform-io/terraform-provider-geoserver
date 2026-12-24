package provider

import (
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/geoform-io/terraform-provider-geoserver/internal/geoserver"
)

const paramURL = "url"

// notShapefileRegexp rechaza las URLs vacías y las que apuntan a un .shp suelto.
var notShapefileRegexp = regexp.MustCompile(`(?i)([^p]|[^h]p|[^s]hp|[^.]shp)$`)

var _ resource.ResourceWithImportState = (*dataStoreResource[shapefileDirectoryModel, *shapefileDirectoryModel])(nil)

type shapefileDirectoryModel struct {
	dataStoreBase
	Directory types.String `tfsdk:"directory"`
}

// NewShapefileDirectoryDataStoreResource returns the geoserver_shapefile_directory_datastore resource.
func NewShapefileDirectoryDataStoreResource() resource.Resource {
	return &dataStoreResource[shapefileDirectoryModel, *shapefileDirectoryModel]{kind: dataStoreKind{
		suffix: "shapefile_directory_datastore",
		label:  "shapefile directory data store",
		description: "A GeoServer data store backed by a directory of shapefiles. Each `.shp` file is a table named " +
			"after the file, without extension.",
		apiType: geoserver.DataStoreTypeShapefileDirectory,
		attributes: map[string]schema.Attribute{
			"directory": schema.StringAttribute{
				Description: "GeoServer URL of the directory, as seen by the GeoServer server (not by Terraform), " +
					"e.g. `file:/data/shapes` or `file:data/shapes` (relative to the data directory).",
				Required: true,
				Validators: []validator.String{stringvalidator.RegexMatches(notShapefileRegexp,
					"must be a directory; use geoserver_shapefile_datastore for a single .shp file")},
			},
		},
		// Un directorio creado con el tipo "Shapefile" (la CLI, o la API) también vale.
		matches: func(ds *geoserver.DataStore) bool {
			url := ds.ConnectionParameters[paramURL]
			switch ds.Type {
			case geoserver.DataStoreTypeShapefileDirectory:
				return url != ""
			case geoserver.DataStoreTypeShapefile:
				return url != "" && !strings.HasSuffix(strings.ToLower(url), ".shp")
			}
			return false
		},
	}}
}

func (m *shapefileDirectoryModel) setParams(p geoserver.ConnectionParameters) {
	p[paramURL] = m.Directory.ValueString()
}

func (m *shapefileDirectoryModel) fromParams(p geoserver.ConnectionParameters) diag.Diagnostics {
	m.Directory = types.StringValue(p[paramURL])
	return nil
}
