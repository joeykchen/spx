// Package ispx runs trusted SPX projects from an fs.FS. Use the compiler
// subpackage for source-only hosts, or runtime for a player that omits the
// compiler. The native and web subpackages handle engine-specific startup.
package ispx

import (
	"errors"
	"io/fs"

	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	"github.com/goplus/spx/v4/pkg/ispx/runtime"
)

// Run opens a project, mounts its resources and starts a fresh game or
// plain XGo program. The SPX resource mount is process-wide. Run projects
// serially and keep dir open while the engine may still use its resources.
func Run(dir fs.FS) (int, error) {
	p, err := Open(dir)
	if err != nil {
		return 2, err
	}
	runtime.RegisterResources(dir)
	return p.RunMain()
}

// Open selects the published project when a manifest or image is present,
// otherwise it compiles sources. A broken publication never falls back to
// source. Open runs no script code and does not change the resource mount.
func Open(dir fs.FS) (*runtime.Program, error) {
	if dir == nil {
		return nil, fs.ErrInvalid
	}
	// Check for the sidecar first so an incomplete pair cannot be mistaken
	// for either a legacy image or a source project.
	for _, name := range [...]string{runtime.ManifestFile, runtime.BytecodeFile} {
		_, err := fs.Lstat(dir, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if name == runtime.ManifestFile {
			return (runtime.ReleaseHost{}).Open(dir)
		}
		return runtime.Open(dir)
	}
	return compiler.Open(dir)
}
