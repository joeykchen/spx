// Package runtime runs SPX programs and loads published projects without the XGo compiler.
package runtime

import (
	"cmp"
	"errors"
	"io"

	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/pkg/ispx/classes"
	hostgen "github.com/goplus/spx/v4/pkg/ispx/internal/hostgen/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

// Program holds reusable script code. Instantiate creates a fresh game.
type Program struct {
	// Code is the linked program. Treat it as read-only after publication.
	Code *ixgo2.Program
	// InstanceConfig supplies streams and limits before each game or script initializes.
	// Set PrintToStdout to capture print, println and fmt.Print calls in Stdout.
	InstanceConfig ixgo2.InstanceConfig
	// PanicOutput overrides Stderr for structured panic logs. Without either,
	// PrintToStdout selects Stdout when available. Otherwise SPX uses its default logger.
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

// RunMain starts a fresh game or executes a plain XGo entry point. A desktop
// game continues to receive callbacks after main returns.
func (p *Program) RunMain() (int, error) {
	return p.runMain(false)
}

// RunSession runs a project whose callbacks must stop when main returns.
// It also aborts the instance if startup fails.
func (p *Program) RunSession() (int, error) {
	return p.runMain(true)
}

func (p *Program) runMain(abortOnReturn bool) (int, error) {
	i, err := p.newInstance()
	if err != nil {
		return 2, err
	}
	if abortOnReturn {
		defer i.Abort()
	}
	if err := p.initialize(i); err != nil {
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
	if err := p.initialize(i); err != nil {
		return nil, err
	}
	if i.Exited() {
		return nil, &ixgo2.ExitError{Code: i.ExitCode()}
	}
	return hostgen.XgoNewGame(i)
}

func (p *Program) newInstance() (*ixgo2.Instance, error) {
	cfg := p.InstanceConfig
	// Keep the historical Getenv override unless the caller opts into
	// the VM's private environment and fallback lookup.
	if p.Getenv != nil || cfg.Getenv == nil && cfg.Env == nil && cfg.LookupEnv == nil {
		cfg.Getenv = p.LookupEnv
	}
	return p.Code.Instantiate(cfg)
}

func (p *Program) initialize(i *ixgo2.Instance) error {
	cfg := &p.InstanceConfig
	report := logRuntimePanic
	out := cmp.Or(p.PanicOutput, cfg.Stderr)
	if out == nil && cfg.PrintToStdout {
		out = cfg.Stdout
	}
	if out != nil {
		report = newPanicHandler(out)
	}
	i.SetUnhandledPanic(report)
	i.SetCallbackYield(4096, engine.CheckScriptBudget)
	if after := p.AfterMethod; after != nil {
		i.SetFuncHookFor(p.WatchMethods, nil, func(info ixgo2.DebugInfo) { after(info.Function) })
	}
	if p.OnInstance != nil {
		p.OnInstance(i)
	}
	return i.RunInit()
}

// EntryPoints returns the launch functions to retain for this project.
func (p *Program) EntryPoints() []string {
	return hostgen.EntryPoints(p.Code)
}
