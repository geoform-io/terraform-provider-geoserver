package sld

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

func union(sets ...map[string]bool) map[string]bool {
	m := map[string]bool{}
	for _, s := range sets {
		for k := range s {
			m[k] = true
		}
	}
	return m
}

var (
	symbolizers = set("PointSymbolizer", "LineSymbolizer", "PolygonSymbolizer", "TextSymbolizer", "RasterSymbolizer")
	common      = set("Name", "Description", "Uom", "VendorOption")

	// children: elementos hijo permitidos de cada elemento (SLD 1.0 y 1.1 a la vez).
	// Un elemento ausente de la tabla no se comprueba.
	children = map[string]map[string]bool{
		"StyledLayerDescriptor": set("Name", "Title", "Abstract", "Description", "NamedLayer", "UserLayer"),
		"NamedLayer":            set("Name", "Description", "LayerFeatureConstraints", "NamedStyle", "UserStyle"),
		"UserLayer":             set("Name", "Description", "RemoteOWS", "LayerFeatureConstraints", "UserStyle"),
		"NamedStyle":            set("Name"),
		"UserStyle":             set("Name", "Title", "Abstract", "Description", "IsDefault", "FeatureTypeStyle", "CoverageStyle"),
		"FeatureTypeStyle": set("Name", "Title", "Abstract", "Description", "FeatureTypeName",
			"SemanticTypeIdentifier", "Rule", "Transformation", "VendorOption", "OnlineResource"),
		"Rule": union(set("Name", "Title", "Abstract", "Description", "LegendGraphic", "Filter", "ElseFilter",
			"MinScaleDenominator", "MaxScaleDenominator", "VendorOption"), symbolizers),
		"PointSymbolizer":   union(common, set("Geometry", "Graphic")),
		"LineSymbolizer":    union(common, set("Geometry", "Stroke", "PerpendicularOffset")),
		"PolygonSymbolizer": union(common, set("Geometry", "Fill", "Stroke", "Displacement", "PerpendicularOffset")),
		"TextSymbolizer":    union(common, set("Geometry", "Label", "Font", "LabelPlacement", "Halo", "Fill", "Graphic")),
		"RasterSymbolizer": union(common, set("Geometry", "Opacity", "ChannelSelection", "OverlapBehavior",
			"ColorMap", "ContrastEnhancement", "ShadedRelief", "ImageOutline")),
		"Stroke":          set("GraphicFill", "GraphicStroke", "CssParameter", "SvgParameter"),
		"Fill":            set("GraphicFill", "CssParameter", "SvgParameter"),
		"GraphicFill":     set("Graphic"),
		"GraphicStroke":   set("Graphic", "InitialGap", "Gap"),
		"LegendGraphic":   set("Graphic"),
		"Graphic":         set("ExternalGraphic", "Mark", "Opacity", "Size", "Rotation", "AnchorPoint", "Displacement"),
		"Mark":            set("WellKnownName", "Fill", "Stroke", "OnlineResource", "InlineContent", "Format", "MarkIndex"),
		"ExternalGraphic": set("OnlineResource", "InlineContent", "Format", "ColorReplacement"),
		"Font":            set("CssParameter", "SvgParameter"),
		"Halo":            set("Radius", "Fill"),
		"LabelPlacement":  set("PointPlacement", "LinePlacement"),
		"PointPlacement":  set("AnchorPoint", "Displacement", "Rotation"),
		"AnchorPoint":     set("AnchorPointX", "AnchorPointY"),
		"Displacement":    set("DisplacementX", "DisplacementY"),
		"LinePlacement":   set("PerpendicularOffset", "IsRepeated", "InitialGap", "Gap", "IsAligned", "GeneralizeLine"),
		"ColorMap":        set("ColorMapEntry", "Categorize", "Interpolate", "Recode"),
		"ImageOutline":    set("LineSymbolizer", "PolygonSymbolizer"),
		"ShadedRelief":    set("BrightnessOnly", "ReliefFactor"),
	}

	// exprOnly: elementos cuyo contenido es texto o una expresión OGC.
	exprOnly = set("Label", "Size", "Opacity", "Rotation", "Radius", "CssParameter", "SvgParameter",
		"PerpendicularOffset", "AnchorPointX", "AnchorPointY", "DisplacementX", "DisplacementY",
		"InitialGap", "Gap", "Geometry", "WellKnownName", "ReliefFactor", "GammaValue")

	// Elementos que viven en el espacio de nombres OGC (filtros y expresiones).
	comparison = set("PropertyIsEqualTo", "PropertyIsNotEqualTo", "PropertyIsLessThan", "PropertyIsGreaterThan",
		"PropertyIsLessThanOrEqualTo", "PropertyIsGreaterThanOrEqualTo")
	spatial = set("BBOX", "Equals", "Disjoint", "Intersects", "Touches", "Crosses", "Within", "Contains",
		"Overlaps", "Beyond", "DWithin")
	arithmetic = set("Add", "Sub", "Mul", "Div")
	ogcNames   = union(comparison, spatial, arithmetic, set("Filter", "And", "Or", "Not", "PropertyIsLike",
		"PropertyIsNull", "PropertyIsBetween", "PropertyName", "Literal", "Function", "FeatureId", "GmlObjectId",
		"LowerBoundary", "UpperBoundary"))

	validParams = map[string]map[string]bool{
		"Stroke": set("stroke", "stroke-opacity", "stroke-width", "stroke-linejoin", "stroke-linecap",
			"stroke-dasharray", "stroke-dashoffset"),
		"Fill": set("fill", "fill-opacity"),
		"Font": set("font-family", "font-style", "font-weight", "font-size"),
	}

	wellKnown = set("square", "circle", "triangle", "star", "cross", "x")
	colorRe   = regexp.MustCompile(`^(#[0-9a-fA-F]{3}|#[0-9a-fA-F]{6}|0[xX][0-9a-fA-F]{6})$`)
)

type linter struct {
	issues  []Issue
	version string
}

func (l *linter) add(sev Severity, n *node, format string, a ...any) {
	l.issues = append(l.issues, Issue{Severity: sev, Line: n.line, Path: n.path(), Message: fmt.Sprintf(format, a...)})
}

// Lint analiza un documento SLD y devuelve los problemas ordenados por línea.
func Lint(doc []byte) []Issue {
	root, issues := parseTree(doc)
	if root == nil {
		return issues
	}
	l := &linter{issues: issues}
	l.document(root)
	sort.SliceStable(l.issues, func(i, j int) bool { return l.issues[i].Line < l.issues[j].Line })
	return l.issues
}

func (l *linter) document(root *node) {
	if root.name.Local != "StyledLayerDescriptor" {
		l.add(Error, root, "el elemento raíz debe ser StyledLayerDescriptor, no <%s>%s", root.name.Local, hint(root.name.Local, []string{"StyledLayerDescriptor"}))
		return
	}
	if root.name.Space != nsSLD {
		l.add(Error, root, "StyledLayerDescriptor debe estar en el espacio de nombres %s (falta xmlns=\"%s\")", nsSLD, nsSLD)
	}
	switch v, _ := root.attr("version"); v {
	case "1.0.0", "1.1.0":
		l.version = v
	case "":
		l.add(Warning, root, "falta el atributo version (1.0.0 o 1.1.0)")
		l.version = "1.0.0"
	default:
		l.add(Error, root, "version %q no soportada; usa 1.0.0 o 1.1.0", v)
		l.version = "1.0.0"
	}
	if len(root.childrenNamed("NamedLayer"))+len(root.childrenNamed("UserLayer")) == 0 {
		l.add(Error, root, "el SLD no contiene ningún NamedLayer ni UserLayer")
	}
	l.walk(root)
}

func (l *linter) walk(n *node) {
	l.namespace(n)
	l.structure(n)
	switch n.name.Local {
	case "NamedLayer":
		if n.child("Name") == nil {
			l.add(Warning, n, "NamedLayer sin Name")
		}
	case "UserStyle":
		if len(n.childrenNamed("FeatureTypeStyle"))+len(n.childrenNamed("CoverageStyle")) == 0 {
			l.add(Error, n, "UserStyle sin FeatureTypeStyle")
		}
	case "FeatureTypeStyle":
		l.featureTypeStyle(n)
	case "Rule":
		l.rule(n)
	case "PointSymbolizer":
		if n.child("Graphic") == nil {
			l.add(Warning, n, "PointSymbolizer sin Graphic: GeoServer dibujará un cuadrado gris por defecto")
		}
	case "PolygonSymbolizer":
		if n.child("Fill") == nil && n.child("Stroke") == nil {
			l.add(Warning, n, "PolygonSymbolizer sin Fill ni Stroke: no dibuja nada")
		}
	case "TextSymbolizer":
		if n.child("Label") == nil {
			l.add(Warning, n, "TextSymbolizer sin Label: no dibuja ningún texto")
		}
	case "Stroke", "Fill", "Font":
		l.params(n)
	case "Mark":
		l.mark(n)
	case "ExternalGraphic":
		l.externalGraphic(n)
	case "OnlineResource":
		if h := hrefOf(n); h == "" {
			l.add(Error, n, "OnlineResource sin atributo xlink:href (declara xmlns:xlink=\"%s\")", nsXLink)
		}
	case "Opacity", "ReliefFactor":
		l.number(n, 0, 1)
	case "Size", "Radius":
		l.number(n, 0, -1)
	case "MinScaleDenominator", "MaxScaleDenominator":
		l.number(n, 0, -1)
	case "ColorMap":
		l.colorMap(n)
	case "ColorMapEntry":
		l.colorMapEntry(n)
	case "VendorOption":
		if _, ok := n.attr("name"); !ok {
			l.add(Error, n, "VendorOption sin atributo name")
		}
	case "Filter":
		l.filter(n)
	}
	for _, c := range n.children {
		l.walk(c)
	}
}

func hrefOf(n *node) string {
	for _, a := range n.attrs {
		if a.Name.Local == "href" {
			return a.Value
		}
	}
	return ""
}

// namespace comprueba que cada elemento esté en el espacio de nombres que le corresponde.
func (l *linter) namespace(n *node) {
	if n.parent == nil {
		return
	}
	name, ns := n.name.Local, n.name.Space
	switch {
	case ogcNames[name] && !(name == "Function" && ns == nsSLD):
		if ns != nsOGC && ns != nsFES {
			where := "sin espacio de nombres"
			if ns != "" {
				where = "en " + ns
			}
			l.add(Error, n, "<%s> es un elemento de filtro/expresión y debe estar en el espacio de nombres OGC %s (está %s; ¿falta xmlns:ogc y el prefijo ogc:?)", name, nsOGC, where)
		}
	case ns == nsGML || ns == nsGML32 || ns == nsXLink || ns == nsOGC || ns == nsFES:
		// Geometrías GML y elementos OGC desconocidos se tratan en structure.
	case ns == nsSE && l.version == "1.0.0":
		l.add(Error, n, "<%s> está en el espacio de nombres SE, que es de SLD 1.1.0; con version=\"1.0.0\" usa %s", name, nsSLD)
	case ns == "":
		l.add(Error, n, "<%s> sin espacio de nombres; debe estar en %s (falta xmlns=\"%s\" en la raíz)", name, nsSLD, nsSLD)
	case ns != nsSLD && ns != nsSE:
		l.add(Warning, n, "<%s> en un espacio de nombres desconocido (%s)", name, ns)
	case l.version == "1.1.0" && ns == nsSLD && (symbolizers[name] || name == "FeatureTypeStyle" || name == "Rule"):
		l.add(Error, n, "en SLD 1.1.0 <%s> debe estar en el espacio de nombres SE %s", name, nsSE)
	}
}

// structure comprueba que los hijos de n estén permitidos.
func (l *linter) structure(n *node) {
	allowed, known := children[n.name.Local]
	if exprOnly[n.name.Local] {
		for _, c := range n.children {
			if !ogcNames[c.name.Local] && c.name.Space != nsOGC && c.name.Space != nsFES {
				l.add(Error, c, "<%s> no es una expresión válida dentro de <%s>", c.name.Local, n.name.Local)
			}
		}
		return
	}
	if !known || !(n.name.Space == nsSLD || n.name.Space == nsSE) {
		return
	}
	for _, c := range n.children {
		if allowed[c.name.Local] {
			continue
		}
		cands := make([]string, 0, len(allowed))
		for k := range allowed {
			cands = append(cands, k)
		}
		l.add(Error, c, "<%s> no está permitido dentro de <%s>%s", c.name.Local, n.name.Local, hint(c.name.Local, cands))
	}
}

func (l *linter) featureTypeStyle(n *node) {
	if len(n.childrenNamed("Rule")) == 0 && n.child("Transformation") == nil {
		l.add(Error, n, "FeatureTypeStyle sin ninguna Rule")
	}
}

func (l *linter) rule(n *node) {
	hasSym := false
	for _, c := range n.children {
		if symbolizers[c.name.Local] {
			hasSym = true
		}
	}
	if !hasSym {
		l.add(Warning, n, "Rule sin simbolizador: no dibuja nada")
	}
	if n.child("Filter") != nil && n.child("ElseFilter") != nil {
		l.add(Error, n, "Rule con Filter y ElseFilter a la vez")
	}
	minN, maxN := n.child("MinScaleDenominator"), n.child("MaxScaleDenominator")
	if minN != nil && maxN != nil {
		a, e1 := strconv.ParseFloat(minN.text, 64)
		b, e2 := strconv.ParseFloat(maxN.text, 64)
		if e1 == nil && e2 == nil && a >= b {
			l.add(Error, maxN, "MinScaleDenominator (%v) debe ser menor que MaxScaleDenominator (%v)", a, b)
		}
	}
	if p := n.parent; p != nil {
		if nm := n.child("Name"); nm != nil && nm.text != "" {
			for _, r := range p.childrenNamed("Rule") {
				if r != n && r.child("Name") != nil && r.child("Name").text == nm.text && r.line < n.line {
					l.add(Warning, nm, "nombre de Rule duplicado %q", nm.text)
					break
				}
			}
		}
	}
}

func (l *linter) params(n *node) {
	valid := validParams[n.name.Local]
	seen := map[string]bool{}
	for _, c := range n.children {
		if c.name.Local != "CssParameter" && c.name.Local != "SvgParameter" {
			continue
		}
		if c.name.Local == "SvgParameter" && l.version == "1.0.0" {
			l.add(Warning, c, "SvgParameter es de SLD 1.1.0; en 1.0.0 usa CssParameter")
		}
		name, ok := c.attr("name")
		if !ok || name == "" {
			l.add(Error, c, "%s sin atributo name", c.name.Local)
			continue
		}
		if !valid[name] {
			l.add(Error, c, "parámetro %q no válido en <%s>%s", name, n.name.Local, hint(name, keys(valid)))
			continue
		}
		if seen[name] {
			l.add(Warning, c, "parámetro %q repetido en <%s>", name, n.name.Local)
		}
		seen[name] = true
		if len(c.children) > 0 {
			continue // expresión OGC: no se evalúa
		}
		l.paramValue(c, name)
	}
}

func (l *linter) paramValue(c *node, name string) {
	v := c.text
	bad := func(format string, a ...any) { l.add(Error, c, format, a...) }
	switch name {
	case "fill", "stroke":
		if !colorRe.MatchString(v) {
			bad("color %q no válido en %q: usa #RRGGBB (o #RGB)", v, name)
		}
	case "fill-opacity", "stroke-opacity":
		if f, err := strconv.ParseFloat(v, 64); err != nil || f < 0 || f > 1 {
			bad("%s %q debe ser un número entre 0 y 1", name, v)
		}
	case "stroke-width", "stroke-dashoffset", "font-size":
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			bad("%s %q no es un número", name, v)
		} else if name != "stroke-dashoffset" && (f < 0 || name == "font-size" && f == 0) {
			bad("%s %q debe ser positivo", name, v)
		}
	case "stroke-dasharray":
		for _, f := range strings.Fields(v) {
			if x, err := strconv.ParseFloat(f, 64); err != nil || x < 0 {
				bad("stroke-dasharray %q debe ser una lista de números separados por espacios", v)
				break
			}
		}
	case "stroke-linejoin":
		if v != "mitre" && v != "round" && v != "bevel" {
			bad("stroke-linejoin %q debe ser mitre, round o bevel", v)
		}
	case "stroke-linecap":
		if v != "butt" && v != "round" && v != "square" {
			bad("stroke-linecap %q debe ser butt, round o square", v)
		}
	case "font-style":
		if v != "normal" && v != "italic" && v != "oblique" {
			bad("font-style %q debe ser normal, italic u oblique", v)
		}
	case "font-weight":
		if v != "normal" && v != "bold" {
			bad("font-weight %q debe ser normal o bold", v)
		}
	}
}

func (l *linter) mark(n *node) {
	w := n.child("WellKnownName")
	if w == nil || len(w.children) > 0 {
		return
	}
	v := w.text
	if wellKnown[v] || strings.Contains(v, "://") {
		return
	}
	l.add(Warning, w, "WellKnownName %q no es estándar (square, circle, triangle, star, cross, x o un prefijo shape://, ttf://, extshape://)%s", v, hint(v, keys(wellKnown)))
}

func (l *linter) externalGraphic(n *node) {
	if n.child("OnlineResource") == nil && n.child("InlineContent") == nil {
		l.add(Error, n, "ExternalGraphic necesita OnlineResource o InlineContent")
	}
	if n.child("Format") == nil {
		l.add(Error, n, "ExternalGraphic sin Format (p. ej. image/png)")
	}
}

// number comprueba un valor numérico; max < 0 significa sin tope superior.
func (l *linter) number(n *node, min, max float64) {
	if len(n.children) > 0 || n.text == "" {
		return
	}
	f, err := strconv.ParseFloat(n.text, 64)
	if err != nil {
		l.add(Error, n, "<%s> %q no es un número", n.name.Local, n.text)
		return
	}
	if f < min || max >= 0 && f > max {
		if max >= 0 {
			l.add(Error, n, "<%s> %v fuera de rango [%v, %v]", n.name.Local, f, min, max)
		} else {
			l.add(Error, n, "<%s> %v no puede ser negativo", n.name.Local, f)
		}
	}
}

func (l *linter) colorMap(n *node) {
	if t, ok := n.attr("type"); ok && t != "ramp" && t != "intervals" && t != "values" {
		l.add(Error, n, "ColorMap type %q debe ser ramp, intervals o values", t)
	}
}

func (l *linter) colorMapEntry(n *node) {
	c, ok := n.attr("color")
	if !ok {
		l.add(Error, n, "ColorMapEntry sin atributo color")
	} else if !colorRe.MatchString(c) {
		l.add(Error, n, "color %q no válido: usa #RRGGBB", c)
	}
	if q, ok := n.attr("quantity"); !ok {
		l.add(Error, n, "ColorMapEntry sin atributo quantity")
	} else if _, err := strconv.ParseFloat(q, 64); err != nil {
		l.add(Error, n, "quantity %q no es un número", q)
	}
	if o, ok := n.attr("opacity"); ok {
		if f, err := strconv.ParseFloat(o, 64); err != nil || f < 0 || f > 1 {
			l.add(Error, n, "opacity %q debe ser un número entre 0 y 1", o)
		}
	}
}

func (l *linter) filter(n *node) {
	if len(n.children) != 1 {
		l.add(Error, n, "Filter debe contener exactamente un operador, tiene %d", len(n.children))
	}
	for _, c := range n.children {
		l.filterNode(c)
	}
}

func (l *linter) filterNode(n *node) {
	name := n.name.Local
	arity := func(want int) {
		if len(n.children) != want {
			l.add(Error, n, "<%s> necesita %d operando(s), tiene %d", name, want, len(n.children))
		}
	}
	switch {
	case comparison[name]:
		arity(2)
	case name == "PropertyIsNull":
		arity(1)
	case name == "PropertyIsBetween":
		arity(3)
		if n.child("LowerBoundary") == nil || n.child("UpperBoundary") == nil {
			l.add(Error, n, "PropertyIsBetween necesita LowerBoundary y UpperBoundary")
		}
	case name == "PropertyIsLike":
		arity(2)
		_, esc1 := n.attr("escape")
		_, esc2 := n.attr("escapeChar")
		_, w := n.attr("wildCard")
		_, s := n.attr("singleChar")
		if !w || !s || !(esc1 || esc2) {
			l.add(Error, n, "PropertyIsLike necesita los atributos wildCard, singleChar y escape (escapeChar en 1.1.0)")
		}
	case name == "Not":
		arity(1)
	case name == "And" || name == "Or":
		if len(n.children) < 2 {
			l.add(Error, n, "<%s> necesita al menos 2 operandos, tiene %d", name, len(n.children))
		}
	case name == "PropertyName":
		if n.text == "" {
			l.add(Error, n, "PropertyName vacío")
		}
	case name == "Literal":
		if n.text == "" && len(n.children) == 0 {
			l.add(Warning, n, "Literal vacío")
		}
	case !ogcNames[name] && (n.name.Space == nsOGC || n.name.Space == nsFES):
		l.add(Error, n, "operador de filtro <%s> desconocido%s", name, hint(name, keys(ogcNames)))
	}
	for _, c := range n.children {
		if name == "PropertyName" || name == "Literal" {
			break
		}
		l.filterNode(c)
	}
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// hint propone el candidato más parecido ("¿quisiste decir ...?").
func hint(got string, candidates []string) string {
	best, bestD := "", 3
	for _, c := range candidates {
		d := levenshtein(strings.ToLower(got), strings.ToLower(c))
		if d < bestD {
			best, bestD = c, d
		}
	}
	if best == "" {
		return ""
	}
	return fmt.Sprintf(" (¿quisiste decir %q?)", best)
}

func levenshtein(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
