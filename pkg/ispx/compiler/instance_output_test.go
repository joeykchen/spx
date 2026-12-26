package compiler

import (
	"bytes"
	"testing"

	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

func TestProgramInstanceOutput(t *testing.T) {
	p := mustCompile(t, map[string][]byte{"main.xgo": []byte(`package main
import ("fmt";"os")
func init(){ print("init/") }
func main(){
    fmt.Print("out/")
    fmt.Fprint(os.Stdout,"file")
    fmt.Fprintln(os.Stderr,"warning")
}`)})
	for _, program := range []*ispx.Program{p, reload(t, p)} {
		var out, diag bytes.Buffer
		program.InstanceConfig = ixgo2.InstanceConfig{PrintToStdout: true, Stdout: &out, Stderr: &diag}
		program.OnInstance = func(*ixgo2.Instance) { out.WriteString("hook/") }
		if code, err := program.RunMain(); code != 0 || err != nil {
			t.Fatal(code, err)
		}
		if out.String() != "hook/init/out/file" || diag.String() != "warning\n" {
			t.Fatalf("stdout %q, stderr %q", out.String(), diag.String())
		}
	}
}

func TestProgramPanicOutputPriority(t *testing.T) {
	p := mustCompile(t, map[string][]byte{
		"main.spx": []byte("println 42"),
		"pkg.xgo":  []byte("package main\nfunc init(){\n    panic(\"init\")\n}\n"),
	})
	for _, program := range []*ispx.Program{p, reload(t, p)} {
		var out, diag, override bytes.Buffer
		program.InstanceConfig = ixgo2.InstanceConfig{PrintToStdout: true, Stdout: &out, Stderr: &diag}
		check := func(want *bytes.Buffer) {
			t.Helper()
			if _, err := program.Instantiate(); err == nil {
				t.Fatal("expected init panic")
			}
			checkPanicLog(t, want, "init", "main.init", "pkg.xgo", 3)
			if out.Len()+diag.Len()+override.Len() != 0 {
				t.Fatal("unexpected duplicate panic log")
			}
		}
		program.PanicOutput = &override
		check(&override)
		program.PanicOutput = nil
		check(&diag)
		program.InstanceConfig.Stderr = nil
		check(&out)
	}
}
