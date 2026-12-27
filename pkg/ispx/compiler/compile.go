// Package compiler compiles SPX or XGo source projects into reusable runtime programs.
package compiler

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"go/token"
	"io/fs"
	"maps"
	"slices"
	"sync"

	"github.com/goplus/spx/v4/pkg/ispx/internal/hostgen"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	"github.com/joeykchen/ixgo2/xgo"
)

const projectEntry = "main.spx"

// NewHost returns independent bindings and declarations for low-level XGo use.
// Most callers should use Compile with an optional WithExtension instead.
func NewHost() xgo.Host {
	return hostgen.NewHost()
}

// Option configures a private host before the project is compiled.
type Option func(*xgo.Host) error

func (opt Option) apply(h *xgo.Host) error {
	if opt == nil {
		return errors.New("ispx: nil option")
	}
	return opt(h)
}

// WithBindings installs host implementations. Use [WithExtension] for
// libraries that also need package declarations and an implicit import.
func WithBindings(register ispx.Registration) Option {
	return func(h *xgo.Host) error {
		if register == nil {
			return errors.New("ispx: nil binding registration")
		}
		register(h.Bindings)
		return nil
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
func WithCheckedExtension(register Option, alias, pkgPath string) Option {
	return func(h *xgo.Host) error {
		// Custom callbacks can have side effects or change the class lookup.
		// Reject invalid arguments before invoking them, then use their lookup.
		if pkgPath == "" || alias != "" && !token.IsIdentifier(alias) {
			return errors.New("ispx: expected a package path and an optional import name")
		}
		if err := register.apply(h); err != nil {
			return err
		}
		return h.Frontend.AddClassImport(projectEntry, alias, pkgPath)
	}
}

// WithExtensionSpec installs a generated extension and its class import atomically.
// An empty alias uses the package name from its declarations.
func WithExtensionSpec(spec xgo.ExtensionSpec, alias string) Option {
	return func(h *xgo.Host) error {
		return h.RegisterClassExtension(projectEntry, alias, spec)
	}
}

// Do not construct the source host when only a published game is opened.
var projectHost = sync.OnceValue(func() *xgo.Host {
	h := NewHost()
	return &h
})

// ReadFiles uses the default host's class rules from gox.mod. If an option
// changes file discovery, use [Open] to apply it before reading the directory.
func ReadFiles(dir fs.FS) (map[string][]byte, error) { return projectHost().ReadFiles(dir) }

// Open configures the host before discovering and compiling project files.
func Open(dir fs.FS, opts ...Option) (*ispx.Program, error) {
	return open(dir, nil, opts)
}

// Compile translates a project without starting the engine.
func Compile(files map[string][]byte, opts ...Option) (*ispx.Program, error) {
	h, err := hostFor(opts...)
	if err != nil {
		return nil, err
	}
	return compile(h, files)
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
	if c.matches != nil && c.matches(files) {
		return c.program, nil
	}
	c.program, c.matches = nil, nil
	h, err := hostFor(c.opts...)
	if err != nil {
		return nil, err
	}
	if err := checkEntry(files); err != nil {
		return nil, err
	}
	code, match, err := h.CompileSnapshot(files)
	if err != nil {
		return nil, err
	}
	c.program, c.matches = &ispx.Program{Code: code}, match
	return c.program, nil
}

func checkEntry(files map[string][]byte) error {
	for _, name := range []string{projectEntry, "main.xgo", "main.gop"} {
		if _, ok := files[name]; ok {
			return nil
		}
	}
	return errors.New("project requires main.spx, main.xgo or main.gop")
}

func compile(h *xgo.Host, files map[string][]byte) (*ispx.Program, error) {
	if err := checkEntry(files); err != nil {
		return nil, err
	}
	code, err := h.Compile(files)
	if err != nil {
		return nil, err
	}
	return &ispx.Program{Code: code}, nil
}

// Return the same host pointer seen by extensions and their OnSource hooks.
func hostFor(opts ...Option) (*xgo.Host, error) {
	if len(opts) == 0 {
		return projectHost(), nil
	}
	h := projectHost().Clone()
	for _, opt := range opts {
		if err := opt.apply(&h); err != nil {
			return nil, err
		}
	}
	return &h, nil
}

// MarshalBytecode saves a published project. Both games and plain programs
// retain their launch entry. Games can also be instantiated by the host.
func MarshalBytecode(p *ispx.Program) ([]byte, error) {
	return hostgen.MarshalBytecode(p.Code)
}

// OpenForRelease fingerprints exactly the source files and API archive used
// by the configured compiler. It does not reread the project after compilation.
func OpenForRelease(dir fs.FS, m *ispx.Release, opts ...Option) (*ispx.Program, error) {
	if m == nil {
		return nil, fs.ErrInvalid
	}
	return open(dir, m, opts)
}

// Configure before discovery so extensions participate in file selection.
// Fingerprint the same input bytes before any compilation hook runs.
func open(dir fs.FS, m *ispx.Release, opts []Option) (*ispx.Program, error) {
	if dir == nil {
		return nil, fs.ErrInvalid
	}
	h, err := hostFor(opts...)
	if err != nil {
		return nil, err
	}
	files, err := h.ReadFiles(dir)
	if err != nil {
		return nil, err
	}
	if m == nil {
		return compile(h, files)
	}
	source, api := sourceDigest(files), sha256.Sum256(h.Frontend.API)
	p, err := compile(h, files)
	if err == nil {
		m.SourceSHA256, m.APISHA256 = source, fmt.Sprintf("%x", api)
	}
	return p, err
}

func sourceDigest(files map[string][]byte) string {
	h := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(h, "%q %x\n", name, sha256.Sum256(files[name]))
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
