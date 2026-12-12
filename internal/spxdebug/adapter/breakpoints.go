// SPDX-License-Identifier: Apache-2.0

package adapter

import (
	"cmp"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/go-dap"
	"github.com/goplus/spx/v4/internal/base/fileutil"
)

// Breakpoints in one engine source, keyed by editor path and one-based line.
type fileBreakpoints map[string]map[int]int

func (s *session) setBreakpoints(q *dap.SetBreakpointsRequest) {
	if q.Arguments.Source.Path == "" || s.config.Mode == "" {
		s.reject(q, "Breakpoints need a file path and a launched or attached project")
		return
	}
	editorPath, err := fileutil.AbsFrom(s.editorProject, q.Arguments.Source.Path)
	if err != nil {
		s.reject(q, err.Error())
		return
	}
	path, inside := s.breakpointPath(editorPath)
	// A file link may have moved or disappeared since its previous request.
	for oldPath, file := range s.breakpoints {
		if (!inside || oldPath != path) && file[editorPath] != nil {
			s.updateBreakpoints(oldPath, editorPath, nil)
		}
	}
	editor := source(editorPath)
	requested := q.Arguments.Breakpoints
	if requested == nil {
		requested = make([]dap.SourceBreakpoint, len(q.Arguments.Lines))
		for i, line := range q.Arguments.Lines {
			requested[i].Line = line
		}
	}
	result := make([]dap.Breakpoint, len(requested))
	previous := s.breakpoints[path][editorPath]
	fresh := make(map[int]int, len(requested))
	goSource := filepath.Ext(editorPath) == ".go"
	for i, r := range requested {
		line := r.Line + s.lineOffset
		var rejection string
		switch {
		case line < 1:
			rejection = "Line is outside the source file"
		case goSource:
			rejection = "Go host breakpoints use a native debugger. In VS Code, run SPX: Attach to Go Host."
		case !inside:
			rejection = "Cannot resolve this script source in the debugged project"
		case r.Condition != "" || r.HitCondition != "" || r.LogMessage != "":
			rejection = "SPX supports unconditional line breakpoints"
		}
		if rejection != "" {
			result[i] = dap.Breakpoint{Line: r.Line, Source: &editor, Message: rejection}
			continue
		}
		id := cmp.Or(fresh[line], previous[line])
		if id == 0 {
			s.nextBreakpoint++
			id = s.nextBreakpoint
		}
		fresh[line] = id
		result[i] = s.breakpoint(path, &editor, line, id)
	}
	// Reverification can change the response without changing the lines
	// sent to the engine. Avoid rebuilding the union of every editor alias.
	if inside && !maps.Equal(previous, fresh) {
		s.updateBreakpoints(path, editorPath, fresh)
	}
	s.respond(q, &dap.SetBreakpointsResponse{Body: dap.SetBreakpointsResponseBody{Breakpoints: result}})
}

// Requests and reload events report the same editor location and verification.
func (s *session) breakpoint(path string, editor *dap.Source, line, id int) dap.Breakpoint {
	message := s.locations.breakpointMessage(path, line)
	return dap.Breakpoint{
		Id: id, Source: editor, Line: line - s.lineOffset,
		Verified: message == "", Message: message,
	}
}

func (s *session) updateBreakpoints(path, editorPath string, points map[int]int) {
	file := s.breakpoints[path]
	if len(points) == 0 {
		delete(file, editorPath)
		if len(file) == 0 {
			delete(s.breakpoints, path)
		}
	} else {
		if file == nil {
			file = make(fileBreakpoints)
			s.breakpoints[path] = file
		}
		file[editorPath] = points
	}
	var lines []int
	for _, points := range file {
		lines = slices.AppendSeq(lines, maps.Keys(points))
	}
	slices.Sort(lines)
	s.backend.SetBreakpoints(path, slices.Compact(lines))
}

// A nil table is waiting for the script to load. A bound table verifies
// exactly those statements retained in the compiled program.
func (lines executableLines) breakpointMessage(path string, line int) string {
	if lines == nil {
		return "Waiting for script to load"
	}
	if _, exists := slices.BinarySearch(lines[path], line); !exists {
		return "No executable script expression on this line"
	}
	return ""
}

func (s *session) setLocations(locations executableLines) {
	previous := s.locations
	s.locations = locations
	sameLoadState := (previous == nil) == (locations == nil)
	for path, file := range s.breakpoints {
		if sameLoadState && slices.Equal(previous[path], locations[path]) {
			continue
		}
		for editorPath, points := range file {
			editor := source(editorPath)
			for line, id := range points {
				bp := s.breakpoint(path, &editor, line, id)
				if bp.Message != previous.breakpointMessage(path, line) {
					s.event("breakpoint", &dap.BreakpointEvent{Body: dap.BreakpointEventBody{Reason: "changed", Breakpoint: bp}})
				}
			}
		}
	}
}

func (file fileBreakpoints) hitIDs(line int) []int {
	var ids []int
	for _, points := range file {
		if id, ok := points[line]; ok {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

func (s *session) frameSource(path string, line int) *dap.Source {
	projectPath := path
	if s.editorProject != s.config.Project {
		if rel, err := filepath.Rel(s.config.Project, path); err == nil && filepath.IsLocal(rel) {
			// rel is local, so it stays on the editor project's volume.
			projectPath, _ = fileutil.AbsFrom(s.editorProject, rel)
		}
	}

	// Prefer the editor with a breakpoint on this line. An older alias can
	// disappear or point elsewhere when the client restarts the project.
	var fallback, match string
	var firstID int
	for editor, points := range s.breakpoints[path] {
		if editor != path && editor != projectPath {
			if resolved, inside := s.breakpointPath(editor); !inside || resolved != path {
				continue
			}
		}
		if fallback == "" || editor < fallback {
			fallback = editor
		}
		if id := points[line]; id != 0 && (firstID == 0 || id < firstID) {
			match, firstID = editor, id
		}
	}
	editor := source(cmp.Or(match, fallback, projectPath))
	return &editor
}

// XGo assigns an in-project source its directory entry name, even when the
// entry itself is a symlink. Follow editor-only links until reaching that name.
func (s *session) breakpointPath(editor string) (string, bool) {
	var entry string
	path := editor
	for hops := range 255 { // bound cyclic editor links
		dir, base := filepath.Split(path)
		resolved, err := filepath.EvalSymlinks(dir)
		if err == nil {
			dir = resolved
		} else if hops > 0 || !os.IsNotExist(err) || strings.Contains(filepath.ToSlash(dir), "/../") {
			break // A missing directory before ".." cannot be canceled lexically.
		}
		path = filepath.Join(dir, base)
		if dir != s.config.Project && strings.EqualFold(dir, s.config.Project) && sameDirectory(dir, s.config.Project) {
			path = filepath.Join(s.config.Project, base)
		}
		inside := fileutil.IsWithinRoot(path, s.config.Project)
		if entry == "" && inside {
			entry = path
		}
		next, err := os.Readlink(path)
		if err != nil {
			if !inside || hops > 0 && os.IsNotExist(err) {
				break
			}
			return scriptSpelling(entry), true
		}
		path, err = fileutil.AbsFrom(dir, next)
		if err != nil {
			break
		}
	}
	return editor, false
}

func sameDirectory(a, b string) bool {
	first, e1 := os.Stat(a)
	second, e2 := os.Stat(b)
	return e1 == nil && e2 == nil && os.SameFile(first, second)
}

// XGo uses the spelling returned by ReadDir. Correct a case variant only if
// the filesystem identifies it as the same entry, including for a file symlink.
func scriptSpelling(path string) string {
	dir, base := filepath.Dir(path), filepath.Base(path)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() == base {
			return path
		}
	}
	info, err := os.Lstat(path)
	if err == nil {
		for _, e := range entries {
			if strings.EqualFold(e.Name(), base) {
				if actual, err := e.Info(); err == nil && os.SameFile(info, actual) {
					return filepath.Join(dir, e.Name())
				}
			}
		}
	}
	return path
}

func (s *session) setProject(editorPath string) {
	s.editorProject, s.config.Project = editorPath, realDir(editorPath)
}

// The CLI resolves symlinks before starting the engine. Normalize the directory
// for identity but retain the editor's original path in DAP source responses.
func realDir(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	}
	return dir
}

func source(path string) dap.Source { return dap.Source{Path: path, Name: filepath.Base(path)} }
