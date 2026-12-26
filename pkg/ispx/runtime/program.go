// Package runtime runs SPX programs and loads published projects without the XGo compiler.
package runtime

import (
	"errors"
	"io"
	"io/fs"
	"sync"

	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/pkg/ispx/classes"
	hostgen "github.com/goplus/spx/v4/pkg/ispx/internal/hostgen/runtime"
	"github.com/goplus/spx/v4/pkg/ispx/internal/project"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

// Program holds reusable script code. Instantiate creates a fresh game.
type Program struct {
	// Code is the linked program. Treat it as read-only after publication.
	Code *ixgo2.Program
	// PanicOutput optionally redirects structured script panic logs.
	PanicOutput io.Writer
	// OnInstance runs after the default hooks are installed and before
	// package initialization. It can replace any of these hooks.
	OnInstance   func(*ixgo2.Instance)
	Getenv       func(string) string
	AfterMethod  func(string)
	WatchMethods []string
}

// LookupEnv resolves a script environment variable at execution time.
func (p *Program) LookupEnv(key string) string {
	if p.Getenv == nil {
		return ""
	}
	return p.Getenv(key)
}

// RunMain starts a fresh game or executes a plain XGo entry point.
func (p *Program) RunMain() (int, error) {
	i, err := p.newInstance()
	if err != nil {
		return 2, err
	}
	return i.RunMain()
}

// Instantiate creates an SPX game. Plain XGo programs use RunMain.
// If initialization exits, it returns an *ixgo2.ExitError even for os.Exit(0).
func (p *Program) Instantiate() (*classes.Game, error) {
	if !p.Code.HasFunction(hostgen.XgoNewGameEntry) {
		return nil, errors.New("plain XGo program has no game instance")
	}
	i, err := p.newInstance()
	if err != nil {
		return nil, err
	}
	if i.Exited() {
		return nil, &ixgo2.ExitError{Code: i.ExitCode()}
	}
	return hostgen.XgoNewGame(i)
}

func (p *Program) newInstance() (*ixgo2.Instance, error) {
	i, err := p.Code.Instantiate(ixgo2.InstanceConfig{})
	if err != nil {
		return nil, err
	}
	report := logRuntimePanic
	if p.PanicOutput != nil {
		report = newPanicHandler(p.PanicOutput)
	}
	i.SetUnhandledPanic(report)
	i.SetCallbackYield(4096, engine.CheckScriptBudget)
	if after := p.AfterMethod; after != nil {
		i.SetFuncHookFor(p.WatchMethods, nil, func(info ixgo2.DebugInfo) { after(info.Function) })
	}
	if p.OnInstance != nil {
		p.OnInstance(i)
	}
	if err := i.RunInit(); err != nil {
		return nil, err
	}
	return i, nil
}

// Registration installs host implementations in a project's private bindings.
type Registration = func(ixgo2.Bindings)

// Source-only hosts never need the bytecode binding table.
var bytecodeHost = sync.OnceValues(func() (ixgo2.Bindings, ixgo2.LoadOptions) {
	b := hostgen.Bindings()
	return b, ixgo2.LoadOptions{ScopedExits: project.ScopedExits(b)}
})

// Open reads the published program.ixb without opening source files.
func Open(dir fs.FS, register ...Registration) (*Program, error) {
	if dir == nil {
		return nil, fs.ErrInvalid
	}
	data, err := fs.ReadFile(dir, "program.ixb")
	if err != nil {
		return nil, err
	}
	return LoadBytecode(data, register...)
}

// LoadBytecode links a trusted precompiled project. Registrations
// add host implementations for imports resolved by the offline compiler.
func LoadBytecode(image []byte, register ...Registration) (*Program, error) {
	p := new(Program)
	defaults, opts := bytecodeHost()
	bindings := defaults.Clone()
	bindings["os.Getenv"] = p.LookupEnv
	for _, add := range register {
		if err := project.Apply(bindings, add); err != nil {
			return nil, err
		}
	}
	code, err := opts.LoadBytecode(image, bindings)
	if err != nil {
		return nil, err
	}
	p.Code = code
	return p, nil
}
