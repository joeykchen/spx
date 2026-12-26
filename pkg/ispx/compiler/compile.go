// Package compiler compiles SPX or XGo source projects into reusable runtime programs.
package compiler

import (
	"errors"
	"go/token"
	"io/fs"
	"maps"
	"slices"

	"github.com/goplus/spx/v4/pkg/ispx/internal/hostgen"
	hostrt "github.com/goplus/spx/v4/pkg/ispx/internal/hostgen/runtime"
	"github.com/goplus/spx/v4/pkg/ispx/internal/project"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
	"github.com/joeykchen/ixgo2/xgo"
)

const projectEntry = "main.spx"

// NewHost returns independent bindings and declarations for low-level XGo use.
// Most callers should use Compile with an optional WithExtension instead.
func NewHost() xgo.Host { return hostgen.NewHost() }

// Option configures a private host before the project is compiled.
type Option func(*xgo.Host) error

// WithBindings installs host implementations. Use [WithExtension] for
// libraries that also need package declarations and an implicit import.
func WithBindings(register ispx.Registration) Option {
	return func(h *xgo.Host) error {
		return project.Apply(h.Bindings, register)
	}
}

// WithHost adapts a registration function without adding an implicit import.
func WithHost(register func(*xgo.Host)) Option {
	return func(h *xgo.Host) error {
		if register == nil {
			return errors.New("ispx: nil host registration")
		}
		register(h)
		return nil
	}
}

// WithExtension registers a library and imports it in the game and its sprites.
// Plain XGo files can import the library explicitly.
func WithExtension(register func(*xgo.Host), alias, pkgPath string) Option {
	return WithCheckedExtension(WithHost(register), alias, pkgPath)
}

// WithCheckedExtension imports an extension only if its registration succeeds.
// Use it with ixgo2gen's RegisterChecked to reject duplicate packages and bindings.
func WithCheckedExtension(register func(*xgo.Host) error, alias, pkgPath string) Option {
	return func(h *xgo.Host) error {
		if pkgPath == "" || alias != "" && !token.IsIdentifier(alias) {
			return errors.New("ispx: expected a package path and an optional import name")
		}
		if register == nil {
			return errors.New("ispx: nil host registration")
		}
		if err := register(h); err != nil {
			return err
		}
		return h.Frontend.AddClassImport(projectEntry, alias, pkgPath)
	}
}

var (
	projectHost    = NewHost()
	procedureExits = project.ScopedExits(projectHost.Bindings)
)

// ReadFiles uses the default host's class rules from gox.mod. If an option
// changes file discovery, use [Open] to apply it before reading the directory.
func ReadFiles(dir fs.FS) (map[string][]byte, error) { return projectHost.ReadFiles(dir) }

// Open configures the host before discovering and compiling project files.
func Open(dir fs.FS, opts ...Option) (*ispx.Program, error) {
	if dir == nil {
		return nil, fs.ErrInvalid
	}
	return projectSource{dir: dir}.compile(opts, nil)
}

// Compile translates a project without starting the engine.
func Compile(files map[string][]byte, opts ...Option) (*ispx.Program, error) {
	return projectSource{files: files}.compile(opts, nil)
}

// Compiler reuses the last Program while the project's source is unchanged.
// Its zero value is ready for use. Use one Compiler per editing session and
// call it serially. Each RunMain or Instantiate still creates a fresh game.
type Compiler struct {
	opts    []Option
	program *ispx.Program
	matches func(map[string][]byte) bool
}

// New fixes the host options for an editing session.
func New(opts ...Option) *Compiler {
	return &Compiler{opts: slices.Clone(opts)}
}

// Compile returns the same Program, including its hooks, for asset-only edits.
// A failed compilation discards the previous program.
func (c *Compiler) Compile(files map[string][]byte) (*ispx.Program, error) {
	if c.program != nil && c.matches(files) {
		return c.program, nil
	}
	c.program, c.matches = nil, nil
	return projectSource{files: files}.compile(c.opts, c)
}

func prepare(h *xgo.Host, files map[string][]byte) error {
	_, game := files[projectEntry]
	_, xgoMain := files["main.xgo"]
	_, gopMain := files["main.gop"]
	if !game && !xgoMain && !gopMain {
		return errors.New("project requires main.spx, main.xgo or main.gop")
	}
	if game && h.Options.ScopedExits == nil {
		h.Options.ScopedExits = slices.Clone(procedureExits)
	}
	return nil
}

// Host options can add work classes. Use the same configured host for
// discovery, compilation and the editor's source snapshot.
type projectSource struct {
	dir   fs.FS
	files map[string][]byte
}

func (src projectSource) compile(opts []Option, cache *Compiler) (*ispx.Program, error) {
	p := new(ispx.Program)
	h, err := hostFor(p, opts...)
	if err != nil {
		return nil, err
	}
	files := src.files
	if src.dir != nil {
		files, err = h.ReadFiles(src.dir)
		if err != nil {
			return nil, err
		}
	}
	if err := prepare(h, files); err != nil {
		return nil, err
	}
	p.Code, err = h.Compile(files)
	if err != nil {
		return nil, err
	}
	if cache != nil {
		cache.matches, err = h.SourceMatcher(files)
		if err != nil {
			return nil, err
		}
		cache.program = p
	}
	return p, nil
}

// Return the same host pointer seen by extensions and their OnSource hooks.
func hostFor(p *ispx.Program, opts ...Option) (*xgo.Host, error) {
	h := projectHost
	if len(opts) == 0 {
		// Only os.Getenv varies between standard programs.
		h.Bindings = maps.Clone(h.Bindings)
	} else {
		h = h.Clone()
	}
	h.Bindings["os.Getenv"] = p.LookupEnv
	for _, opt := range opts {
		if opt == nil {
			return nil, errors.New("ispx: nil option")
		}
		if err := opt(&h); err != nil {
			return nil, err
		}
	}
	return &h, nil
}

// MarshalBytecode saves a published project. Both games and plain programs
// retain their launch entry. Games can also be instantiated by the host.
func MarshalBytecode(p *ispx.Program) ([]byte, error) {
	if !p.Code.HasFunction(hostrt.XgoNewGameEntry) {
		return ixgo2.MarshalEntryPoints(p.Code, "main")
	}
	return ixgo2.MarshalEntryPoints(p.Code, "main", hostrt.XgoNewGameEntry)
}
