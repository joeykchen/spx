// SPDX-License-Identifier: Apache-2.0

package command

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

func TestIxgo2WebPreview(t *testing.T) {
	site := t.TempDir()
	writeCommandTestFile(t, filepath.Join(site, "index.html"), "preview")
	writeCommandTestFile(t, filepath.Join(site, "ispx.wasm"), "wasm")
	listener, err := listenLoopback(0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cmd := &CmdTool{Args: ExtraArgs{HeadlessMode: true}}
	done := make(chan error, 1)
	go func() { done <- cmd.runWebPreview(ctx, listener, site) }()

	client := &http.Client{Timeout: 5 * time.Second}
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/", "preview", http.StatusOK},
		{"GET", "/ispx.wasm", "wasm", http.StatusOK},
		{"HEAD", "/ispx.wasm", "", http.StatusOK},
		{"POST", "/ispx.wasm", "Method not allowed\n", http.StatusMethodNotAllowed},
	} {
		req, err := http.NewRequestWithContext(ctx, tc.method, "http://"+listener.Addr().String()+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != tc.status || string(data) != tc.body {
			t.Fatalf("%s %s: status %d, body %q, error %v", tc.method, tc.path, res.StatusCode, data, err)
		}
		if res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Cross-Origin-Opener-Policy") != "same-origin" ||
			res.Header.Get("Cross-Origin-Embedder-Policy") != "require-corp" {
			t.Errorf("preview headers: %v", res.Header)
		}
		if tc.status == http.StatusOK && tc.path == "/ispx.wasm" && res.Header.Get("Content-Type") != "application/wasm" {
			t.Errorf("Wasm headers: %v", res.Header)
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("preview did not stop")
	}
}
