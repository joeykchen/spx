//go:build spx_interpreter && js && wasm

package spx

import (
	"fmt"
	"reflect"
)

// Generated owner, class and script storage fields have no pointer methods.
// The VM clones script data. Reject custom Go fields that could require
// InitFrom before touching the destination, without linking method lookup.
func (l *spriteTypeInfo) inspectInitializer(field reflect.StructField, _ int) {
	if l.cloneErr == nil && reflect.PointerTo(field.Type).NumMethod() != 0 {
		l.cloneErr = fmt.Errorf("sprite %s field %s requires a Go build without spx_interpreter for InitFrom", l.typ, field.Name)
	}
}
