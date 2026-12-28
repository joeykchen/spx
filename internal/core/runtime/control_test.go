package runtime

import (
	"slices"
	"testing"
	"time"
)

func TestRepeatAndWaitUntil(t *testing.T) {
	var got []string
	Repeat(2, func() { got = append(got, "body") }, func() { got = append(got, "yield") })
	want := []string{"body", "yield", "body", "yield"}
	if !slices.Equal(got, want) {
		t.Fatalf("Repeat trace = %q, want %q", got, want)
	}

	condCalls, bodyCalls, waitCalls := 0, 0, 0
	RepeatUntil(func() bool {
		condCalls++
		return condCalls > 2
	}, func() { bodyCalls++ }, func() { waitCalls++ })
	if bodyCalls != 2 || waitCalls != 2 {
		t.Fatalf("RepeatUntil body=%d wait=%d, want 2/2", bodyCalls, waitCalls)
	}

	condCalls, waitCalls = 0, 0
	WaitUntil(func() bool {
		condCalls++
		return condCalls > 2
	}, func() { waitCalls++ })
	if waitCalls != 2 {
		t.Fatalf("WaitUntil waitCalls=%d, want 2", waitCalls)
	}
}

func TestScheduleHelpersIgnoreNilAndEmptyCallbacks(t *testing.T) {
	called, yielded := 0, 0
	body := func() { called++ }
	yield := func() { yielded++ }
	cond := func() bool { called++; return true }
	Forever(nil, yield)
	Forever(body, nil)
	Repeat(3, nil, yield)
	Repeat(3, body, nil)
	Repeat(0, body, yield)
	Repeat(-1, body, yield)
	RepeatUntil(nil, body, yield)
	RepeatUntil(cond, nil, yield)
	RepeatUntil(cond, body, nil)
	WaitUntil(nil, yield)
	WaitUntil(cond, nil)
	if called != 0 || yielded != 0 {
		t.Fatalf("nil/empty callbacks ran: called=%d yielded=%d", called, yielded)
	}
}

func TestForeverRunsUntilYieldStops(t *testing.T) {
	type stopForever struct{}
	calls, yields := 0, 0
	completed := make(chan any, 1)
	go func() {
		defer func() { completed <- recover() }()
		Forever(func() { calls++ }, func() {
			yields++
			panic(stopForever{})
		})
	}()
	select {
	case recovered := <-completed:
		if recovered != (stopForever{}) {
			t.Fatalf("Forever panic = %v, want stop sentinel", recovered)
		}
	case <-time.After(time.Second):
		t.Fatal("Forever did not return after yield")
	}
	if calls != 1 || yields != 1 {
		t.Fatalf("Forever iterations = calls %d, yields %d; want 1/1", calls, yields)
	}
}
