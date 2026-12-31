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
	"sort"
	"time"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// inputStatesLister reads the run state of every input on every node.
type inputStatesLister interface {
	ListClusterInputStates(ctx context.Context) (map[string][]client.InputState, error)
}

// inputRunStateClient is the part of the client settleInputRunState
// needs (an interface so tests can script the states).
type inputRunStateClient interface {
	inputStatesLister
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
	// runStateMaxActions bounds how many times start/stop is (re)sent.
	runStateMaxActions = 3
	// runStateConfirmDelay is how long a reached state must hold before
	// settleInputRunState trusts it (a late restart cycle can still undo
	// it).
	runStateConfirmDelay = time.Second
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
// observed cluster states, for aggregateInputState, and whether the input
// ended in the desired state. Running means present on a node in a state
// other than STOPPED/TERMINATED; a FAILED or INVALID_CONFIGURATION input
// counts as "started" too (sending start again would not fix it, and
// state reports it).
//
// Once the desired state is reached, it is confirmed after
// runStateConfirmDelay: an Update can fire several restart cycles back to
// back (the PUT, then one per static field added or deleted), and a late
// one can still leave the input stopped or TERMINATED after the state
// looked settled (seen in CI, 2026-12-31). If the confirmation fails, the
// loop goes on, within the same runStateMaxActions budget. Once that is
// spent, the last snapshot is returned with reached = false and no error:
// the caller warns, state shows the truth, and the next Read reports
// started as it really is.
//
// awaitPresence first waits for id to appear in the cluster states
// (waitForInputPresence): absent reads as STOPPED, but an input Graylog is
// (re)starting can be absent for a moment. Create always waits: Graylog
// starts every new input on its own, and without the wait an input
// created with started = false could look settled and stopped, get no
// stop request, then start (seen in CI, 2026-12-27). Update waits only
// for an input that was running: one that was stopped and is absent
// everywhere is really stopped.
//
// deadline (timeouts.create or timeouts.update, counted from the start of
// the operation) bounds the waits: past it, the last snapshot is returned
// with reached = false unless the desired state was observed.
func settleInputRunState(ctx context.Context, c inputRunStateClient, id string, wantStarted, awaitPresence bool, deadline time.Time) (states map[string][]client.InputState, reached bool, err error) {
	if awaitPresence {
		if _, err := waitForInputPresence(ctx, c, id); err != nil {
			return nil, false, err
		}
	}
	for action := 0; ; action++ {
		states, err = waitForSettledInputState(ctx, c, id, deadline)
		if err != nil {
			return nil, false, err
		}
		if inputRunning(states, id) == wantStarted {
			if !time.Now().Add(runStateConfirmDelay).Before(deadline) {
				return states, true, nil // no time left to confirm
			}
			select {
			case <-ctx.Done():
				return states, true, nil
			case <-time.After(runStateConfirmDelay):
			}
			states, err = waitForSettledInputState(ctx, c, id, deadline)
			if err != nil {
				return nil, false, err
			}
			if inputRunning(states, id) == wantStarted {
				return states, true, nil
			}
		}
		if action == runStateMaxActions || !time.Now().Before(deadline) {
			return states, false, nil
		}
		if wantStarted {
			err = c.StartInputCluster(ctx, id)
		} else {
			err = c.StopInputCluster(ctx, id)
		}
		if err != nil {
			return nil, false, err
		}
	}
}

// inputRunning reports whether id runs somewhere, in settleInputRunState's
// sense: present in a state other than STOPPED/TERMINATED.
func inputRunning(states map[string][]client.InputState, id string) bool {
	_, state := aggregateInputState(states, id)
	return state != "STOPPED" && state != "TERMINATED"
}

// waitForSettledInputState polls the cluster states until id's aggregated
// state is non-transient and identical for runStateStableReads reads in a
// row, or deadline passes (then the last snapshot is returned as is).
func waitForSettledInputState(ctx context.Context, c inputRunStateClient, id string, deadline time.Time) (map[string][]client.InputState, error) {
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

// waitForInputPresence calls ListClusterInputStates, retrying a few times
// with a short delay if the given input isn't present in the result at
// all yet. Confirmed empirically (2026-12-17, against a disposable
// single-node Graylog + Data Node stack used to validate CI feasibility):
// a brand-new or just-updated input can take a short but non-negligible
// moment to actually appear in Graylog's live run-state bookkeeping — long
// enough that an immediate read sees it as entirely absent, not just
// transiently non-RUNNING, which aggregateInputState (below) would
// otherwise report as a real "STOPPED". The window was wide enough to
// make graylog_input's static_fields acceptance test fail 100% of the
// time on that stack, but not reproducible via any manually-timed curl
// sequence — consistent with it being a genuine, if narrow, race that
// only a tight loop of back-to-back native HTTP calls (no per-request
// process-spawn overhead) can actually hit.
//
// Bounded, not infinite: if the input still isn't present after
// maxPresenceCheckAttempts, callers get back the last observed snapshot
// and treat "still absent" as a real stop, exactly as before this fix —
// this only buys a brief, cheap grace period, it doesn't change behavior
// for an input that's genuinely, persistently stopped.
const maxPresenceCheckAttempts = 5

// presenceCheckDelay is a variable so unit tests can shrink it.
var presenceCheckDelay = 200 * time.Millisecond

func waitForInputPresence(ctx context.Context, c inputStatesLister, id string) (map[string][]client.InputState, error) {
	var states map[string][]client.InputState
	for attempt := 0; attempt < maxPresenceCheckAttempts; attempt++ {
		var err error
		states, err = c.ListClusterInputStates(ctx)
		if err != nil {
			return nil, err
		}
		if inputPresentInStates(states, id) {
			return states, nil
		}
		select {
		case <-ctx.Done():
			return states, nil
		case <-time.After(presenceCheckDelay):
		}
	}
	return states, nil
}

// inputPresentInStates reports whether id appears in states at all, on
// any node, regardless of what state it's reported in.
func inputPresentInStates(states map[string][]client.InputState, id string) bool {
	for _, nodeStates := range states {
		for _, s := range nodeStates {
			if s.ID == id {
				return true
			}
		}
	}
	return false
}

// aggregateInputState reconciles one input's run state across every
// cluster node (states, from ListClusterInputStates) into (started, state).
// started is true if the input is present on at least one node (absent
// everywhere, "STOPPED", is synthesized locally the same way as the old
// single-node 404 — Graylog has no "STOPPED" state of its own). state is
// "RUNNING" only if every node where the input is present reports RUNNING;
// otherwise it's the first non-RUNNING state found, surfacing a
// node-disagreement (e.g. one node FAILED while another is RUNNING) rather
// than hiding it behind a possibly-stale single value. Node IDs are sorted
// before iterating so this is deterministic — map iteration order in Go
// is not, and this result is used for acceptance-test assertions too.
//
// Deliberately a pure function, not a direct model-setter: Create/Update
// must NOT overwrite "started" with this result (see their call sites) —
// right after StartInputCluster/StopInputCluster, other cluster nodes
// apply that change asynchronously, so a node that hasn't caught up yet
// would make this return a "started" that contradicts the plan's known
// value and fail with "Provider produced inconsistent result after apply"
// (a real risk, though not yet hit in practice: this
// dev instance only has one node, where the local change is effectively
// immediate). Only Read(), which has no "known" value to be consistent
// with, uses this for started too.
func aggregateInputState(states map[string][]client.InputState, id string) (started bool, state string) {
	nodeIDs := make([]string, 0, len(states))
	for nodeID := range states {
		nodeIDs = append(nodeIDs, nodeID)
	}
	sort.Strings(nodeIDs)

	present := false
	allRunning := true
	firstNonRunning := ""
	for _, nodeID := range nodeIDs {
		for _, s := range states[nodeID] {
			if s.ID != id {
				continue
			}
			present = true
			if s.State != "RUNNING" {
				allRunning = false
				if firstNonRunning == "" {
					firstNonRunning = s.State
				}
			}
		}
	}

	if !present {
		return false, "STOPPED"
	}
	if allRunning {
		return true, "RUNNING"
	}
	return true, firstNonRunning
}
