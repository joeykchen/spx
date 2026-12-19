package main

import (
	"go/types"
	"testing"

	"github.com/goplus/builder/tools/ai"
	"github.com/goplus/spx/v4/cmd/ispx/ai/internal/ispxai"
	aibindings "github.com/goplus/spx/v4/cmd/ispx/ai/internal/ispxai/runtime"
	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	"github.com/joeykchen/ixgo2/xgo"
	"github.com/joeykchen/ixgo2/xgofront"
)

func TestWebInterpreterAutoImportsAI(t *testing.T) {
	files := map[string][]byte{"main.spx": []byte(`var (
    player ai.Player
    message string
)
type Move struct { Steps int }
player.setRole "helper"
player.onCmd Move, m => { return ai.Break }
message = ai.ErrTransportNotSet.Error()
`)}
	packages := map[string]*types.Package{}
	var observed int
	observe := func(h *xgo.Host) {
		h.OnSource = func(src *xgofront.Source, _ *types.Info) error {
			observed++
			const spx = "github.com/goplus/spx/v4"
			want := map[string]bool{spx + ".XgoGameStop": true, spx + ".XgoSpriteImplStop": true}
			for _, rule := range h.Options.ScopedExits {
				_, bound := h.Bindings[rule.Exit]
				if rule.Scope != spx+".Procedure" || !want[rule.Exit] || rule.Host == nil || !bound {
					t.Fatalf("unexpected scoped exit %s / %s (explicit binding: %v)", rule.Scope, rule.Exit, bound)
				}
				delete(want, rule.Exit)
			}
			if len(want) != 0 {
				t.Fatalf("missing AI host procedure exits: %v", want)
			}
			for _, path := range []string{spx, ispxai.PackagePath} {
				pkg, err := src.Imports.Import(path)
				if err != nil {
					return err
				}
				if prev := packages[path]; prev != nil && prev != pkg {
					t.Fatalf("AI edit discarded cached types for %s", path)
				}
				packages[path] = pkg
			}
			return nil
		}
	}
	c := compiler.New(ispxai.Extension(), compiler.WithHost(observe))
	for _, published := range []bool{false, true} {
		game, err := c.Compile(files)
		if err != nil {
			t.Fatalf("compile game using the implicit ai import: %v", err)
		}
		if published {
			image, err := compiler.MarshalBytecode(game)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ispx.LoadBytecode(image); err == nil {
				t.Fatal("AI binding leaked into the base runtime")
			}
			game, err = ispx.LoadBytecode(image, aibindings.RegisterBindings)
			if err != nil {
				t.Fatalf("load published game with AI bindings: %v", err)
			}
		}
		g, err := game.Instantiate()
		if err != nil {
			t.Fatalf("instantiate a game using the implicit ai import: %v", err)
		}
		g.MainEntry()
		if got := *g.SPXFieldPtr("message").(*string); got != ai.ErrTransportNotSet.Error() {
			t.Fatalf("ai.ErrTransportNotSet = %q", got)
		}
		files["main.spx"] = append(files["main.spx"], '\n')
	}
	if observed != 2 || len(packages) != 2 {
		t.Fatalf("expected SPX and AI types on both compilations, observed %d", observed)
	}
	if _, err := compiler.Compile(files); err == nil {
		t.Fatal("AI import leaked into the default Web interpreter")
	}
}
