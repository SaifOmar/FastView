package core

import (
	"encoding/base64"
	"unicode/utf8"

	"fastview/internal/db"
)

// The types in this file are the JSON contract with the frontend. They exist
// because db.Conn's types are not directly serialisable — cells are []byte
// with nil meaning SQL NULL, and a node's writability is a rule (db.Editable)
// rather than a field — and re-deriving either rule in TypeScript is how the
// two sides drift apart.

// Encodings a cell can arrive in. A binary column has no text form, so its
// bytes travel as base64 and the grid renders the byte count; that is also what
// lets the cell viewer show a hex dump without a second round trip.
const (
	EncNull   = "null"
	EncText   = "text"
	EncBase64 = "base64"
)

// WireColumn is one column as the grid needs it: the catalog fields plus the
// two rules that used to live in the renderer, resolved once per catalog.
type WireColumn struct {
	Name     string `json:"name"`
	DBType   string `json:"dbType"`
	Nullable bool   `json:"nullable"`
	IsPK     bool   `json:"isPK"`
	Editable bool   `json:"editable"`
	Encoding string `json:"encoding"`
}

// WireNode is one sidebar entry, with its columns and writability resolved.
type WireNode struct {
	Kind     string       `json:"kind"`
	Schema   string       `json:"schema"`
	Name     string       `json:"name"`
	Key      string       `json:"key"`
	EstRows  int64        `json:"estRows"`
	Writable bool         `json:"writable"`
	PKCol    string       `json:"pkCol"`
	Columns  []WireColumn `json:"columns"`
}

// WireCatalog is sent once per connection, when it opens.
type WireCatalog struct {
	Session string     `json:"session"`
	Kind    string     `json:"kind"`
	Label   string     `json:"label"`
	Nodes   []WireNode `json:"nodes"`
}

// WireStream tells the frontend to throw its rows away and start over. Select is
// the cursor intent a write-triggered reload carries (see the Select* constants);
// it is empty otherwise.
type WireStream struct {
	Session string `json:"session"`
	NodeKey string `json:"nodeKey,omitempty"`
	Gen     int    `json:"gen"`
	Reason  string `json:"reason"`
	Select  string `json:"select"`
	Advance int    `json:"advance"`
	Replace bool   `json:"replace"`
}

// WirePage is one fetched page, appended to whatever came before.
type WirePage struct {
	Session string      `json:"session"`
	Gen     int         `json:"gen"`
	Offset  int         `json:"offset"`
	Rows    [][]*string `json:"rows"`
	MS      int64       `json:"ms"`
	Final   bool        `json:"final"`
	Loaded  int         `json:"loaded"`
	Replace bool        `json:"replace"`
}

type WriteResult struct {
	Row      []*string `json:"row"`
	Verified bool      `json:"verified"`
}

type RowRef struct {
	Col string  `json:"col"`
	Val *string `json:"val"`
}

// WireError is a stream failure for the grid's error panel.
type WireError struct {
	Session string `json:"session"`
	Gen     int    `json:"gen"`
	Text    string `json:"text"`
}

// WireStatus is a statusbar message: transient, and not an error unless IsError.
type WireStatus struct {
	Session string `json:"session"`
	Text    string `json:"text"`
	IsError bool   `json:"isError"`
}

type WireLoading struct {
	Session string `json:"session"`
	Loading bool   `json:"loading"`
}

// WireColumns is the result set's shape, sent once for a query.
type WireColumns struct {
	Session string       `json:"session"`
	Columns []WireColumn `json:"columns"`
}

type OpenResult struct {
	ID              string     `json:"id"`
	Kind            string     `json:"kind"`
	Label           string     `json:"label"`
	ReadOnlyWarning string     `json:"readOnlyWarning,omitempty"`
	Catalog         []WireNode `json:"catalog,omitempty"`
}

// KindName renders a node kind for the frontend's grouping.
func KindName(k db.NodeKind) string {
	switch k {
	case db.KindView:
		return "view"
	case db.KindIndex:
		return "index"
	default:
		return "table"
	}
}

// WireNodes converts a catalog, resolving each node's primary key and each
// column's editability once so neither rule has to be re-implemented in
// TypeScript.
func WireNodes(nodes []db.Node) []WireNode {
	out := make([]WireNode, 0, len(nodes))
	for _, n := range nodes {
		pk, writable := db.Editable(n)
		pkCol := ""
		if writable {
			pkCol = pk.Name
		}
		cols := make([]WireColumn, len(n.Columns))
		for i, c := range n.Columns {
			cols[i] = WireColumn{
				Name:     c.Name,
				DBType:   c.DBType,
				Nullable: c.Nullable,
				IsPK:     c.IsPK,
				Editable: db.EditableCell(c),
				Encoding: encodingFor(c),
			}
		}
		out = append(out, WireNode{
			Kind:     KindName(n.Kind),
			Schema:   n.Schema,
			Name:     n.Name,
			Key:      NodeKey(n),
			EstRows:  n.EstRows,
			Writable: writable,
			PKCol:    pkCol,
			Columns:  cols,
		})
	}
	return out
}

// WireColumnsOf converts a result set's columns, for the query console.
func WireColumnsOf(cols []db.Column) []WireColumn {
	out := make([]WireColumn, len(cols))
	for i, c := range cols {
		out[i] = WireColumn{
			Name:     c.Name,
			DBType:   c.DBType,
			Nullable: c.Nullable,
			Editable: db.EditableCell(c),
			Encoding: encodingFor(c),
		}
	}
	return out
}

// encodingFor picks how a column's cells travel. A binary column would be
// mangled by JSON's UTF-8 validation, so it goes as base64 instead.
func encodingFor(c db.Column) string {
	if db.IsBinary(c) {
		return EncBase64
	}
	return EncText
}

// WireRows converts one page of cells. A nil cell becomes a JSON null, which is
// what keeps SQL NULL distinct from the empty string; a binary column's bytes
// become base64.
func WireRows(rows [][][]byte, cols []db.Column) [][]*string {
	out := make([][]*string, 0, len(rows))
	for _, row := range rows {
		cells := make([]*string, len(row))
		for i, cell := range row {
			cells[i] = wireCell(cell, colEncoding(cols, i))
		}
		out = append(out, cells)
	}
	return out
}

func colEncoding(cols []db.Column, i int) string {
	if i < len(cols) {
		return encodingFor(cols[i])
	}
	return EncText
}

// wireCell renders one cell. Text that is not valid UTF-8 cannot be JSON, so
// it falls back to base64 even in a text column — a corrupt byte in a VARCHAR
// should still be visible rather than silently replaced.
func wireCell(cell []byte, enc string) *string {
	if cell == nil {
		return nil
	}
	if enc == EncBase64 || !utf8.Valid(cell) {
		s := base64.StdEncoding.EncodeToString(cell)
		return &s
	}
	s := string(cell)
	return &s
}
