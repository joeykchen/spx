package engine

import (
	"errors"
	"testing"

	"github.com/goplus/spx/v4/internal/engine/coroutine"
)

func TestRunWithoutScreenRefreshAllowsNilScheduler(t *testing.T) {
	previous := scheduler
	SetScheduler(nil)
	t.Cleanup(func() { SetScheduler(previous) })
	called := false
	RunWithoutScreenRefresh(func() { called = true })
	if !called {
		t.Fatal("warp callback did not run")
	}
}

func TestRunStopThisScriptConsumesOnlyItsSignal(t *testing.T) {
	RunStopThisScript(func() { panic(coroutine.ErrStopThisScript) })

	want := errors.New("unrelated")
	defer func() {
		if got := recover(); got != want {
			t.Fatalf("panic = %v, want %v", got, want)
		}
	}()
	RunStopThisScript(func() { panic(want) })
}
