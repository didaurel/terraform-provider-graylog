package provider

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// fakeIndexSetGetter answers GetIndexSet from a script of results, one
// per call; calls past the end repeat the last entry.
type fakeIndexSetGetter struct {
	results []fakeIndexSetResult
	calls   int
}

type fakeIndexSetResult struct {
	indexSet *client.IndexSet
	err      error
}

func (f *fakeIndexSetGetter) GetIndexSet(_ context.Context, id string) (*client.IndexSet, error) {
	r := f.results[min(f.calls, len(f.results)-1)]
	f.calls++
	if r.indexSet != nil && r.indexSet.ID != id {
		return nil, errors.New("unexpected id " + id)
	}
	return r.indexSet, r.err
}

func TestWaitForIndexSet(t *testing.T) {
	saved := indexSetReadDelay
	indexSetReadDelay = time.Millisecond
	t.Cleanup(func() { indexSetReadDelay = saved })

	found := &client.IndexSet{ID: "is1", Title: "from GET"}
	notYet := fakeIndexSetResult{}
	boom := errors.New("boom")

	tests := []struct {
		name      string
		results   []fakeIndexSetResult
		want      *client.IndexSet
		wantErr   error
		wantCalls int
	}{
		{"readable at once", []fakeIndexSetResult{{indexSet: found}}, found, nil, 1},
		{"readable after two 404s", []fakeIndexSetResult{notYet, notYet, {indexSet: found}}, found, nil, 3},
		{"never readable gives up with nil", []fakeIndexSetResult{notYet}, nil, nil, indexSetReadAttempts},
		{"error stops the wait", []fakeIndexSetResult{notYet, {err: boom}}, nil, boom, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeIndexSetGetter{results: tt.results}
			got, err := waitForIndexSet(context.Background(), f, "is1")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("index set = %+v, want %+v", got, tt.want)
			}
			if f.calls != tt.wantCalls {
				t.Errorf("GetIndexSet called %d times, want %d", f.calls, tt.wantCalls)
			}
		})
	}
}

func TestWaitForIndexSetStopsOnCancel(t *testing.T) {
	saved := indexSetReadDelay
	indexSetReadDelay = time.Hour
	t.Cleanup(func() { indexSetReadDelay = saved })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fakeIndexSetGetter{results: []fakeIndexSetResult{{}}}
	got, err := waitForIndexSet(ctx, f, "is1")
	if got != nil || err != nil || f.calls != 1 {
		t.Errorf("got (%v, %v) after %d calls, want (nil, nil) after 1", got, err, f.calls)
	}
}
