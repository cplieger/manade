package store

import (
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"testing"

	"github.com/cplieger/bolttable/v2"
)

// prefixesOf answers the value of every constant prefixes.go declares.
func prefixesOf(t *testing.T) map[string]byte {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "prefixes.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}}
	if _, err := (&types.Config{}).Check("store", fset, []*ast.File{f}, info); err != nil {
		t.Fatal(err)
	}
	out := map[string]byte{}
	for id, obj := range info.Defs {
		if c, ok := obj.(*types.Const); ok {
			v, _ := constant.Uint64Val(c.Val())
			out[id.Name] = byte(v)
		}
	}
	return out
}

// Every table records its changes under a prefix of prefixes.go, and every
// prefix there names one table: the schema's recorded prefixes are exactly
// the file's, each once.
func TestSchemaPrefixesArePrefixesGo(t *testing.T) {
	consts := prefixesOf(t)
	var want []byte
	for _, v := range consts {
		want = append(want, v)
	}
	slices.Sort(want)
	if len(slices.Compact(slices.Clone(want))) != len(want) {
		t.Errorf("prefixes.go repeats a prefix: %v", consts)
	}
	var got []byte
	for _, tb := range schema.Tables() {
		got = append(got, tb.Prefix)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("the schema's prefixes = %x, want prefixes.go's %x", got, want)
	}
	for name, tb := range map[string]bolttable.TableRef{
		"prefixDerived": derived, "prefixScaleSets": scaleSets, "prefixRoutes": routes,
		"prefixJournal": journal, "prefixRuns": runs, "prefixBlobs": blobs,
		"prefixExits": exits, "prefixHostEvents": hostEvents, "prefixProbes": probes,
		"prefixHostSeen": hostSeen, "prefixCA": poolCA, "prefixJoins": joins, "prefixPins": pins,
		"prefixBindings": bindings, "prefixLeftovers": leftovers, "prefixDrainJobs": drainJobs,
	} {
		info, _ := schema.Table(tb)
		if c, ok := consts[name]; !ok || c != info.Prefix {
			t.Errorf("%s = %#x (declared %v), and its table's prefix = %#x", name, c, ok, info.Prefix)
		}
	}
}
