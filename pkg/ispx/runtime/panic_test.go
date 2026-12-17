package runtime

import (
	"bytes"
	"testing"

	ixgo2 "github.com/goplus/ixgo2/runtime"
	"github.com/goplus/spx/v4/internal/engine/coroutine"
)

func TestPanicLogIgnoresSchedulerControl(t *testing.T) {
	var buf bytes.Buffer
	report := newPanicHandler(&buf)
	report(ixgo2.PanicError{Value: coroutine.ErrAbortThread})
	report(ixgo2.PanicError{Value: coroutine.ErrStopThisScript})
	if buf.Len() != 0 {
		t.Fatal(buf.String())
	}
}
