package runtime

import (
	"go/token"
	"io"
	"log/slog"
	"os"
	"path"
	"strings"

	"github.com/goplus/spx/v4/internal/engine/coroutine"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

var logRuntimePanic = newPanicHandler(os.Stdout)

// Match the structured panic record consumed by SPX clients. The scheduler
// uses a panic to end a script or abort a thread during shutdown.
func newPanicHandler(w io.Writer) func(ixgo2.PanicError) {
	logger := slog.New(slog.NewJSONHandler(w, nil))
	return func(fault ixgo2.PanicError) {
		if fault.Value == coroutine.ErrAbortThread || fault.Value == coroutine.ErrStopThisScript {
			return
		}
		name, pos := panicLocation(&fault)
		if !strings.Contains(name, ".") {
			name = "main." + name
		}
		logger.Error("panic", "error", fault.Message(), "function", name,
			"file", pos.Filename, "line", pos.Line, "column", pos.Column)
	}
}

// A host panic can originate inside a positionless binding or a
// generated Go adapter. Report the nearest project call site.
func panicLocation(fault *ixgo2.PanicError) (string, token.Position) {
	for frame := range fault.Frames() {
		switch path.Ext(frame.Position.Filename) {
		case ".spx", ".xgo", ".gop", ".gox":
			return frame.Function, frame.Position
		}
	}
	return fault.Function, fault.Position
}
