package compiler

import (
	"bytes"
	"strings"
	"testing"

	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

func TestProgramEnvironment(t *testing.T) {
	files := map[string][]byte{"main.xgo": []byte(`package main
import "os"
var atInit = os.Getenv("VAR")
func main() {
    os.Setenv("VAR", "private")
    println(atInit + "/" + os.Getenv("VAR"))
}`)}
	run := func(t *testing.T, p ispx.Program, value string) {
		t.Helper()
		var output bytes.Buffer
		p.InstanceConfig.Stdout, p.InstanceConfig.PrintToStdout = &output, true
		want := value + "/" + value + "\n"
		if strings.HasPrefix(value, "/") {
			want = value + "\n"
		}
		if code, err := p.RunMain(); err != nil || code != 0 || output.String() != want {
			t.Errorf("run: %d, %v, got %q, want %q", code, err, output.String(), want)
		}
	}
	p := mustCompile(t, files)
	for name, base := range map[string]*ispx.Program{"source": p, "bytecode": reload(t, p)} {
		t.Run(name, func(t *testing.T) {
			base.InstanceConfig.Getenv = func(key string) string { return "original" }
			copy := *base
			copy.InstanceConfig.Getenv = func(key string) string { return "copy" }
			run(t, *base, "original")
			run(t, copy, "copy")
			copy.InstanceConfig.Getenv = nil
			run(t, copy, "/private")
		})
	}
	override := func(b ixgo2.Bindings) { b["os.Getenv"] = func(string) string { return "extension" } }
	custom := mustCompile(t, files, WithBindings(override))
	for _, code := range []*ispx.Program{custom, reload(t, custom, override), reload(t, p, override)} {
		code.InstanceConfig.Getenv = func(string) string { return "ignored" }
		run(t, *code, "extension")
	}
}

func TestEnvironmentLookup(t *testing.T) {
	p := mustCompile(t, map[string][]byte{"main.xgo": []byte(`package main
import "os"
var atInit=os.Getenv("name")
func main() {
	os.Setenv("name","private")
	local,_:=os.LookupEnv("name")
	println(atInit+"/"+os.Getenv("name")+"/"+local)
}`)})
	for _, code := range []*ispx.Program{p, reload(t, p)} {
		for _, override := range []bool{false, true} {
			copy := *code
			var out bytes.Buffer
			copy.InstanceConfig = ixgo2.InstanceConfig{Stdout: &out, PrintToStdout: true, LookupEnv: func(k string) (string, bool) { return "fallback", k == "name" }}
			want := "fallback/private/private\n"
			if override {
				copy.InstanceConfig.Getenv = func(string) string { return "override" }
				want = "override/override/private\n"
			}
			if status, err := copy.RunMain(); err != nil || status != 0 || out.String() != want {
				t.Fatalf("run %v, %v: got %q, want %q", status, err, out.String(), want)
			}
		}
	}
}
