// SPDX-License-Identifier: Apache-2.0

package probe

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/goplus/ixgo"
	_ "github.com/goplus/ixgo/pkg/time"
	"github.com/goplus/ixgo/xgodebug"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/engine/coroutine"
	"github.com/goplus/spx/v4/internal/spxdebug"
	"github.com/goplus/spx/v4/internal/spxdebug/debugtest"
)

type testSession struct {
	*debugtest.Peer
	t      *testing.T
	editor net.Conn
	done   chan error
}

func TestConnect(t *testing.T) {
	if client, err := Connect(nil); client != nil || err != nil {
		t.Fatalf("without a debugger: client=%v err=%v", client, err)
	}
	for _, env := range [][]string{
		{spxdebug.AddrEnv + "=127.0.0.1:4711"},
		{spxdebug.TokenEnv + "=secret"},
		{spxdebug.AddrEnv + "=127.0.0.1:0", spxdebug.TokenEnv + "=secret"},
		{spxdebug.AddrEnv + "=192.0.2.1:4711", spxdebug.TokenEnv + "=secret"},
	} {
		if _, err := Connect(env); err == nil {
			t.Fatalf("accepted invalid debugger environment %v", env)
		}
	}
	checkInitialBreakpoint(t, false)
}

func TestHandshakeAfterHostBreakpoint(t *testing.T) {
	checkInitialBreakpoint(t, true)
}

const firstStatement = `package main
var count int
func main() {
	//line main.spx:7
	count++
}`

type recordingController struct {
	spxdebug.Controller
	stop spxdebug.Stop
}

func (*recordingController) Loaded(map[string][]int) {}
func (*recordingController) Output(string, string)   {}
func (c *recordingController) Stopped(stop spxdebug.Stop) {
	c.stop = stop
	_ = c.Resume(spxdebug.Continue)
}

// Verify that the initial snapshot is active before the first script statement.
func checkInitialBreakpoint(t *testing.T, expireHello bool) {
	t.Helper()
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*transportTimeout)
	defer cancel()
	var controller recordingController
	project := t.TempDir()
	source := filepath.Join(project, "main.spx")
	controller.SetBreakpoints(source, []int{7})
	done := make(chan error, 1)
	go func() {
		_, err := controller.Serve(ctx, ctx, ln, "secret", project, &controller)
		done <- err
	}()
	var c *Client
	if expireHello {
		// A host breakpoint at handshake entry outlives the first socket.
		conn, dialErr := net.Dial("tcp", ln.Addr().String())
		if dialErr != nil {
			t.Fatal(dialErr)
		}
		defer conn.Close()
		conn.SetReadDeadline(time.Now().Add(transportTimeout))
		var b [1]byte
		if _, err := conn.Read(b[:]); !errors.Is(err, io.EOF) {
			t.Fatalf("waiting for expired hello: %v", err)
		}
		c, err = handshake(conn, "secret")
	} else {
		c, err = Connect([]string{spxdebug.AddrEnv + "=" + ln.Addr().String(), spxdebug.TokenEnv + "=secret"})
	}
	if err != nil {
		t.Fatal(err)
	}
	err = runScript(c, ixgo.NewContext(0), firstStatement, nil)
	c.Close()
	if err := errors.Join(err, <-done); err != nil {
		t.Fatal(err)
	}
	if stop := controller.stop; stop.Reason != "breakpoint" || len(stop.Frames) == 0 || stop.Frames[0].Source != source || stop.Frames[0].Line != 7 {
		t.Fatalf("initial breakpoint: %+v", stop)
	}
}

func TestHandshakeFailure(t *testing.T) {
	t.Run("closed before hello", func(t *testing.T) {
		game, editor := net.Pipe()
		editor.Close()
		if client, err := handshake(game, "secret"); client != nil || !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("client = %v, err = %v", client, err)
		}
	})
	t.Run("editor exits after hello", func(t *testing.T) {
		listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		env := []string{spxdebug.AddrEnv + "=" + listener.Addr().String(), spxdebug.TokenEnv + "=secret"}
		done := make(chan error, 1)
		go func() { _, err := Connect(env); done <- err }()
		listener.SetDeadline(time.Now().Add(transportTimeout))
		editor, err := listener.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer editor.Close()
		listener.Close()
		debugtest.NewPeer(t, editor).Read(spxdebug.Hello)
		editor.Close()
		err = <-done
		var op *net.OpError
		if !errors.Is(err, io.EOF) || !errors.As(err, &op) || op.Op != "dial" {
			t.Fatalf("want both hello EOF and failed reconnect, got %v", err)
		}
	})
	for _, tt := range []struct {
		name, reply string
		timedOut    bool
	}{
		{"malformed", "!", false},
		{"wrong message", `{"type":"continue"}`, false},
		{"silent editor", "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				game, editor := net.Pipe()
				defer editor.Close()
				done := make(chan error, 1)
				go func() { _, err := handshake(game, "secret"); done <- err }()
				debugtest.NewPeer(t, editor).Read(spxdebug.Hello)
				if tt.reply != "" {
					if _, err := io.WriteString(editor, tt.reply); err != nil {
						t.Fatal(err)
					}
				}
				select {
				case err := <-done:
					if err == nil || errors.Is(err, os.ErrDeadlineExceeded) != tt.timedOut {
						t.Fatalf("handshake error = %v", err)
					}
				case <-time.After(2 * transportTimeout):
					t.Fatal("silent editor blocked the handshake")
				}
				if _, err := editor.Read(make([]byte, 1)); err != io.EOF {
					t.Fatalf("expected closed connection, got %v", err)
				}
			})
		})
	}
}

func TestIdleBreakpointSurvivesHandshakeDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := startScript(t, `package main
func main() {
	//line idle.spx:1
	n := 1
	//line idle.spx:2
	n++
	//line stage.gmx:3
	_ = n
}`)
		locations := s.configure(map[string][]int{"idle.spx": {1, 2}})
		if !slices.Equal(locations["idle.spx"], []int{1, 2}) || !slices.Equal(locations["stage.gmx"], []int{3}) {
			t.Fatalf("executable lines = %v", locations)
		}
		s.expectStop("idle.spx", 1, "breakpoint")
		time.Sleep(transportTimeout + time.Second)
		s.resume(spxdebug.Continue)
		s.expectStop("idle.spx", 2, "breakpoint")
		s.resume(spxdebug.StepOver)
		s.expectStop("stage.gmx", 3, "step")
		s.resume(spxdebug.Continue)
		s.wait()
	})
}

func TestPauseWhileWaitingForScript(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := make(chan struct{})
		s := startScriptWith(t, firstStatement, func(run func()) {
			<-start
			run()
		})
		s.configure(nil)
		s.Send(spxdebug.Message{Type: spxdebug.Pause})
		synctest.Wait() // The probe is waiting for the next host callback.
		close(start)
		s.expectStop("main.spx", 7, "pause")
		s.resume(spxdebug.Continue)
		s.wait()
	})
}

func TestUnbindInterruptsPartiallyWrittenStop(t *testing.T) {
	game, editor := net.Pipe()
	defer editor.Close()
	client := newClient(game)
	defer client.Close()
	client.SetBreakpoints(map[string][]int{"main.spx": {7}})
	done := make(chan error, 1)
	go func() { done <- runScript(client, ixgo.NewContext(0), firstStatement, nil) }()
	debugtest.NewPeer(t, editor).Read(spxdebug.Locations)
	// A partial JSON event cannot be resumed on this stream.
	editor.SetReadDeadline(time.Now().Add(2 * time.Second))
	var first [1]byte
	if _, err := editor.Read(first[:]); err != nil {
		t.Fatal(err)
	}
	client.Resume(spxdebug.Continue)
	client.Unbind()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("debugger write outlived its interpreter")
	}
	if _, err := editor.Read(first[:]); err != io.EOF {
		t.Fatalf("expected the interrupted JSON stream to close, got %v", err)
	}
}

func TestUnresponsiveEditorReleasesLocationsWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		game, editor := net.Pipe()
		defer editor.Close()
		client := newClient(game)
		defer client.Close()
		err := client.send(spxdebug.Message{Type: spxdebug.Locations}, nil)
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("blocked locations write returned %v", err)
		}
	})
}

func TestResumeDiscardsQueuedStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		game, editor := net.Pipe()
		defer editor.Close()
		c := newClient(game)
		defer c.Close()
		resumed := make(chan struct{})
		close(resumed)
		// Without a reader, writing a stale stop would hit the deadline.
		if err := c.send(spxdebug.Message{Type: spxdebug.Stopped}, resumed); err != nil {
			t.Fatalf("sending superseded stop: %v", err)
		}
	})
}

func runScript(c *Client, ctx *ixgo.Context, source string, run func(func())) error {
	xgodebug.Install(ctx, c)
	pkg, bind, err := xgodebug.LoadScript(ctx, []byte(source), c)
	if err != nil {
		return err
	}
	bind()
	execute := func() { _, err = ctx.RunPkg(pkg, "main.go", nil) }
	if run != nil {
		run(execute)
	} else {
		execute()
	}
	return err
}

func startScript(t *testing.T, source string) *testSession {
	t.Helper()
	return startScriptWith(t, source, nil)
}

func startScriptWith(t *testing.T, source string, run func(func())) *testSession {
	t.Helper()
	engine, editor := net.Pipe()
	t.Cleanup(func() { editor.Close(); engine.Close() })
	s := &testSession{debugtest.NewPeer(t, editor), t, editor, make(chan error, 1)}
	go func() {
		client, err := handshake(engine, "secret")
		if err != nil {
			s.done <- err
			return
		}
		defer client.Close()
		s.done <- runScript(client, ixgo.NewContext(0), source, run)
	}()
	if hello := s.Read("hello"); hello.Token != "secret" || !hello.SupportsStep || !hello.SupportsPause {
		t.Fatalf("hello = %+v", hello)
	}
	return s
}

func (s *testSession) configure(points map[string][]int) map[string][]int {
	s.t.Helper()
	s.Send(spxdebug.Message{Type: spxdebug.Breakpoints, Breakpoints: points})
	return s.Read(spxdebug.Locations).Locations
}

func (s *testSession) resume(command string) {
	s.t.Helper()
	s.Send(spxdebug.Message{Type: command})
}

func (s *testSession) expectStop(source string, line int, reason string) spxdebug.Frame {
	s.t.Helper()
	stop := s.Read("stopped")
	if len(stop.Frames) == 0 || stop.Frames[0].Source != source || stop.Frames[0].Line != line || stop.Reason != reason {
		s.t.Fatalf("stop = %+v, want %s at %s:%d", stop, reason, source, line)
	}
	return stop.Frames[0]
}

func (s *testSession) wait() {
	s.t.Helper()
	select {
	case err := <-s.done:
		if err != nil {
			s.t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		s.t.Fatal("interpreter did not finish")
	}
}

func TestBreakpointRepeatsAndDisconnectResumes(t *testing.T) {
	const source = `package main
var sum int
func add(n int) { sum += n }
func main() {
	for n := 0; n < 4; n++ {
		//line sprites/Calf.spx:5:1
		add(n+n)
	}
	//line main.spx:7:1
	add(10)
}
`
	s := startScript(t, source)
	locs := s.configure(map[string][]int{"sprites/Calf.spx": {5}})
	if !reflect.DeepEqual(locs, map[string][]int{"sprites/Calf.spx": {5}, "main.spx": {7}}) {
		t.Fatalf("locations = %v", locs)
	}
	for _, want := range []string{"0", "1"} {
		top := s.expectStop("sprites/Calf.spx", 5, "breakpoint")
		i := slices.IndexFunc(top.Variables, func(v spxdebug.Variable) bool { return v.Name == "n" })
		if i < 0 || top.Variables[i].Type != "int" || top.Variables[i].Value != want {
			t.Fatalf("variables = %+v, want n = int %s", top.Variables, want)
		}
		if want == "1" {
			s.Send(spxdebug.Message{Type: "breakpoints", Breakpoints: map[string][]int{"main.spx": {7}}})
		}
		s.resume("continue")
	}
	s.expectStop("main.spx", 7, "breakpoint")
	s.editor.Close()
	s.wait()
}

func TestQueuedBreakpointPreservesScriptBudget(t *testing.T) {
	const source = `package main
import "time"
var n int
func main() {
	done := make(chan bool)
	go func() {
		//line Worker.spx:3:1
		done <- true
	}()
	time.Sleep(time.Millisecond)
	//line Main.spx:5:1
	n++
	<-done
}`
	for _, action := range []string{"continue", "remove breakpoint", "disconnect"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				scheduler := coroutine.New(nil)
				engine.SetScheduler(scheduler)
				defer engine.SetScheduler(nil)
				s := startScriptWith(t, source, func(run func()) {
					scheduler.RunSync("main", func(thread coroutine.Thread) {
						thread.IsSchedTimeout(3000)
						time.Sleep(250 * time.Millisecond)
						run()
						if thread.IsSchedTimeout(3000) || !thread.IsSchedTimeout(200) {
							t.Error("resuming did not preserve the script's elapsed time")
						}
					})
				})
				s.configure(map[string][]int{"Worker.spx": {3}, "Main.spx": {5}})
				s.expectStop("Worker.spx", 3, "breakpoint")
				// The main coroutine wakes after 1ms and waits behind the worker.
				time.Sleep(4 * time.Second)
				switch action {
				case "continue":
					s.resume("continue")
					s.expectStop("Main.spx", 5, "breakpoint")
					time.Sleep(4 * time.Second)
					s.resume("continue")
				case "remove breakpoint":
					s.Send(spxdebug.Message{Type: "breakpoints"})
					s.resume("continue")
				case "disconnect":
					s.editor.Close()
				}
				s.wait()
			})
		})
	}
}

func TestEditorDisconnectBeforeProgramBinding(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		game, editor := net.Pipe()
		var c *Client
		var err error
		go func() { c, err = handshake(game, "secret") }()
		s := debugtest.NewPeer(t, editor)
		s.Read(spxdebug.Hello)
		s.Send(spxdebug.Message{Type: spxdebug.Breakpoints, Breakpoints: map[string][]int{"main.spx": {1}}})
		editor.Close()
		synctest.Wait()
		if err != nil {
			t.Fatal(err)
		}

		const source = `package main
func Host() bool
func main() {
 //line main.spx:1
 if Host() { goto done }
 panic("host call failed")
done:
}`
		ctx := ixgo.NewContext(0)
		called := false
		ctx.RegisterExternal("main.Host", func() bool { called = true; return true })
		if err := runScript(c, ctx, source, nil); err != nil {
			t.Fatal(err)
		}
		if !called {
			t.Fatal("host callback did not run after editor disconnect")
		}
	})
}
