// input_run_state.go - bringing an input to its desired run state after
// Create/Update.
//
// Confirmed empirically (2026-12-25, single-node stack): a PUT on a
// running input makes Graylog restart it asynchronously (STOPPING ->
// STARTING -> RUNNING over ~0.1-0.3s), and a start request
// (PUT /cluster/inputstates/{id}) sent during that cycle can be lost: the
// input then stays stopped for good, although started = true. The same
// happens with the restart cycles each static field add/delete triggers.
// Starting only once the state has settled always worked.
//
// So instead of firing start/stop once and hoping, settleInputRunState
// waits for the run state to settle, checks it against the desired one,
// and only then (re)sends start or stop, a bounded number of times.
package provider

import (
	"context"
	"time"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// inputRunStateClient is the part of the client settleInputRunState
// needs (an interface so tests can script the states).
type inputRunStateClient interface {
	ListClusterInputStates(ctx context.Context) (map[string][]client.InputState, error)
	StartInputCluster(ctx context.Context, id string) error
	StopInputCluster(ctx context.Context, id string) error
}

// Tunables, variables so unit tests can shrink them.
var (
	// runStatePollInterval is the delay between two state reads.
	runStatePollInterval = 100 * time.Millisecond
	// runStateStableReads is how many consecutive identical, non-transient
	// reads count as settled. The restart a PUT triggers starts ~50ms
	// after the PUT returns, so a single read could still see the old
	// state.
	runStateStableReads = 3
	// runStateSettleTimeout bounds one wait for a settled state.
	runStateSettleTimeout = 10 * time.Second
	// runStateMaxActions bounds how many times start/stop is (re)sent.
	runStateMaxActions = 3
)

// transientInputStates are Graylog IOState values an input only passes
// through. Anything else (RUNNING, FAILED, INVALID_CONFIGURATION,
// STOPPED, TERMINATED, or absent from every node) is a settled state.
var transientInputStates = map[string]bool{
	"CREATED":     true,
	"INITIALIZED": true,
	"SETUP":       true,
	"STARTING":    true,
	"STOPPING":    true,
	"FAILING":     true,
}

// settleInputRunState brings input id to wantStarted and returns the last
// observed cluster states, for aggregateInputState. Running means present
// on a node in a state other than STOPPED/TERMINATED; a FAILED or
// INVALID_CONFIGURATION input counts as "started" too (sending start again
// would not fix it, and state reports it). If the input still isn't in
// the desired state after runStateMaxActions attempts, the last snapshot
// is returned without error: state shows the truth, and the next Read
// reports started as it really is.
func settleInputRunState(ctx context.Context, c inputRunStateClient, id string, wantStarted bool) (map[string][]client.InputState, error) {
	var states map[string][]client.InputState
	for action := 0; ; action++ {
		var err error
		states, err = waitForSettledInputState(ctx, c, id)
		if err != nil {
			return nil, err
		}
		_, state := aggregateInputState(states, id)
		running := state != "STOPPED" && state != "TERMINATED"
		if running == wantStarted || action == runStateMaxActions {
			return states, nil
		}
		if wantStarted {
			err = c.StartInputCluster(ctx, id)
		} else {
			err = c.StopInputCluster(ctx, id)
		}
		if err != nil {
			return nil, err
		}
	}
}

// waitForSettledInputState polls the cluster states until id's aggregated
// state is non-transient and identical for runStateStableReads reads in a
// row, or runStateSettleTimeout passes (then the last snapshot is
// returned as is).
func waitForSettledInputState(ctx context.Context, c inputRunStateClient, id string) (map[string][]client.InputState, error) {
	deadline := time.Now().Add(runStateSettleTimeout)
	var states map[string][]client.InputState
	last, same := "", 0
	for {
		var err error
		states, err = c.ListClusterInputStates(ctx)
		if err != nil {
			return nil, err
		}
		_, state := aggregateInputState(states, id)
		switch {
		case transientInputStates[state]:
			same = 0
		case state == last:
			same++
		default:
			same = 1
		}
		last = state
		if same >= runStateStableReads || !time.Now().Before(deadline) {
			return states, nil
		}
		select {
		case <-ctx.Done():
			return states, nil
		case <-time.After(runStatePollInterval):
		}
	}
}
