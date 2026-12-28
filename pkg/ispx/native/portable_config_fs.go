//go:build !js || !wasm

/*
 * Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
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

package native

import (
	"bytes"
	"io"
	"io/fs"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// portableConfigFS replaces the project .config with the validated snapshot.
// When the snapshot is absent, it hides a project .config instead.
type portableConfigFS struct {
	base fs.FS
	portableConfigOverlay
}

// fs.Lstat only preserves link metadata when the whole interface is present.
var _ fs.ReadLinkFS = (*portableConfigFS)(nil)

type portableConfigRoot struct {
	fs.File
	mu        sync.Mutex
	overlay   *portableConfigFS // cleared after the first read of this handle
	remaining []fs.DirEntry
	err       error
}

type portableConfigFile struct {
	*bytes.Reader
}

type portableConfigInfo struct {
	size int64
}

func (f *portableConfigFS) Open(name string) (fs.File, error) {
	if isPortableConfigPath(name) {
		if !isPortableConfigName(name) || !f.present {
			return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
		}
		return &portableConfigFile{bytes.NewReader(f.data)}, nil
	}
	file, err := f.base.Open(name)
	if err != nil {
		return nil, err
	}
	if name == "." {
		return &portableConfigRoot{File: file, overlay: f}, nil
	}
	return file, nil
}

func (f *portableConfigFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if isPortableConfigPath(name) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	entries, err := fs.ReadDir(f.base, name)
	return f.overlayEntries(name, entries, err)
}

func (f *portableConfigFS) Lstat(name string) (fs.FileInfo, error) {
	if isPortableConfigPath(name) {
		return fs.Stat(f, name)
	}
	return fs.Lstat(f.base, name)
}

func (f *portableConfigFS) ReadLink(name string) (string, error) {
	if !isPortableConfigPath(name) {
		return fs.ReadLink(f.base, name)
	}
	err := fs.ErrNotExist
	if f.present && isPortableConfigName(name) {
		err = fs.ErrInvalid // The snapshot is a regular file.
	}
	return "", &fs.PathError{Op: "readlink", Path: name, Err: err}
}

func (f *portableConfigFS) readRoot(file fs.File) ([]fs.DirEntry, error) {
	directory, ok := file.(fs.ReadDirFile)
	if !ok {
		return nil, &fs.PathError{Op: "readdir", Path: ".", Err: fs.ErrInvalid}
	}
	entries, err := directory.ReadDir(-1)
	return f.overlayEntries(".", entries, err)
}

func (f *portableConfigRoot) ReadDir(n int) ([]fs.DirEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.overlay != nil {
		f.remaining, f.err = f.overlay.readRoot(f.File)
		f.overlay = nil
	}
	if f.err != nil {
		return nil, f.err
	}
	entries := f.remaining
	if n > 0 && n < len(entries) {
		// A caller may append to its page while this handle serves the remainder.
		f.remaining = entries[n:]
		return entries[:n:n], nil
	}
	f.remaining = nil
	if n > len(entries) {
		return entries, io.EOF
	}
	return entries, nil
}

func (f *portableConfigFile) Close() error { return nil }

func (f *portableConfigFile) Stat() (fs.FileInfo, error) {
	return portableConfigInfo{size: f.Size()}, nil
}

func (portableConfigInfo) Name() string { return ".config" }

func (i portableConfigInfo) Size() int64 { return i.size }

func (portableConfigInfo) Mode() fs.FileMode { return 0o444 }

func (portableConfigInfo) ModTime() time.Time { return time.Time{} }

func (portableConfigInfo) IsDir() bool { return false }

func (portableConfigInfo) Sys() any { return nil }

func (f *portableConfigFS) overlayEntries(name string, entries []fs.DirEntry, err error) ([]fs.DirEntry, error) {
	if err != nil {
		return nil, err
	}
	if name != "." {
		return entries, nil
	}
	result := make([]fs.DirEntry, 0, len(entries)+1)
	for _, entry := range entries {
		if isPortableConfigName(entry.Name()) {
			continue
		}
		result = append(result, entry)
	}
	if f.present {
		result = append(result, fs.FileInfoToDirEntry(portableConfigInfo{size: int64(len(f.data))}))
	}
	slices.SortFunc(result, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return result, nil
}

func newPortableConfigFS(base fs.FS, overlay *portableConfigOverlay) *portableConfigFS {
	return &portableConfigFS{base: base, portableConfigOverlay: *overlay}
}

func isPortableConfigPath(name string) bool {
	first, _, _ := strings.Cut(name, "/")
	return isPortableConfigName(first)
}

func isPortableConfigName(name string) bool {
	return name == ".config" || (runtime.GOOS == "windows" && strings.EqualFold(name, ".config"))
}
