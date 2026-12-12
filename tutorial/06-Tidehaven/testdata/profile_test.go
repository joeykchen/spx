package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProfileRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "slot")
	t.Setenv("TIDEHAVEN_SAVE_DIR", dir)
	path := profilePath()
	if path != filepath.Join(dir, "profile.json") {
		t.Fatalf("unexpected save location %q", path)
	}
	if got, ok := readProfile(path); !ok || got != (CaptainLog{Version: 1}) {
		t.Fatalf("new player got %+v, ok=%t", got, ok)
	}
	for _, want := range []CaptainLog{
		{Version: 1, Stars: [5]int{2, 1}, Recent: 2, Muted: true},
		{Version: 1, Stars: [5]int{3, 2, 1, 3, 3}, Recent: 4, BestAid: 99},
	} {
		if !writeProfile(path, want) {
			t.Fatalf("failed to write %+v", want)
		}
		if got, ok := readProfile(path); !ok || got != want {
			t.Fatalf("got %+v, ok=%t, want %+v", got, ok, want)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected files after replacement: %v (%v)", entries, err)
	}
}

func TestProfileRejectsInvalidProgress(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	for _, entry := range []CaptainLog{
		{Version: 2},
		{Version: 1, Recent: -1},
		{Version: 1, Recent: 1}, // Still locked.
		{Version: 1, Recent: 5, Stars: [5]int{3, 3, 3, 3, 3}},
		{Version: 1, Stars: [5]int{1, 0, 1}},
		{Version: 1, Stars: [5]int{-1}},
		{Version: 1, Stars: [5]int{4}},
		{Version: 1, BestAid: -1},
		{Version: 1, BestAid: 100},
	} {
		if writeProfile(path, entry) {
			t.Fatalf("accepted invalid profile %+v", entry)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("invalid progress left a file behind")
	}
}

func TestProfilePreservesUnreadableRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	blank := CaptainLog{Version: 1}
	for _, data := range []string{
		"truncated{",
		`{"Version":2,"Stars":[0,0,0,0,0],"Muted":true,"Recent":0,"BestAid":0}`,
		`{"Version":1,"Stars":[1,1,1,1],"Muted":true,"Recent":0,"BestAid":0}`,
		`{"Version":1,"Stars":[1,1,1,1,1,1],"Muted":true,"Recent":0,"BestAid":0}`,
		`{"Version":1,"Stars":[null,0,0,0,0],"Muted":false,"Recent":0,"BestAid":0}`,
		`{"Version":1,"Stars":[1,1,0,0,0],"Recent":2,"BestAid":0}`,
		`{"Version":1,"Stars":[1,1,0,0,0],"Muted":false,"Recent":3,"BestAid":0}`,
		strings.Repeat(" ", 4096) + `{"Version":1,"Stars":[1,1,0,0,0],"Muted":false,"Recent":0,"BestAid":0}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if got, ok := readProfile(path); ok || got != blank || writeProfile(path, blank) {
			t.Fatalf("accepted malformed profile of %d bytes", len(data))
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != data {
			t.Fatal("changed existing player data")
		}
	}
	for _, invalid := range []string{"", filepath.Dir(path), filepath.Join(path, "child")} {
		if _, ok := readProfile(invalid); ok || writeProfile(invalid, blank) {
			t.Fatalf("accepted invalid location %q", invalid)
		}
	}
}
