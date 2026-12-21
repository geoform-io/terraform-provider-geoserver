package sld

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const head10 = `<?xml version="1.0" encoding="UTF-8"?>
<StyledLayerDescriptor version="1.0.0" xmlns="http://www.opengis.net/sld"
  xmlns:ogc="http://www.opengis.net/ogc" xmlns:xlink="http://www.w3.org/1999/xlink">
`

// wrap envuelve un cuerpo de Rule en un SLD 1.0.0 completo.
func wrap(rule string) string {
	return head10 + `<NamedLayer><Name>l</Name><UserStyle><FeatureTypeStyle>` + rule +
		`</FeatureTypeStyle></UserStyle></NamedLayer></StyledLayerDescriptor>`
}

const point = `<PointSymbolizer><Graphic><Mark><WellKnownName>circle</WellKnownName>
<Fill><CssParameter name="fill">#ff0000</CssParameter></Fill></Mark><Size>8</Size></Graphic></PointSymbolizer>`

func has(issues []Issue, sev Severity, sub string) bool {
	for _, i := range issues {
		if i.Severity == sev && strings.Contains(i.Message, sub) {
			return true
		}
	}
	return false
}

func TestLint_Valid(t *testing.T) {
	docs := map[string]string{
		"point": wrap(`<Rule>` + point + `</Rule>`),
		"filter": wrap(`<Rule><Name>a</Name><ogc:Filter><ogc:And>
<ogc:PropertyIsEqualTo><ogc:PropertyName>t</ogc:PropertyName><ogc:Literal>x</ogc:Literal></ogc:PropertyIsEqualTo>
<ogc:PropertyIsLike wildCard="*" singleChar="?" escape="\"><ogc:PropertyName>n</ogc:PropertyName><ogc:Literal>a*</ogc:Literal></ogc:PropertyIsLike>
</ogc:And></ogc:Filter><MinScaleDenominator>100</MinScaleDenominator><MaxScaleDenominator>1000</MaxScaleDenominator>` + point + `</Rule>`),
		"text": wrap(`<Rule><TextSymbolizer><Label><ogc:PropertyName>n</ogc:PropertyName></Label>
<Font><CssParameter name="font-size">12</CssParameter></Font><Fill><CssParameter name="fill">#000</CssParameter></Fill></TextSymbolizer></Rule>`),
		"line": wrap(`<Rule><LineSymbolizer><Stroke><CssParameter name="stroke">#0000ff</CssParameter>
<CssParameter name="stroke-width">2</CssParameter><CssParameter name="stroke-dasharray">5 2</CssParameter></Stroke></LineSymbolizer></Rule>`),
		"raster": wrap(`<Rule><RasterSymbolizer><Opacity>0.8</Opacity><ColorMap type="ramp">
<ColorMapEntry color="#000000" quantity="0"/><ColorMapEntry color="#ffffff" quantity="100" opacity="0.5"/></ColorMap></RasterSymbolizer></Rule>`),
		"extgraphic": wrap(`<Rule><PointSymbolizer><Graphic><ExternalGraphic><OnlineResource xlink:type="simple" xlink:href="a.png"/>
<Format>image/png</Format></ExternalGraphic></Graphic></PointSymbolizer></Rule>`),
	}
	for name, doc := range docs {
		if is := Lint([]byte(doc)); len(is) != 0 {
			t.Errorf("%s: se esperaba sin problemas, hay %v", name, is)
		}
	}
}

func TestLint_Invalid(t *testing.T) {
	cases := []struct {
		name string
		doc  string
		sev  Severity
		want string
	}{
		{"malformado", head10 + `<NamedLayer>`, Error, "XML mal formado"},
		{"vacio", "", Error, "documento vacío"},
		{"doctype", `<!DOCTYPE x [<!ENTITY e SYSTEM "file:///etc/passwd">]>` + wrap(`<Rule>`+point+`</Rule>`), Error, "DOCTYPE"},
		{"raiz", `<Foo xmlns="http://www.opengis.net/sld"/>`, Error, "elemento raíz"},
		{"sin ns", `<StyledLayerDescriptor version="1.0.0"><NamedLayer/></StyledLayerDescriptor>`, Error, "espacio de nombres"},
		{"version", strings.Replace(wrap(`<Rule>`+point+`</Rule>`), `1.0.0`, `2.0`, 1), Error, "no soportada"},
		{"sin capas", head10 + `</StyledLayerDescriptor>`, Error, "ningún NamedLayer"},
		{"hijo mal", wrap(`<Rule><PointSymbolzer/></Rule>`), Error, `¿quisiste decir "PointSymbolizer"?`},
		{"filter sin ogc", wrap(`<Rule><Filter><PropertyIsEqualTo/></Filter>` + point + `</Rule>`), Error, "OGC"},
		{"arity", wrap(`<Rule><ogc:Filter><ogc:PropertyIsEqualTo><ogc:Literal>1</ogc:Literal></ogc:PropertyIsEqualTo></ogc:Filter>` + point + `</Rule>`), Error, "necesita 2 operando"},
		{"like", wrap(`<Rule><ogc:Filter><ogc:PropertyIsLike><ogc:PropertyName>a</ogc:PropertyName><ogc:Literal>b</ogc:Literal></ogc:PropertyIsLike></ogc:Filter>` + point + `</Rule>`), Error, "wildCard"},
		{"and", wrap(`<Rule><ogc:Filter><ogc:And><ogc:PropertyIsNull><ogc:PropertyName>a</ogc:PropertyName></ogc:PropertyIsNull></ogc:And></ogc:Filter>` + point + `</Rule>`), Error, "al menos 2"},
		{"color", wrap(`<Rule><PolygonSymbolizer><Fill><CssParameter name="fill">red</CssParameter></Fill></PolygonSymbolizer></Rule>`), Error, "color"},
		{"opacity", wrap(`<Rule><PolygonSymbolizer><Fill><CssParameter name="fill-opacity">1.5</CssParameter></Fill></PolygonSymbolizer></Rule>`), Error, "entre 0 y 1"},
		{"param", wrap(`<Rule><LineSymbolizer><Stroke><CssParameter name="stroke-widht">2</CssParameter></Stroke></LineSymbolizer></Rule>`), Error, `¿quisiste decir "stroke-width"?`},
		{"sin name", wrap(`<Rule><LineSymbolizer><Stroke><CssParameter>2</CssParameter></Stroke></LineSymbolizer></Rule>`), Error, "sin atributo name"},
		{"escala", wrap(`<Rule><MinScaleDenominator>10</MinScaleDenominator><MaxScaleDenominator>5</MaxScaleDenominator>` + point + `</Rule>`), Error, "MinScaleDenominator"},
		{"filter+else", wrap(`<Rule><ogc:Filter><ogc:PropertyIsNull><ogc:PropertyName>a</ogc:PropertyName></ogc:PropertyIsNull></ogc:Filter><ElseFilter/>` + point + `</Rule>`), Error, "ElseFilter"},
		{"sin rule", wrap(``), Error, "sin ninguna Rule"},
		{"sin simbolizador", wrap(`<Rule/>`), Warning, "sin simbolizador"},
		{"wkn", wrap(`<Rule><PointSymbolizer><Graphic><Mark><WellKnownName>circel</WellKnownName></Mark></Graphic></PointSymbolizer></Rule>`), Warning, `¿quisiste decir "circle"?`},
		{"extgraphic", wrap(`<Rule><PointSymbolizer><Graphic><ExternalGraphic><OnlineResource/></ExternalGraphic></Graphic></PointSymbolizer></Rule>`), Error, "xlink:href"},
		{"colormap", wrap(`<Rule><RasterSymbolizer><ColorMap><ColorMapEntry color="x"/></ColorMap></RasterSymbolizer></Rule>`), Error, "quantity"},
		{"se en 1.0", wrap(`<se:Rule xmlns:se="http://www.opengis.net/se">` + point + `</se:Rule>`), Error, "SE"},
		{"texto sin label", wrap(`<Rule><TextSymbolizer/></Rule>`), Warning, "sin Label"},
		{"vendoroption", wrap(`<Rule>` + point + `<VendorOption/></Rule>`), Error, "VendorOption sin atributo name"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			is := Lint([]byte(c.doc))
			if !has(is, c.sev, c.want) {
				t.Fatalf("se esperaba %s con %q, hay %v", c.sev, c.want, is)
			}
		})
	}
}

func TestLint_Line(t *testing.T) {
	doc := head10 + "<NamedLayer><Name>l</Name><UserStyle><FeatureTypeStyle>\n<Rule>\n<LineSymbolizer><Stroke>\n<CssParameter name=\"stroke\">rojo</CssParameter>\n</Stroke></LineSymbolizer></Rule></FeatureTypeStyle></UserStyle></NamedLayer></StyledLayerDescriptor>"
	is := Lint([]byte(doc))
	if len(is) != 1 || is[0].Line != 7 || !strings.Contains(is[0].Path, "Rule/LineSymbolizer/Stroke/CssParameter") {
		t.Fatalf("línea/ruta inesperadas: %+v", is)
	}
	bad := Lint([]byte("<a>\n<b>\n</a>"))
	if len(bad) != 1 || bad[0].Line != 3 {
		t.Fatalf("línea del error XML: %+v", bad)
	}
}

func TestLint_SLD11(t *testing.T) {
	doc := `<?xml version="1.0"?>
<StyledLayerDescriptor version="1.1.0" xmlns="http://www.opengis.net/sld" xmlns:se="http://www.opengis.net/se"
 xmlns:ogc="http://www.opengis.net/ogc"><NamedLayer><se:Name>l</se:Name><UserStyle><se:FeatureTypeStyle><se:Rule>
<se:PolygonSymbolizer><se:Fill><se:SvgParameter name="fill">#00ff00</se:SvgParameter></se:Fill></se:PolygonSymbolizer>
</se:Rule></se:FeatureTypeStyle></UserStyle></NamedLayer></StyledLayerDescriptor>`
	if is := Lint([]byte(doc)); len(is) != 0 {
		t.Fatalf("SLD 1.1.0 válido con problemas: %v", is)
	}
	bad := strings.ReplaceAll(strings.ReplaceAll(doc, "se:Rule", "Rule"), "se:FeatureTypeStyle", "FeatureTypeStyle")
	if is := Lint([]byte(bad)); !has(is, Error, "SE") {
		t.Fatalf("faltaba error de espacio de nombres: %v", is)
	}
}

func TestLint_Latin1(t *testing.T) {
	doc := "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?>" + wrap(`<Rule><Title>Ca\xf1o</Title>`+point+`</Rule>`)
	doc = strings.Replace(doc, `\xf1`, "\xf1", 1)
	if is := Lint([]byte(doc)); len(is) != 0 {
		t.Fatalf("latin1: %v", is)
	}
}

// Los SLD del repositorio deben pasar el linter sin ningún problema.
func TestLint_RepoFixtures(t *testing.T) {
	for _, glob := range []string{"../../test/testdata/sld/*.sld", "../../examples/cli/styles/*.sld"} {
		files, _ := filepath.Glob(glob)
		if len(files) == 0 {
			t.Fatalf("sin ficheros para %s", glob)
		}
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if is := Lint(b); len(is) != 0 {
				t.Errorf("%s: %v", f, is)
			}
		}
	}
}
