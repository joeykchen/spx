// SPDX-License-Identifier: Apache-2.0

// Package probe connects the native ixgo interpreter to a local SPX debug adapter.
package probe

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/goplus/ixgo/xgodebug"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/spxdebug"
	"github.com/goplus/spx/v4/internal/spxproject"
)

const transportTimeout = 5 * time.Second

// Client implements ispx.ScriptDebugger and sends interpreter events to SPX.
// Losing the editor connection resumes the game.
type Client struct {
	*xgodebug.Debugger
	conn    net.Conn
	enc     *json.Encoder
	writeMu sync.Mutex // one complete JSON message at a time

	mu     sync.Mutex // serialize write deadlines with Unbind and Close
	closed bool
}

func newClient(conn net.Conn) *Client {
	c := &Client{conn: conn, enc: json.NewEncoder(conn)}
	c.Debugger = xgodebug.New(xgodebug.Config{
		Project:          spxproject.New(),
		SourceExtensions: []string{".gmx"}, // Legacy project files.
		TrustSerialHost:  true,             // SPX serializes event handlers and clone initialization.
		Pause:            engine.PauseScriptBudget,
		OnLoad: func(locations map[string][]int) {
			_ = c.send(spxdebug.Message{Type: spxdebug.Locations, Locations: locations}, nil)
		},
		OnStop: func(stop xgodebug.Stop, resumed <-chan struct{}) {
			_ = c.send(spxdebug.Message{Type: spxdebug.Stopped, Stop: stop}, resumed)
		},
	})
	return c
}

// Close releases a suspended interpreter and closes the connection.
func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	c.Debugger.Close()
	_ = c.conn.Close()
}

// Unbind keeps the connection and breakpoints for the next build.
func (c *Client) Unbind() {
	c.mu.Lock()
	defer c.mu.Unlock()
	// A resume can arrive while the old stop is still writing to the socket.
	_ = c.conn.SetWriteDeadline(time.Now())
	c.Debugger.Unbind()
}

// Connect returns nil when the game was launched without an editor.
func Connect(env []string) (*Client, error) {
	var addr, token string
	for _, entry := range env {
		k, v, _ := strings.Cut(entry, "=")
		switch k {
		case spxdebug.AddrEnv:
			addr = v
		case spxdebug.TokenEnv:
			token = v
		}
	}
	if addr == "" && token == "" {
		return nil, nil
	}
	address, err := netip.ParseAddrPort(addr)
	if err != nil || !address.Addr().IsLoopback() || token == "" {
		return nil, fmt.Errorf("script debugger needs a loopback address and a session token")
	}
	conn, err := net.DialTimeout("tcp", address.String(), transportTimeout)
	if err != nil {
		return nil, err
	}
	return handshake(conn, token)
}

func handshake(conn net.Conn, token string) (*Client, error) {
	c, err := exchangeHello(conn, token)
	var op *net.OpError
	if errors.Is(err, io.EOF) || errors.As(err, &op) && !op.Timeout() {
		// The Go host can pause at handshake entry until the controller
		// closes this unauthenticated socket. Retry once after it resumes.
		peer := conn.RemoteAddr()
		retry, dialErr := net.DialTimeout(peer.Network(), peer.String(), transportTimeout)
		if dialErr != nil {
			return nil, errors.Join(err, dialErr)
		}
		return exchangeHello(retry, token)
	}
	return c, err
}

func exchangeHello(conn net.Conn, token string) (*Client, error) {
	c := newClient(conn)
	hello := spxdebug.Message{Type: spxdebug.Hello, Token: token, SupportsStep: true, SupportsPause: true}
	if err := c.send(hello, nil); err != nil {
		return nil, err
	}
	// Wait for the initial snapshot so a short script cannot run past its
	// first breakpoint while the editor is configuring the target.
	dec := json.NewDecoder(conn)
	var initial spxdebug.Message
	_ = conn.SetReadDeadline(time.Now().Add(transportTimeout))
	if err := dec.Decode(&initial); err != nil {
		c.Close()
		return nil, fmt.Errorf("script debugger handshake: %w", err)
	}
	if initial.Type != spxdebug.Breakpoints {
		c.Close()
		return nil, fmt.Errorf("script debugger: expected initial breakpoints, received %q", initial.Type)
	}
	_ = conn.SetReadDeadline(time.Time{}) // The editor can pause a script indefinitely.
	c.SetBreakpoints(initial.Breakpoints)
	go c.readCommands(dec)
	return c, nil
}

func (c *Client) send(msg spxdebug.Message, resumed <-chan struct{}) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	// A queued stop may have been resumed or unbound while waiting to write.
	c.mu.Lock()
	if c.closed || alreadyResumed(resumed) {
		c.mu.Unlock()
		return nil
	}
	// Never hold mu across Encode. Unbind must be able to interrupt the write.
	err := c.conn.SetWriteDeadline(time.Now().Add(transportTimeout))
	c.mu.Unlock()
	if err == nil {
		err = c.enc.Encode(msg)
	}
	if err != nil {
		// A partial JSON event cannot be resumed on this stream.
		c.Close()
	}
	return err
}

func alreadyResumed(resumed <-chan struct{}) bool {
	select {
	case <-resumed:
		return true
	default:
		return false
	}
}

func (c *Client) readCommands(dec *json.Decoder) {
	defer c.Close()
	for {
		var msg spxdebug.Message
		if dec.Decode(&msg) != nil {
			return
		}
		switch msg.Type {
		case spxdebug.Breakpoints:
			c.SetBreakpoints(msg.Breakpoints)
		case spxdebug.Pause:
			c.Pause()
		default:
			c.Resume(msg.Type)
		}
	}
}
