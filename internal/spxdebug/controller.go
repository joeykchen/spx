// SPDX-License-Identifier: Apache-2.0

package spxdebug

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Controller retains editor breakpoints across engine restarts. Its zero value
// is ready to use. Each Serve call connects one engine to this controller.
type Controller struct {
	mu          sync.Mutex
	breakpoints map[string][]int
	active      *bridgeSession
}

// Each engine gets a fresh command queue and negotiates its own capabilities.
type bridgeSession struct {
	project       string
	events        Events
	supportsStep  bool
	supportsPause bool

	// Coalesce updates and always send the latest snapshot before resuming.
	changed            chan struct{}
	breakpointsChanged bool
	resume             string
	pause              bool
}

func (c *Controller) SetBreakpoints(path string, lines []int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if slices.Equal(c.breakpoints[path], lines) {
		return
	}
	if len(lines) == 0 {
		delete(c.breakpoints, path)
	} else {
		if c.breakpoints == nil {
			c.breakpoints = make(map[string][]int)
		}
		c.breakpoints[path] = slices.Clone(lines)
	}
	if c.active != nil {
		c.active.breakpointsChanged = true
		c.active.notify()
	}
}

// Pause queues a one-shot request after any pending resume or step.
func (c *Controller) Pause() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active == nil {
		return errors.New("the script debugger is disconnected")
	}
	if !c.active.supportsPause {
		return errors.New("reinstall the SPX CLI and native runtime bridge together to enable pause")
	}
	c.active.pause = true
	c.active.notify()
	return nil
}

func (c *Controller) Resume(action string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.active == nil:
		return errors.New("the script debugger is disconnected")
	case !IsResume(action):
		return fmt.Errorf("unknown script resume command %q", action)
	case action != Continue && !c.active.supportsStep:
		return errors.New("this native runtime bridge only supports continue; reinstall the SPX CLI and runtime bridge together to enable stepping")
	case c.active.resume != "":
		return errors.New("a script resume command is already pending")
	}
	// A breakpoint may have satisfied a pause before it was written.
	c.active.pause = false
	c.active.resume = action
	c.active.notify()
	return nil
}

// Serve accepts a matching native bridge, closing the listener once connected.
// The result distinguishes an engine that exited before its hello from one that
// finished running scripts. Cancellation interrupts both Accept and socket I/O.
func (c *Controller) Serve(ctx, editor context.Context, ln *net.TCPListener, token, project string, events Events) (connected bool, err error) {
	defer ln.Close()
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()
	session := &bridgeSession{project: project, events: events}
	for {
		conn, err := ln.Accept()
		if errors.Is(err, os.ErrDeadlineExceeded) && ctx.Err() == nil {
			if err := ln.SetDeadline(time.Time{}); err != nil {
				return false, err
			}
			if editor.Err() == nil {
				events.Output("console", "Still waiting for the script debugger. Continue the Go host if it is paused, or check that the native runtime bridge matches the SPX CLI.\n")
			}
			continue
		}
		if err != nil {
			return false, fmt.Errorf("waiting for the script debugger (use a matching native runtime bridge): %w", err)
		}
		connected, err := c.servePeer(ctx, editor, conn, ln, token, session)
		if connected || err != nil {
			return connected, err
		}
	}
}

func (c *Controller) servePeer(ctx, editor context.Context, conn net.Conn, ln net.Listener, token string, session *bridgeSession) (bool, error) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	dec := json.NewDecoder(conn)
	var hello Message
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := dec.Decode(&hello); err != nil || hello.Type != Hello || hello.Token != token {
		return false, nil
	}
	conn.SetReadDeadline(time.Time{})
	ln.Close()
	session.supportsStep = hello.SupportsStep
	session.supportsPause = hello.SupportsPause
	return true, c.exchange(ctx, editor, conn, dec, session)
}

// Register the session and capture its first snapshot under the same lock so
// a concurrent breakpoint edit is either in the snapshot or queued for delivery.
func (c *Controller) attach(editor context.Context, session *bridgeSession) (Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active != nil {
		return Message{}, errors.New("a script debugger is already connected")
	}
	session.changed = make(chan struct{}, 1)
	c.active = session
	if editor.Err() != nil {
		return Message{Type: Breakpoints}, nil
	}
	return c.snapshotLocked(), nil
}

func (c *Controller) detach() {
	c.mu.Lock()
	c.active = nil
	c.mu.Unlock()
}

func (c *Controller) exchange(ctx, editor context.Context, conn net.Conn, dec *json.Decoder, session *bridgeSession) error {
	initial, err := c.attach(editor, session)
	if err != nil {
		return err
	}
	defer c.detach()

	// Even after an early editor disconnect the native probe needs its first
	// snapshot to finish startup. After that, EOF releases old and new probes.
	enc := json.NewEncoder(conn)
	if err := enc.Encode(initial); err != nil {
		return err
	}
	closeOnDetach := context.AfterFunc(editor, func() { conn.Close() })
	defer closeOnDetach()
	ctx, cancel := context.WithCancel(ctx)
	written := make(chan error, 1)
	go func() {
		err := c.writeCommands(ctx, enc, session.changed)
		conn.Close() // Wake the reader on cancellation or a failed write.
		written <- err
	}()
	err = readEvents(dec, session.project, session.events)
	cancel()
	conn.Close() // Interrupt a write even if the peer never reads its commands.
	writeErr := <-written
	if errors.Is(err, net.ErrClosed) && writeErr != nil {
		return writeErr
	}
	return err
}

func (c *Controller) writeCommands(ctx context.Context, enc *json.Encoder, changed <-chan struct{}) error {
	var batch []Message
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
		batch = c.takeCommands(batch[:0])
		for i := range batch {
			if err := enc.Encode(&batch[i]); err != nil {
				return err
			}
		}
		clear(batch) // Release the breakpoint snapshot while the writer is idle.
	}
}

// Send breakpoint edits (including a cleared last breakpoint) before resume.
func (c *Controller) takeCommands(batch []Message) []Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	commands := c.active
	if commands.breakpointsChanged {
		batch = append(batch, c.snapshotLocked())
		commands.breakpointsChanged = false
	}
	if commands.resume != "" {
		batch = append(batch, Message{Type: commands.resume})
		commands.resume = ""
	}
	if commands.pause {
		batch = append(batch, Message{Type: Pause})
		commands.pause = false
	}
	return batch
}

func (c *Controller) snapshotLocked() Message {
	points := make(map[string][]int)
	for path, lines := range c.breakpoints {
		if rel, err := filepath.Rel(c.active.project, path); err == nil && filepath.IsLocal(rel) {
			points[filepath.ToSlash(rel)] = lines
		}
	}
	return Message{Type: Breakpoints, Breakpoints: points}
}

func (b *bridgeSession) notify() {
	select {
	case b.changed <- struct{}{}:
	default:
	}
}

type wireEvent struct {
	Message
	Frame // Older bridges put the single stopped frame at the top level.
}

func readEvents(dec *json.Decoder, project string, events Events) error {
	for {
		var msg wireEvent
		if err := dec.Decode(&msg); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		switch msg.Type {
		case Locations:
			events.Loaded(msg.resolveLocations(project))
		case Stopped:
			stop, err := msg.resolveStop(project)
			if err != nil {
				return err
			}
			events.Stopped(stop)
		default:
			return fmt.Errorf("unexpected script debugger event %q", msg.Type)
		}
	}
}

// Skip unrelated location entries. A stop needs a valid path for every frame.
func (msg *wireEvent) resolveLocations(project string) map[string][]int {
	locations := make(map[string][]int, len(msg.Locations))
	for file, lines := range msg.Locations {
		if path, ok := sourcePath(project, file); ok {
			// Different wire names can resolve to the same project file.
			if previous, exists := locations[path]; exists {
				lines = append(previous, lines...)
				slices.Sort(lines)
				lines = slices.Compact(lines)
			}
			locations[path] = lines
		}
	}
	return locations
}

func (msg *wireEvent) resolveStop(project string) (Stop, error) {
	if len(msg.Frames) == 0 {
		if msg.Source == "" || msg.Line < 1 {
			return Stop{}, errors.New("script debugger stop has no frames. Rebuild the CLI and native bridge together")
		}
		msg.Frames = []Frame{msg.Frame}
	}
	for i, frame := range msg.Frames {
		path, ok := sourcePath(project, frame.Source)
		if !ok {
			return Stop{}, fmt.Errorf("invalid script source %q", frame.Source)
		}
		if frame.Line < 1 {
			return Stop{}, fmt.Errorf("invalid script line %d in %q", frame.Line, frame.Source)
		}
		msg.Frames[i].Source = path
	}
	if msg.Reason == "" {
		msg.Reason = "breakpoint"
	}
	return msg.Stop, nil
}

func sourcePath(project, wirePath string) (string, bool) {
	path := filepath.FromSlash(wirePath)
	if !filepath.IsLocal(path) {
		return "", false
	}
	return filepath.Join(project, path), true
}
