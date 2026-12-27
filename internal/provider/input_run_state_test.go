package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// fakeRunStateClient scripts the states a single-node Graylog reports for
// one input. Each ListClusterInputStates call pops the next queued state
// ("" = absent), staying on the last one once the queue is empty. Start
// and Stop append the transition they cause, unless lostStarts says the
// start is swallowed by a concurrent restart.
type fakeRunStateClient struct {
	queue      []string
	lostStarts int
	starts     int
	stops      int
	listCalls  int
}

func (f *fakeRunStateClient) ListClusterInputStates(context.Context) (map[string][]client.InputState, error) {
	f.listCalls++
	state := f.queue[0]
	if len(f.queue) > 1 {
		f.queue = f.queue[1:]
	}
	if state == "" {
		return map[string][]client.InputState{"node-1": {}}, nil
	}
	return map[string][]client.InputState{"node-1": {{ID: "in", State: state}}}, nil
}

func (f *fakeRunStateClient) StartInputCluster(context.Context, string) error {
	f.starts++
	if f.lostStarts > 0 {
		f.lostStarts--
		return nil // accepted, but the input stays where it was
	}
	f.queue = []string{"STARTING", "RUNNING"}
	return nil
}

func (f *fakeRunStateClient) StopInputCluster(context.Context, string) error {
	f.stops++
	f.queue = []string{"STOPPING", ""}
	return nil
}

func fastRunStatePolling(t *testing.T) {
	t.Helper()
	interval, timeout, presence := runStatePollInterval, runStateSettleTimeout, presenceCheckDelay
	runStatePollInterval, runStateSettleTimeout, presenceCheckDelay = time.Millisecond, time.Second, time.Millisecond
	t.Cleanup(func() {
		runStatePollInterval, runStateSettleTimeout, presenceCheckDelay = interval, timeout, presence
	})
}

func TestSettleInputRunState(t *testing.T) {
	fastRunStatePolling(t)
	tests := []struct {
		name        string
		queue       []string
		lostStarts  int
		wantStarted bool
		wantState   string
		wantStarts  int
		wantStops   int
	}{
		{
			name:  "already running after the PUT's restart: nothing sent",
			queue: []string{"RUNNING", "STOPPING", "STARTING", "RUNNING"}, wantStarted: true,
			wantState: "RUNNING",
		},
		{
			name:  "stopped, start wanted",
			queue: []string{""}, wantStarted: true,
			wantState: "RUNNING", wantStarts: 1,
		},
		{
			name:  "first start lost in a restart: sent again",
			queue: []string{"STOPPING", ""}, lostStarts: 1, wantStarted: true,
			wantState: "RUNNING", wantStarts: 2,
		},
		{
			name:  "TERMINATED recovered",
			queue: []string{"TERMINATED"}, wantStarted: true,
			wantState: "RUNNING", wantStarts: 1,
		},
		{
			name:  "every start lost: bounded, reports the truth",
			queue: []string{""}, lostStarts: 100, wantStarted: true,
			wantState: "STOPPED", wantStarts: runStateMaxActions,
		},
		{
			name:  "running, stop wanted",
			queue: []string{"RUNNING"}, wantStarted: false,
			wantState: "STOPPED", wantStops: 1,
		},
		{
			name:  "FAILED counts as started: no pointless restart",
			queue: []string{"FAILED"}, wantStarted: true,
			wantState: "FAILED",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &fakeRunStateClient{queue: tt.queue, lostStarts: tt.lostStarts}
			states, err := settleInputRunState(context.Background(), c, "in", tt.wantStarted, false)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if _, state := aggregateInputState(states, "in"); state != tt.wantState {
				t.Errorf("state = %q, want %q", state, tt.wantState)
			}
			if c.starts != tt.wantStarts || c.stops != tt.wantStops {
				t.Errorf("starts/stops = %d/%d, want %d/%d", c.starts, c.stops, tt.wantStarts, tt.wantStops)
			}
		})
	}
}

// TestWaitForSettledInputStateNeedsStableReads: a single RUNNING read right
// after a PUT (before Graylog's restart begins) must not count as settled.
func TestWaitForSettledInputStateNeedsStableReads(t *testing.T) {
	fastRunStatePolling(t)
	c := &fakeRunStateClient{queue: []string{"RUNNING", "STOPPING", "STARTING", "STARTING", "RUNNING"}}
	if _, err := waitForSettledInputState(context.Background(), c, "in"); err != nil {
		t.Fatal(err)
	}
	// 5 scripted reads, then RUNNING repeated until runStateStableReads.
	if want := 4 + runStateStableReads; c.listCalls != want {
		t.Errorf("listCalls = %d, want %d", c.listCalls, want)
	}
}

// TestInputPresentInStates covers the pure presence check in isolation.
func TestInputPresentInStates(t *testing.T) {
	states := map[string][]client.InputState{
		"node-1": {{ID: "input-1", State: "RUNNING"}},
		"node-2": {},
	}
	if !inputPresentInStates(states, "input-1") {
		t.Error("expected input-1 to be present")
	}
	if inputPresentInStates(states, "input-2") {
		t.Error("expected input-2 to NOT be present")
	}
	if inputPresentInStates(map[string][]client.InputState{}, "input-1") {
		t.Error("expected no input present in an empty states map")
	}
}

// TestWaitForInputPresence proves the retry actually happens: a server
// that reports the input absent for the first two calls, then present,
// must still be retried until it succeeds — this is the exact scenario
// that caused a real acceptance-test failure (see the function's doc
// comment) when a brand-new input hadn't yet propagated into Graylog's
// own run-state bookkeeping.
func TestWaitForInputPresence(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusOK)
		if n < 3 {
			_, _ = w.Write([]byte(`{"node-1":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"node-1":[{"id":"input-1","state":"RUNNING"}]}`))
	}))
	defer server.Close()

	c := client.NewGraylogClientWithToken(server.URL, "t")
	states, err := waitForInputPresence(context.Background(), c, "input-1")
	if err != nil {
		t.Fatalf("waitForInputPresence() returned an unexpected error: %v", err)
	}
	if !inputPresentInStates(states, "input-1") {
		t.Errorf("expected input-1 to be present after retrying, got: %+v", states)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Errorf("server received %d calls, want 3 (2 absent + 1 present)", got)
	}
}

// TestWaitForInputPresenceGivesUp verifies an input that's genuinely,
// persistently absent doesn't retry forever — the caller gets back the
// last (empty) snapshot after maxPresenceCheckAttempts, same as if this
// fix didn't exist, just with a bounded grace period first.
func TestWaitForInputPresenceGivesUp(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"node-1":[]}`))
	}))
	defer server.Close()

	c := client.NewGraylogClientWithToken(server.URL, "t")
	states, err := waitForInputPresence(context.Background(), c, "input-1")
	if err != nil {
		t.Fatalf("waitForInputPresence() returned an unexpected error: %v", err)
	}
	if inputPresentInStates(states, "input-1") {
		t.Errorf("expected input-1 to still be absent, got: %+v", states)
	}
	if got := atomic.LoadInt32(&calls); got != maxPresenceCheckAttempts {
		t.Errorf("server received %d calls, want %d (maxPresenceCheckAttempts)", got, maxPresenceCheckAttempts)
	}
}

// TestAggregateInputState covers aggregateInputState's multi-node
// reconciliation logic with plain maps — the only way to exercise it
// without an actual multi-node Graylog cluster.
func TestAggregateInputState(t *testing.T) {
	const id = "input-1"

	tests := []struct {
		name        string
		states      map[string][]client.InputState
		wantStarted bool
		wantState   string
		// repeat re-runs the same call this many times in a row (default
		// 1 when zero) — only the deterministic-order case needs more
		// than one: with just 2 node keys, an unsorted map iteration
		// would still pick the "right" one about half the time, so a
		// single run doesn't meaningfully guard against the sort being
		// removed by accident.
		repeat int
	}{
		{
			name:        "absent everywhere",
			states:      map[string][]client.InputState{"n1": {}, "n2": {}},
			wantStarted: false,
			wantState:   "STOPPED",
		},
		{
			name: "running on both nodes",
			states: map[string][]client.InputState{
				"n1": {{ID: id, State: "RUNNING"}},
				"n2": {{ID: id, State: "RUNNING"}},
			},
			wantStarted: true,
			wantState:   "RUNNING",
		},
		{
			name: "failed on one node",
			states: map[string][]client.InputState{
				"n1": {{ID: id, State: "RUNNING"}},
				"n2": {{ID: id, State: "FAILED"}},
			},
			wantStarted: true,
			wantState:   "FAILED",
		},
		{
			name: "present on only one node",
			states: map[string][]client.InputState{
				"n1": {{ID: id, State: "STARTING"}},
				"n2": {},
			},
			wantStarted: true,
			wantState:   "STARTING",
		},
		{
			// A node's list contains every input, not just the one being
			// looked up — proves the `if s.ID != id { continue }` filter
			// actually works, not just that a single-input list happens
			// to match.
			name: "ignores other inputs' states on the same node",
			states: map[string][]client.InputState{
				"n1": {
					{ID: "other-input", State: "FAILED"},
					{ID: id, State: "RUNNING"},
				},
			},
			wantStarted: true,
			wantState:   "RUNNING",
		},
		{
			// Node IDs are sorted before iterating (n1 before n2), so the
			// first non-RUNNING state found is deterministically n1's,
			// regardless of Go's own (random) map iteration order.
			name: "different states on two nodes, order must be deterministic",
			states: map[string][]client.InputState{
				"n2": {{ID: id, State: "STARTING"}},
				"n1": {{ID: id, State: "FAILED"}},
			},
			wantStarted: true,
			wantState:   "FAILED",
			repeat:      50,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repeat := tt.repeat
			if repeat == 0 {
				repeat = 1
			}
			for i := 0; i < repeat; i++ {
				gotStarted, gotState := aggregateInputState(tt.states, id)
				if gotStarted != tt.wantStarted {
					t.Fatalf("iteration %d: started = %v, want %v", i, gotStarted, tt.wantStarted)
				}
				if gotState != tt.wantState {
					t.Fatalf("iteration %d: state = %q, want %q", i, gotState, tt.wantState)
				}
			}
		})
	}
}

// TestSettleInputRunStateCreatedLate reproduces the race behind a rare
// TestAccInputResourceGELFHTTPTLSPadding failure: Graylog starts every
// new input on its own, but the input can take a moment to appear in the
// cluster states. Absent reads the same as STOPPED, so three absent reads
// used to count as "settled and stopped": no stop was sent, the input
// started right after, and the next plan wanted to stop it.
func TestSettleInputRunStateCreatedLate(t *testing.T) {
	fastRunStatePolling(t)
	c := &fakeRunStateClient{queue: []string{"", "", "", "", "STARTING", "RUNNING"}}
	states, err := settleInputRunState(context.Background(), c, "in", false, true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.stops != 1 {
		t.Errorf("stops = %d, want 1: the input started after creation and must be stopped", c.stops)
	}
	if _, state := aggregateInputState(states, "in"); state != "STOPPED" {
		t.Errorf("state = %q, want STOPPED", state)
	}
}

// TestSettleInputRunStatePresenceWait checks the presence wait's bounds:
// on Create it gives up after maxPresenceCheckAttempts (an input that
// never appears is then settled as before: really stopped), and Update
// doesn't wait at all, since an existing input absent everywhere is
// really stopped.
func TestSettleInputRunStatePresenceWait(t *testing.T) {
	fastRunStatePolling(t)
	for _, tc := range []struct {
		name          string
		awaitPresence bool
		wantListCalls int
	}{
		{name: "create, never appears", awaitPresence: true, wantListCalls: maxPresenceCheckAttempts + runStateStableReads},
		{name: "update, absent", awaitPresence: false, wantListCalls: runStateStableReads},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &fakeRunStateClient{queue: []string{""}}
			states, err := settleInputRunState(context.Background(), c, "in", false, tc.awaitPresence)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if c.listCalls != tc.wantListCalls {
				t.Errorf("listCalls = %d, want %d", c.listCalls, tc.wantListCalls)
			}
			if c.starts != 0 || c.stops != 0 {
				t.Errorf("starts/stops = %d/%d, want 0/0", c.starts, c.stops)
			}
			if _, state := aggregateInputState(states, "in"); state != "STOPPED" {
				t.Errorf("state = %q, want STOPPED", state)
			}
		})
	}
}
