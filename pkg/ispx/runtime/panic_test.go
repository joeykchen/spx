package runtime

import (
	"bytes"
	"testing"

	"github.com/goplus/spx/v4/internal/engine/coroutine"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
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
