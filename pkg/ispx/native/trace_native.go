//go:build !js && ixgo2_trace

package native

import (
	"fmt"
	"os"
	"strings"

	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
)

// The desktop integration test counts completed script methods in the
// unmodified project. Normal extensions do not include this observer.
func init() {
	names := strings.Fields(os.Getenv("IXGO2_TRACE_METHODS"))
	if len(names) == 0 {
		return
	}
	traceMethods = func(p *ispx.Program) {
		if p.AfterMethod != nil {
			return
		}
		p.WatchMethods = names
		p.AfterMethod = func(name string) {
			fmt.Println("IXGO2_DONE", name[strings.LastIndexByte(name, '.')+1:])
		}
	}
}
