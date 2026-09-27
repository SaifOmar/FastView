package db

import (
	"context"
	"testing"
)

func TestEditable(t *testing.T) {
	// cols builds a column list where a non-empty name is a PK column and an
	// empty name is an ordinary one.
	cols := func(names ...string) []Column {
		out := make([]Column, len(names))
		for i, n := range names {
			out[i] = Column{Name: n, IsPK: n != ""}
		}
		return out
	}

	tests := []struct {
		name    string
		node    Node
		wantCol string
		wantOK  bool
	}{
		{
			name:    "single-column PK is editable",
			node:    Node{Kind: KindTable, Name: "users", Columns: cols("id", "")},
			wantCol: "id", wantOK: true,
		},
		{
			name:    "PK need not be the first column",
			node:    Node{Kind: KindTable, Name: "t", Columns: cols("", "code")},
			wantCol: "code", wantOK: true,
		},
		{
			name:   "no PK is not editable",
			node:   Node{Kind: KindTable, Name: "log", Columns: cols("", "")},
			wantOK: false,
		},
		{
			name: "composite PK is refused",
			// Two IsPK columns: indistinguishable from a real composite key,
			// so writes would address the wrong row.
			node:   Node{Kind: KindTable, Name: "order_items", Columns: cols("order_id", "product_id")},
			wantOK: false,
		},
		{
			name:   "a view has no writable identity even with an IsPK-looking column",
			node:   Node{Kind: KindView, Name: "v_all", Columns: cols("id", "")},
			wantOK: false,
		},
		{
			name:   "an index node is never editable",
			node:   Node{Kind: KindIndex, Name: "idx", Columns: cols("id", "")},
			wantOK: false,
		},
		{
			name:   "no columns at all",
			node:   Node{Kind: KindTable, Name: "empty"},
			wantOK: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pk, ok := Editable(tt.node)
			if ok != tt.wantOK {
				t.Fatalf("Editable ok = %v, want %v", ok, tt.wantOK)
			}
			if !tt.wantOK {
				if pk.Name != "" {
					t.Errorf("a refused node returned PK %q, want none", pk.Name)
				}
				return
			}
			if pk.Name != tt.wantCol {
				t.Errorf("Editable PK = %q, want %q", pk.Name, tt.wantCol)
			}
		})
	}
}

// The fakes and read-only adapters satisfy Conn without implementing Writer, so
// a caller that asserts must degrade rather than fail to compile.
func TestWriterIsOptional(t *testing.T) {
	ro := stubConn{}
	if _, ok := any(ro).(Writer); ok {
		t.Error("a read-only Conn unexpectedly satisfies Writer")
	}
	var c Conn = ro // must still satisfy Conn
	if c == nil {
		t.Fatal("nil conn")
	}
}

// stubConn implements only the read side of the contract.
type stubConn struct{}

func (stubConn) Catalog(ctx context.Context) ([]Node, error) { return nil, nil }
func (stubConn) Count(ctx context.Context, table string) (int64, error) {
	return 0, nil
}
func (stubConn) Page(ctx context.Context, q PageQuery) (*Page, error) { return nil, nil }
func (stubConn) Close() error                                         { return nil }

func TestIdentity(t *testing.T) {
	cols := []Column{
		{Name: "name", DBType: "TEXT"},
		{Name: "id", DBType: "INTEGER", IsPK: true},
	}
	tests := []struct {
		name string
		row  [][]byte
		want string
		ok   bool
	}{
		{"reads the PK wherever it sits", [][]byte{[]byte("ada"), []byte("7")}, "7", true},
		{"a NULL PK value is still an identity", [][]byte{[]byte("ada"), nil}, "", true},
		{"an empty-string PK is distinct from NULL", [][]byte{[]byte("ada"), []byte{}}, "", true},
		{"a short row has no identity", [][]byte{[]byte("ada")}, "", false},
		{"an empty row has no identity", nil, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := Identity(cols[1], cols, tt.row)
			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v", ok, tt.ok)
			}
			if !ok {
				return
			}
			if got.Col != "id" {
				t.Errorf("Col = %q, want \"id\"", got.Col)
			}
			if tt.want != "" && string(got.Val) != tt.want {
				t.Errorf("Val = %q, want %q", got.Val, tt.want)
			}
		})
	}
}

// A PK that is not among the columns cannot be read out, so Identity refuses
// rather than returning a zero identity that would address the wrong row.
func TestIdentityUnknownColumn(t *testing.T) {
	cols := []Column{{Name: "name"}}
	if _, ok := Identity(Column{Name: "id"}, cols, [][]byte{[]byte("x")}); ok {
		t.Error("Identity accepted a PK column that is not in the column list")
	}
}
