// Package compiler compiles SPX or XGo source projects into reusable runtime programs.
package compiler

import (
	"errors"
	"io/fs"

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
type Option = xgo.Option

// WithBindings installs host implementations. Use [WithExtension] for
// libraries that also need package declarations and an implicit import.
func WithBindings(register ispx.Registration) Option {
	return xgo.WithBindings(register)
}

// WithHost adapts a registration function without adding an implicit import.
func WithHost(register func(*xgo.Host)) Option {
	return xgo.WithRegistration(register)
}

// WithExtension registers a library and imports it in the game and its sprites.
// Plain XGo files can import the library explicitly.
func WithExtension(register func(*xgo.Host), alias, pkgPath string) Option {
	return WithCheckedExtension(WithHost(register), alias, pkgPath)
}

// WithCheckedExtension imports an extension only if its registration succeeds.
// Use it with ixgo2gen's RegisterChecked to reject duplicate packages and bindings.
func WithCheckedExtension(register Option, alias, pkgPath string) Option {
	return xgo.WithClassImport(projectEntry, alias, pkgPath, register)
}

// WithExtensionSpec installs a generated extension and its class import atomically.
// An empty alias uses the package name from its declarations.
func WithExtensionSpec(spec xgo.ExtensionSpec, alias string) Option {
	return spec.ForClass(projectEntry, alias)
}

var source = xgo.Builder[*ispx.Program]{
	NewHost: hostgen.NewHost,
	Check:   checkEntry,
	Wrap:    ispx.NewProgram,
}

// ReadFiles selects entry files using the default project and class rules.
func ReadFiles(dir fs.FS) (map[string][]byte, error) { return source.ReadFiles(dir) }

// Open configures the host before discovering and compiling project files.
func Open(dir fs.FS, opts ...Option) (*ispx.Program, error) {
	return source.Open(dir, opts...)
}

// Compile translates a project without starting the engine.
func Compile(files map[string][]byte, opts ...Option) (*ispx.Program, error) {
	return source.Compile(files, opts...)
}

// Compiler reuses the last Program while the project's source is unchanged.
// Its zero value is ready for use. Use one Compiler per editing session and
// call it serially. Each RunMain or Instantiate still creates a fresh game.
type Compiler struct {
	editor *xgo.Editor[*ispx.Program]
}

// New fixes the host options for an editing session.
func New(opts ...Option) *Compiler {
	return &Compiler{editor: source.NewEditor(opts...)}
}

// Compile returns the same Program, including its hooks, for asset-only edits.
// A failed compilation discards the previous program.
func (c *Compiler) Compile(files map[string][]byte) (*ispx.Program, error) {
	if c.editor == nil {
		c.editor = source.NewEditor()
	}
	return c.editor.Compile(files)
}

func checkEntry(files map[string][]byte) error {
	for _, name := range []string{projectEntry, "main.xgo", "main.gop"} {
		if _, ok := files[name]; ok {
			return nil
		}
	}
	return errors.New("project requires main.spx, main.xgo or main.gop")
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
	p, inputs, err := source.OpenForRelease(dir, opts...)
	if err == nil {
		m.SourceSHA256, m.APISHA256 = inputs.SourceSHA256, inputs.APISHA256
	}
	return p, err
}
