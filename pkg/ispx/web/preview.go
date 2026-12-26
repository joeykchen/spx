// Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
// Licensed under the Apache License, Version 2.0.

// Package web provides one process-wide SPX preview. The host supplies a
// loader for project sources or published bytecode when installing the bridge.
package web

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"

	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/pkg/ispx/internal/memfs"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

// The preview owns one engine session and one compiled project.
type session struct {
	mu          sync.Mutex
	load        Loader
	program     *ispx.Program
	done        chan struct{}
	requestExit func(int64)
}

var preview = session{requestExit: engine.RequestExit}

// Loader builds a program from the files supplied to Build. It may remove
// files that should be excluded from the game's resources.
type Loader func(files map[string][]byte) (*ispx.Program, error)

// Bytecode loads program.ixb with the supplied host bindings.
func Bytecode(register ...ispx.Registration) Loader {
	register = slices.Clone(register)
	return func(files map[string][]byte) (*ispx.Program, error) {
		data, ok := files["program.ixb"]
		if !ok {
			return nil, errors.New("ispx: project requires program.ixb")
		}
		delete(files, "program.ixb")
		return ispx.LoadBytecode(data, register...)
	}
}

// Init installs the Web bridge once. Pass compiler.New().Compile to edit
// sources, or [Bytecode] to load a precompiled project.
func Init(load Loader) error {
	if load == nil {
		return errors.New("ispx: nil project loader")
	}
	preview.mu.Lock()
	defer preview.mu.Unlock()
	if preview.load != nil {
		return errors.New("ispx: already initialized")
	}
	preview.load = load
	installBridge()
	return nil
}

// Build takes ownership of files. Failed edits invalidate the old entry point
// so a subsequent start cannot silently run an outdated game.
func Build(files map[string][]byte) error {
	return preview.build(files)
}

func (s *session) build(files memfs.FS) (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.load == nil {
		return errors.New("ispx: not initialized")
	}
	s.stopLocked()
	s.program = nil
	if err := files.Validate(); err != nil {
		return err
	}
	// ispx_build is synchronous. Surface loader panics to its JS error
	// wrapper without terminating the WebAssembly instance.
	defer func() {
		if cause := recover(); cause != nil {
			err = fmt.Errorf("ispx: build failed: %v", cause)
		}
	}()
	p, err := s.load(files)
	if err != nil {
		return err
	}
	if p == nil || p.Code == nil {
		return errors.New("ispx: loader returned no program")
	}
	p.Getenv = os.Getenv
	preparePreview(p)
	ispx.RegisterResources(files)
	s.program = p
	return nil
}

// Run executes the current game until the SPX engine releases its session.
// The asynchronous JS bridge reports panics and cancels input preparations.
func Run() (int, error) {
	return preview.run()
}

func (s *session) run() (int, error) {
	s.mu.Lock()
	if s.program == nil {
		s.mu.Unlock()
		return 1, errors.New("ispx: not built")
	}
	if s.runningLocked() {
		s.mu.Unlock()
		return 1, errors.New("ispx: already running")
	}
	done := make(chan struct{})
	s.done = done
	p := *s.program
	s.mu.Unlock()

	// Build and Shutdown can wait under the lock. Completion must therefore
	// signal without reacquiring it, including on a panic.
	defer close(done)

	// A Web run ends with engine teardown. Invalidate retained script
	// callbacks before a waiting Build or Shutdown observes completion.
	// Keep the wrapper local to this run. A loader can reuse its Program.
	var instance *ixgo2.Instance
	setup := p.OnInstance
	p.OnInstance = func(i *ixgo2.Instance) {
		instance = i
		if setup != nil {
			setup(i)
		}
	}
	defer func() {
		if instance != nil {
			instance.Abort()
		}
	}()
	return p.RunMain()
}

// Shutdown stops a running game and waits for engine teardown. The entry
// point remains available for another start with the same resources.
func Shutdown() error {
	preview.mu.Lock()
	defer preview.mu.Unlock()
	preview.stopLocked()
	return nil
}

func (s *session) runningLocked() bool {
	if s.done == nil {
		return false
	}
	select {
	case <-s.done:
		return false
	default:
		return true
	}
}

func (s *session) stopLocked() {
	if s.runningLocked() {
		s.requestExit(0)
		<-s.done
	}
}
