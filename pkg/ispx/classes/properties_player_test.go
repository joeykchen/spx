//go:build spx_interpreter && js && wasm

package classes

import (
	"reflect"
	"testing"

	coreproject "github.com/goplus/spx/v4/internal/core/project"
)

func TestPlayerHidesHostMethods(t *testing.T) {
	g := New("Pen")
	for _, tc := range []struct {
		target any
		names  []string
	}{
		{g, []string{"IXGoScriptObject", "iXGoScriptObject"}},
		{g.Original("Pen"), []string{"IXGoScriptObject", "iXGoScriptObject", "XGoClassName", "xGoClassName"}},
	} {
		v := reflect.ValueOf(tc.target).Elem()
		for _, name := range tc.names {
			if coreproject.ResolveMemberValueEval(v, name, 0) != nil {
				t.Errorf("monitor can invoke %T.%s", tc.target, name)
			}
		}
	}
}
