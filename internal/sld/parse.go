// Package sld valida documentos SLD (Styled Layer Descriptor 1.0.0 y 1.1.0)
// sin contactar con GeoServer: XML bien formado, estructura y espacios de
// nombres, filtros OGC y valores de los parámetros de simbolización.
//
// No sustituye a la validación XSD completa: es un linter pensado para
// cazar los errores habituales (los que GeoServer solo reporta tarde y mal)
// con mensajes que indican la línea y proponen la corrección.
package sld

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"
)

// Severity distingue los problemas que GeoServer rechazaría (Error) de los
// que producen un estilo inútil o no portable (Warning).
type Severity int

const (
	Error Severity = iota
	Warning
)

func (s Severity) String() string {
	if s == Error {
		return "error"
	}
	return "warning"
}

// Issue es un problema encontrado en el documento.
type Issue struct {
	Severity Severity
	Line     int    // 1-based; 0 si no se conoce
	Path     string // p. ej. StyledLayerDescriptor/NamedLayer/UserStyle/FeatureTypeStyle/Rule[2]
	Message  string
}

func (i Issue) String() string {
	loc := ""
	if i.Line > 0 {
		loc = fmt.Sprintf("línea %d: ", i.Line)
	}
	return fmt.Sprintf("%s: %s%s", i.Severity, loc, i.Message)
}

// Errors devuelve solo los problemas de severidad Error.
func Errors(issues []Issue) []Issue {
	var out []Issue
	for _, i := range issues {
		if i.Severity == Error {
			out = append(out, i)
		}
	}
	return out
}

// Namespaces conocidos.
const (
	nsSLD   = "http://www.opengis.net/sld"
	nsSE    = "http://www.opengis.net/se"
	nsOGC   = "http://www.opengis.net/ogc"
	nsFES   = "http://www.opengis.net/fes/2.0"
	nsGML   = "http://www.opengis.net/gml"
	nsGML32 = "http://www.opengis.net/gml/3.2"
	nsXLink = "http://www.w3.org/1999/xlink"
)

type node struct {
	name     xml.Name
	attrs    []xml.Attr
	children []*node
	text     string
	line     int
	parent   *node
}

func (n *node) attr(local string) (string, bool) {
	for _, a := range n.attrs {
		if a.Name.Local == local && a.Name.Space != "xmlns" {
			return a.Value, true
		}
	}
	return "", false
}

func (n *node) child(local string) *node {
	for _, c := range n.children {
		if c.name.Local == local {
			return c
		}
	}
	return nil
}

func (n *node) childrenNamed(local string) []*node {
	var out []*node
	for _, c := range n.children {
		if c.name.Local == local {
			out = append(out, c)
		}
	}
	return out
}

// path devuelve la ruta del elemento con índice entre hermanos del mismo
// nombre cuando hay más de uno.
func (n *node) path() string {
	var parts []string
	for c := n; c != nil; c = c.parent {
		seg := c.name.Local
		if c.parent != nil {
			same := c.parent.childrenNamed(c.name.Local)
			if len(same) > 1 {
				for i, s := range same {
					if s == c {
						seg = fmt.Sprintf("%s[%d]", seg, i+1)
					}
				}
			}
		}
		parts = append([]string{seg}, parts...)
	}
	return strings.Join(parts, "/")
}

// parseTree construye el árbol; los fallos de XML se devuelven como Issue.
func parseTree(doc []byte) (*node, []Issue) {
	doc = bytes.TrimPrefix(doc, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(doc) && !declaresLatin1(doc) {
		return nil, []Issue{{Severity: Error, Message: "el documento no es UTF-8 válido (declara otra codificación en <?xml encoding=...?>)"}}
	}
	lines := lineStarts(doc)
	lineAt := func(off int64) int {
		return 1 + sort.Search(len(lines), func(i int) bool { return int64(lines[i]) > off })
	}
	dec := xml.NewDecoder(bytes.NewReader(doc))
	dec.CharsetReader = func(label string, r io.Reader) (io.Reader, error) {
		switch strings.ToLower(label) {
		case "utf-8", "utf8", "us-ascii", "ascii":
			return r, nil
		case "iso-8859-1", "latin1", "iso8859-1":
			b, err := io.ReadAll(r)
			if err != nil {
				return nil, err
			}
			rs := make([]rune, len(b))
			for i, c := range b {
				rs[i] = rune(c)
			}
			return strings.NewReader(string(rs)), nil
		}
		return nil, fmt.Errorf("codificación %q no soportada; usa UTF-8", label)
	}

	var (
		issues []Issue
		root   *node
		cur    *node
	)
	for {
		start := dec.InputOffset()
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			line := 0
			var se *xml.SyntaxError
			if errors.As(err, &se) {
				line = se.Line
			}
			msg := strings.TrimPrefix(err.Error(), "XML syntax error on line "+fmt.Sprint(line)+": ")
			return nil, append(issues, Issue{Severity: Error, Line: line, Message: "XML mal formado: " + msg})
		}
		switch t := tok.(type) {
		case xml.Directive:
			if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(string(t))), "DOCTYPE") {
				issues = append(issues, Issue{Severity: Error, Line: lineAt(start),
					Message: "no se permite <!DOCTYPE> en un SLD (entidades externas: riesgo XXE)"})
			}
		case xml.StartElement:
			n := &node{name: t.Name, attrs: t.Attr, line: lineAt(start), parent: cur}
			if cur == nil {
				if root != nil {
					issues = append(issues, Issue{Severity: Error, Line: n.line, Message: "contenido tras el elemento raíz"})
					return root, issues
				}
				root = n
			} else {
				cur.children = append(cur.children, n)
			}
			cur = n
		case xml.EndElement:
			if cur != nil {
				cur.text = strings.TrimSpace(cur.text)
				cur = cur.parent
			}
		case xml.CharData:
			if cur != nil {
				cur.text += string(t)
			}
		}
	}
	if root == nil {
		return nil, append(issues, Issue{Severity: Error, Message: "documento vacío: falta el elemento raíz StyledLayerDescriptor"})
	}
	return root, issues
}

func declaresLatin1(doc []byte) bool {
	head := doc
	if len(head) > 200 {
		head = head[:200]
	}
	h := strings.ToLower(string(head))
	return strings.Contains(h, "iso-8859-1") || strings.Contains(h, "latin1")
}

func lineStarts(doc []byte) []int {
	// lines[i] = offset del primer byte de la línea i+2; Search devuelve nº de línea.
	var out []int
	for i, b := range doc {
		if b == '\n' {
			out = append(out, i+1)
		}
	}
	return out
}
