/*
 * Copyright (c) 2021 The XGo Authors (xgo.dev). All rights reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package memfs

import (
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"
)

const (
	fileMode = fs.FileMode(0o444)
	dirMode  = fs.FileMode(0o444) | fs.ModeDir
)

// FS is a read-only filesystem backed by the caller's files.
// Call Validate before mounting a new file map.
type FS map[string][]byte

// Validate rejects a file that also names the root or a parent directory.
func (f FS) Validate() error {
	conflict := func(name string) error {
		return fmt.Errorf("%w: %q is both a file and a directory", fs.ErrInvalid, name)
	}
	if _, file := f["."]; file {
		return conflict(".")
	}
	for name := range f {
		for i := 1; i < len(name); i++ {
			if name[i] != '/' {
				continue
			}
			if _, file := f[name[:i]]; file {
				return conflict(name[:i])
			}
		}
	}
	return nil
}

type file struct {
	fileInfo
	data []byte
}

type dir struct {
	fileInfo
	fsys    FS
	entries []fs.DirEntry
}

type fileInfo struct {
	name string
	size int64
	mode fs.FileMode
}

func (f FS) lookup(op, name string) (fileInfo, []byte, error) {
	if !fs.ValidPath(name) {
		return fileInfo{}, nil, &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	if data, ok := f[name]; ok {
		return fileInfo{name, int64(len(data)), fileMode}, data, nil
	}
	if f.hasDir(name) {
		return fileInfo{name, 0, dirMode}, nil, nil
	}
	return fileInfo{}, nil, &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
}

func (f FS) Open(name string) (fs.File, error) {
	info, data, err := f.lookup("open", name)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return &dir{fileInfo: info, fsys: f}, nil
	}
	return &file{info, data}, nil
}

func (f FS) Stat(name string) (fs.FileInfo, error) {
	info, _, err := f.lookup("stat", name)
	if err != nil {
		return nil, err
	}
	return &info, nil
}

// ReadDir implements [fs.ReadDirFS].
func (f FS) ReadDir(name string) ([]fs.DirEntry, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
	}

	prefix := ""
	if name != "." {
		prefix = name + "/"
	}

	entries := make(map[string]*fileInfo)
	for p, data := range f {
		after, ok := strings.CutPrefix(p, prefix)
		if !ok {
			continue
		}
		child, _, directory := strings.Cut(after, "/")
		if child == "" {
			continue
		}
		info := entries[child]
		if info == nil {
			info = &fileInfo{child, int64(len(data)), fileMode}
			entries[child] = info
		}
		if directory {
			info.mode, info.size = dirMode, 0
		}
	}
	if name != "." && len(entries) == 0 {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	result := make([]fs.DirEntry, 0, len(entries))
	for _, info := range entries {
		result = append(result, info)
	}
	slices.SortFunc(result, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return result, nil
}

// hasDir reports whether name exists as a directory.
func (f FS) hasDir(name string) bool {
	if name == "." {
		return true
	}
	prefix := name + "/"
	for p := range f {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

func (f *file) Read(b []byte) (int, error) {
	if len(f.data) == 0 {
		return 0, io.EOF
	}
	n := copy(b, f.data)
	f.data = f.data[n:]
	return n, nil
}

func (d *dir) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.name, Err: fs.ErrInvalid}
}

// ReadDir implements [fs.ReadDirFile].
func (d *dir) ReadDir(n int) ([]fs.DirEntry, error) {
	if d.entries == nil {
		entries, err := d.fsys.ReadDir(d.name)
		if err != nil {
			return nil, err
		}
		d.entries = entries
	}

	if n > 0 && len(d.entries) == 0 {
		return nil, io.EOF
	}
	if n <= 0 || n > len(d.entries) {
		n = len(d.entries)
	}
	// Appending to a returned page must not overwrite the next page.
	entries := d.entries[:n:n]
	d.entries = d.entries[n:]
	return entries, nil
}

// Return a snapshot so keeping metadata does not retain an open directory's FS.
func (fi fileInfo) Stat() (fs.FileInfo, error)  { return &fi, nil }
func (fi *fileInfo) Close() error               { return nil }
func (fi *fileInfo) Info() (fs.FileInfo, error) { return fi, nil }
func (fi *fileInfo) Type() fs.FileMode          { return fi.mode.Type() }
func (fi *fileInfo) Name() string               { return path.Base(fi.name) }
func (fi *fileInfo) Size() int64                { return fi.size }
func (fi *fileInfo) Mode() fs.FileMode          { return fi.mode }
func (fi *fileInfo) ModTime() time.Time         { return time.Unix(0, 0) }
func (fi *fileInfo) IsDir() bool                { return fi.mode.IsDir() }
func (fi *fileInfo) Sys() any                   { return nil }
