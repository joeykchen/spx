//go:build !spx_interpreter || !js || !wasm

package project

import (
	"reflect"
	"testing"
)

func TestCustomMonitorGetters(t *testing.T) {
	v := reflect.ValueOf(&memberEvalFixture{}).Elem()
	for _, tc := range []struct {
		name, text string
		value      any
	}{
		{"value", "1.23", 1.234},
		{"single", "2.50", float32(2.5)},
		{"text", "level complete", "level complete"},
	} {
		eval := ResolveMemberTextEval(v, tc.name, 0)
		if eval == nil {
			t.Fatalf("missing %s", tc.name)
		}
		if text, raw := eval(); text != tc.text || raw != tc.value {
			t.Errorf("%s: got %q, %#v", tc.name, text, raw)
		}
	}
	cyclic := &CyclicMemberFixture{}
	cyclic.CyclicMemberFixture = cyclic
	if read := ResolveMemberValueEval(reflect.ValueOf(cyclic), "value", 0); read == nil || read() != 42 {
		t.Fatal("custom getter hidden by embedding cycle")
	}
}
