// Package project defines SPX bindings shared by source and bytecode hosts.
package project

import (
	"errors"

	"github.com/goplus/spx/v4"
	"github.com/goplus/spx/v4/pkg/ispx/classes"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

const SPXPath = "github.com/goplus/spx/v4"

// ScopedExits records the original bindings before extensions can replace them.
func ScopedExits(bindings ixgo2.Bindings) []ixgo2.ScopedExit {
	return ixgo2.DefaultScopedExits(bindings,
		[]string{SPXPath + "/internal/engine.IsStopThisScriptError"},
		procedureExit[classes.Game](SPXPath+".XgoGameStop"),
		procedureExit[classes.Sprite](SPXPath+".XgoSpriteImplStop"))
}

func procedureExit[T any](exit string) ixgo2.ScopedExit {
	return ixgo2.ScopedExit{
		Scope: SPXPath + ".Procedure", Exit: exit, Code: int(spx.ThisScript),
		Unconditional: true,
		Valid:         func(v any) bool { p, _ := v.(*T); return p != nil },
	}
}

func Apply(bindings ixgo2.Bindings, register func(ixgo2.Bindings)) error {
	if register == nil {
		return errors.New("ispx: nil binding registration")
	}
	register(bindings)
	return nil
}
