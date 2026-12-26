// SPDX-License-Identifier: Apache-2.0

package command

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func listenLoopback(port int) (*net.TCPListener, error) {
	return net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
}

func (cmd *CmdTool) serveWebPreview(site string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	listener, err := listenLoopback(cmd.Args.Port)
	if err != nil {
		return err
	}
	return cmd.runWebPreview(ctx, listener, site)
}

// The foreground preview owns only its ephemeral listener and its staged files.
func (cmd *CmdTool) runWebPreview(ctx context.Context, listener net.Listener, site string) error {
	root, err := os.OpenRoot(site)
	if err != nil {
		listener.Close()
		return err
	}
	defer root.Close()
	files := http.FileServer(http.FS(root.FS()))
	server := &http.Server{
		ReadHeaderTimeout: 5 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Cache-Control", "no-store")
			h.Set("Cross-Origin-Opener-Policy", "same-origin")
			h.Set("Cross-Origin-Embedder-Policy", "require-corp")
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				h.Set("Allow", "GET, HEAD")
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			if strings.HasSuffix(r.URL.Path, ".wasm") {
				h.Set("Content-Type", "application/wasm")
			}
			files.ServeHTTP(w, r)
		}),
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()

	url := "http://" + listener.Addr().String() + "/"
	fmt.Printf("Web preview at %s (Ctrl+C to stop)\n", url)
	if !cmd.Args.HeadlessMode && !cmd.Args.NoBrowser {
		go func() {
			if err := openBrowser(url); err != nil {
				logWarnf("Failed to open browser automatically: %v", err)
			}
		}()
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return server.Close()
	}
}
