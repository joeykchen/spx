package main

import (
	"os"
	"strings"
	"syscall/js"
	"testing"

	"github.com/goplus/spx/v4/pkg/ispx/web"
)

func TestMain(m *testing.M) {
	// Importing the library and the Web adapter must not publish callbacks.
	for _, key := range []string{"ispx_build", "ispx_start", "ispx_stop", "ispx_input_recording_finish", "ispx_input_session_status", "xbuilder_set_username", "ixgo2Runtime"} {
		if !js.Global().Get(key).IsUndefined() {
			panic("unexpected global before main: " + key)
		}
	}
	go main()
	ready := make(chan struct{})
	callback := js.FuncOf(func(js.Value, []js.Value) any {
		close(ready)
		return nil
	})
	// The JS event loop resumes only when no Go goroutine is runnable, after
	// main has completed synchronous initialization and reached select {}.
	js.Global().Call("setTimeout", callback, 0)
	<-ready
	callback.Release()
	os.Exit(m.Run())
}

func TestBaseWebInterpreterBuildsAndRebuildsSPX(t *testing.T) {
	if js.Global().Get("ixgo2Runtime").String() != "builder-bytecode" || js.Global().Get("xbuilder_set_username").Type() != js.TypeFunction {
		t.Fatal("missing Builder bridge")
	}
	if err := web.Build(map[string][]byte{"main.spx": []byte(`import _ "net/http"`)}); err == nil || !strings.Contains(err.Error(), "net/http") {
		t.Fatalf("unexpected result for unavailable import: %v", err)
	}
	for _, source := range []string{
		`import "strings"
onStart => { println(strings.ToUpper("hello")) }
`,
		"onStart => { println(\"rebuilt\") }\n",
	} {
		if err := web.Build(map[string][]byte{"main.spx": []byte(source)}); err != nil {
			t.Fatalf("build a game with the base interpreter: %v", err)
		}
	}
}

func TestRebuildAfterMissingPackage(t *testing.T) {
	err := web.Build(map[string][]byte{"main.spx": []byte("var item missing.Item\n")})
	if err == nil || !strings.Contains(err.Error(), "undefined: missing") {
		t.Fatalf("build with missing package = %v, want unresolved identifier", err)
	}
	// Recover from the rejected game and execute a script without starting Godot.
	if err := web.Build(map[string][]byte{"main.xgo": []byte("func main() {}\n")}); err != nil {
		t.Fatalf("rebuild after failed build: %v", err)
	}
	if code, err := web.Run(); code != 0 || err != nil {
		t.Fatalf("run after failed build = %d, %v", code, err)
	}
}
