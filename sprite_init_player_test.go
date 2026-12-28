//go:build spx_interpreter && js && wasm

package spx

import (
	"reflect"
	"strings"
	"testing"
)

type playerTestField int

func (*playerTestField) InitFrom(*playerTestField) {}

func TestPlayerCloneFields(t *testing.T) {
	type script struct {
		SpriteImpl
		game  *Game
		class string
		data  interface{ Main() }
	}
	if _, err := inspectCloneType(reflect.TypeFor[script]()); err != nil {
		t.Fatal(err)
	}
	type custom struct {
		SpriteImpl
		value playerTestField
	}
	typ := reflect.TypeFor[custom]()
	if _, err := inspectSpriteType(typ); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectCloneType(typ); err == nil || !strings.Contains(err.Error(), "field value") {
		t.Fatalf("native initializer not flagged before cloning: %v", err)
	}
}
