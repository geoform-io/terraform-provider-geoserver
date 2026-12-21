package geoserver

import (
	"encoding/json"
	"errors"
	"fmt"
)

// virtualTableKey es la clave de metadato donde GeoServer guarda una vista SQL.
const virtualTableKey = "JDBC_VIRTUAL_TABLE"

// oneOrMany (de)serializa listas que GeoServer escribe como objeto cuando
// tienen un solo elemento y como array cuando tienen varios.
type oneOrMany[T any] []T

func (l *oneOrMany[T]) UnmarshalJSON(b []byte) error {
	if len(b) == 0 || string(b) == "null" || string(b) == `""` {
		*l = nil
		return nil
	}
	if b[0] == '[' {
		var s []T
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*l = s
		return nil
	}
	var one T
	if err := json.Unmarshal(b, &one); err != nil {
		return err
	}
	*l = []T{one}
	return nil
}

func (l oneOrMany[T]) MarshalJSON() ([]byte, error) {
	if len(l) == 1 {
		return json.Marshal(l[0])
	}
	return json.Marshal([]T(l))
}

// Metadata es el mapa de metadatos de un recurso publicado: una lista de
// entradas {"@key": ..., "$": valor} o {"@key": ..., <objeto>}. Las entradas
// se conservan tal cual para no perder las que no gestiona Geoform.
type Metadata struct {
	Entries []map[string]json.RawMessage
}

func (m *Metadata) UnmarshalJSON(b []byte) error {
	m.Entries = nil
	if len(b) == 0 || b[0] != '{' {
		return nil // "" o null: sin metadatos
	}
	var w struct {
		Entry oneOrMany[map[string]json.RawMessage] `json:"entry"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	m.Entries = w.Entry
	return nil
}

func (m Metadata) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Entry oneOrMany[map[string]json.RawMessage] `json:"entry"`
	}{m.Entries})
}

func entryKey(e map[string]json.RawMessage) string {
	var k string
	_ = json.Unmarshal(e["@key"], &k)
	return k
}

// VirtualTableGeometry describe la columna de geometría de una vista SQL.
type VirtualTableGeometry struct {
	Name string `json:"name"`
	// Type es el tipo JTS, p. ej. Point, MultiPolygon o Geometry.
	Type string `json:"type"`
	SRID int    `json:"srid"`
}

// FlexString es un texto que, al leer, acepta también números y booleanos JSON:
// GeoServer serializa el valor "700000" como número. Se escribe siempre como texto.
type FlexString string

func (f *FlexString) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = FlexString(s)
		return nil
	}
	if string(b) == "null" {
		*f = ""
		return nil
	}
	*f = FlexString(b) // número o booleano: su representación literal
	return nil
}

// VirtualTableParam es un parámetro %nombre% de la consulta.
type VirtualTableParam struct {
	Name            string     `json:"name"`
	DefaultValue    FlexString `json:"defaultValue"`
	RegexpValidator string     `json:"regexpValidator,omitempty"`
}

// VirtualTable es una vista SQL: una consulta publicada como capa.
type VirtualTable struct {
	Name      string `json:"name"`
	SQL       string `json:"sql"`
	EscapeSQL bool   `json:"escapeSql"`
	KeyColumn string `json:"keyColumn,omitempty"`
	// Geometry y Parameters se leen y escriben como GeoServer: objeto si hay
	// uno, array si hay varios.
	Geometry   oneOrMany[VirtualTableGeometry] `json:"geometry,omitempty"`
	Parameters oneOrMany[VirtualTableParam]    `json:"parameter,omitempty"`
}

// VirtualTable devuelve la vista SQL del metadato, o nil si no tiene.
func (m *Metadata) VirtualTable() (*VirtualTable, error) {
	if m == nil {
		return nil, nil
	}
	for _, e := range m.Entries {
		if entryKey(e) != virtualTableKey {
			continue
		}
		raw, ok := e["virtualTable"]
		if !ok {
			return nil, errors.New("geoserver: entrada JDBC_VIRTUAL_TABLE sin virtualTable")
		}
		var vt VirtualTable
		if err := json.Unmarshal(raw, &vt); err != nil {
			return nil, fmt.Errorf("geoserver: decoding virtual table: %w", err)
		}
		return &vt, nil
	}
	return nil, nil
}

// SetVirtualTable añade o reemplaza la vista SQL conservando el resto de entradas.
func (m *Metadata) SetVirtualTable(vt VirtualTable) error {
	raw, err := json.Marshal(vt)
	if err != nil {
		return err
	}
	key, _ := json.Marshal(virtualTableKey)
	entry := map[string]json.RawMessage{"@key": key, "virtualTable": raw}
	for i, e := range m.Entries {
		if entryKey(e) == virtualTableKey {
			m.Entries[i] = entry
			return nil
		}
	}
	m.Entries = append(m.Entries, entry)
	return nil
}
