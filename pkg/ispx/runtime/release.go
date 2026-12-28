package runtime

import (
	"io/fs"

	hostgen "github.com/goplus/spx/v4/pkg/ispx/internal/hostgen/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
	"github.com/joeykchen/ixgo2/runtime/bundle"
)

// Standard project filenames used by the compiler and both players.
const (
	BytecodeFile = bundle.BytecodeFile
	ManifestFile = bundle.ManifestFile
)

// Registration installs host implementations in a project's private bindings.
type Registration = func(ixgo2.Bindings)

// Release is the program.ixb.json sidecar.
type Release = bundle.Release

// ReleaseHost links releases with the SPX resource and tool policy.
// Use NewReleaseHost to install the generated runtime and program hooks.
type ReleaseHost = bundle.Loader[*Program]

// NewReleaseHost selects both generated extensions and their adapter revisions.
func NewReleaseHost(specs ...ixgo2.ExtensionSpec) ReleaseHost {
	return ReleaseHost{
		Host: hostgen.NewHost(specs...),
		Wrap: NewProgram,
		Spec: bundle.Spec{
			Name:          "spx",
			Resources:     &bundle.Resources{Root: "assets", SkipHidden: true},
			RequiredTools: []string{"go", "xgo", "ixgo2", "ixgo2gen", "engine", "spx"},
		},
	}
}

// Open checks the release sidecar and assets if present. A standalone
// program.ixb must use the current image format.
func Open(dir fs.FS, register ...Registration) (*Program, error) {
	h := NewReleaseHost()
	h.Registrations = register
	return h.OpenProject(dir, nil)
}

// LoadBytecode links a trusted precompiled project.
func LoadBytecode(image []byte, register ...Registration) (*Program, error) {
	h := NewReleaseHost()
	h.Registrations = register
	return h.LoadBytecode(image)
}
