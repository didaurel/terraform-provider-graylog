package provider

import (
	"context"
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
	interval, timeout := runStatePollInterval, runStateSettleTimeout
	runStatePollInterval, runStateSettleTimeout = time.Millisecond, time.Second
	t.Cleanup(func() { runStatePollInterval, runStateSettleTimeout = interval, timeout })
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
			states, err := settleInputRunState(context.Background(), c, "in", tt.wantStarted)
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
