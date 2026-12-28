//go:build spx_interpreter && js && wasm

package project

import (
	"reflect"
	"testing"
)

func TestPlayerSkipsUnpublishedGetters(t *testing.T) {
	v := reflect.ValueOf(&memberEvalFixture{}).Elem()
	for _, name := range []string{"Value", "value", "Single", "single", "Text", "text"} {
		if ResolveMemberValueEval(v, name, 0) != nil || ResolveMemberTextEval(v, name, 0) != nil {
			t.Errorf("unexpected getter %s", name)
		}
	}
}
