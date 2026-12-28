package compiler

import (
	"fmt"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/pkg/ispx/classes"
)

// BenchmarkClassStorage measures the VM entry and clone path used by real
// projects, including attachment of scalar fields and lookup by monitors.
func BenchmarkClassStorage(b *testing.B) {
	for _, n := range []int{1, 4, 32} {
		var src strings.Builder
		src.WriteString("var (\n")
		for i := range n {
			fmt.Fprintf(&src, "field%d int\n", i)
		}
		src.WriteString(")\nfield0++\n")
		p, err := Compile(map[string][]byte{"main.spx": []byte("var score int\n"), "Ball.spx": []byte(src.String())})
		if err != nil {
			b.Fatal(err)
		}
		mount := func() *classes.Game {
			g, err := p.Instantiate()
			if err != nil {
				b.Fatal(err)
			}
			return g
		}
		game := mount()
		ball := game.Sprites["Ball"]
		last := fmt.Sprintf("field%d", n-1)
		ptr := ball.XGoFieldPtr(last)
		if ptr == nil {
			b.Fatal(last)
		}
		b.Run(fmt.Sprintf("mount/%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				mount()
			}
		})
		b.Run(fmt.Sprintf("clone/%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				child := &classes.Sprite{Game: game, Class: ball.Class}
				child.XGoCloneMain(ball)
				if *child.XGoFieldPtr("field0").(*int) != 1 {
					b.Fatal("shared field state")
				}
			}
		})
		b.Run(fmt.Sprintf("lookup/%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if ball.XGoFieldPtr(last) != ptr {
					b.Fatal("unstable field")
				}
			}
		})
	}
}
