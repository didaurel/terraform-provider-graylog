package client

// Request shapes and read-back flows of the per-object methods, against a
// scripted server: bodies the API is picky about (nil maps and slices
// sent as {} and [], the password kept out of a user update, an omitted
// token TTL), creates and updates that read the object back, and the
// input type cache.

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type route struct {
	status int
	body   string
}

// routeServer answers routes["METHOD /path"] (404 otherwise) and records
// each request as "METHOD /path?query body".
type routeServer struct {
	mu       sync.Mutex
	routes   map[string]route
	requests []string
}

func newRouteServer(t *testing.T, routes map[string]route) (*routeServer, *GraylogClient) {
	t.Helper()
	s := &routeServer{routes: routes}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rec := r.Method + " " + r.URL.Path
		if r.URL.RawQuery != "" {
			rec += "?" + r.URL.RawQuery
		}
		if len(body) > 0 {
			rec += " " + strings.TrimSpace(string(body))
		}
		s.mu.Lock()
		s.requests = append(s.requests, rec)
		resp, ok := s.routes[r.Method+" "+r.URL.Path]
		s.mu.Unlock()
		if !ok {
			resp = route{http.StatusNotFound, `{"message":"not found"}`}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.status)
		_, _ = w.Write([]byte(resp.body))
	}))
	t.Cleanup(server.Close)
	return s, NewGraylogClientWithToken(server.URL, "t")
}

func (s *routeServer) recorded() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

func expectRequests(t *testing.T, s *routeServer, want ...string) {
	t.Helper()
	got := s.recorded()
	if len(got) != len(want) {
		t.Fatalf("requests = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("request %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestCreateEventDefinitionReadsBack(t *testing.T) {
	ctx := context.Background()

	t.Run("full definition from the follow-up GET", func(t *testing.T) {
		s, c := newRouteServer(t, map[string]route{
			"POST /events/definitions":   {http.StatusOK, `{"id":"d1","title":"Errors"}`},
			"GET /events/definitions/d1": {http.StatusOK, `{"id":"d1","title":"Errors","state":"DISABLED"}`},
		})
		got, err := c.CreateEventDefinition(ctx, EventDefinition{Title: "Errors"}, false)
		if err != nil {
			t.Fatal(err)
		}
		if got.State != "DISABLED" {
			t.Errorf("state = %q, want the GET's DISABLED", got.State)
		}
		reqs := s.recorded()
		// schedule=false is what creates it DISABLED; the body is the
		// {"entity": ...} envelope.
		if len(reqs) != 2 || !strings.HasPrefix(reqs[0], `POST /events/definitions?schedule=false {"entity":{"title":"Errors"`) ||
			reqs[1] != "GET /events/definitions/d1" {
			t.Errorf("requests = %q", reqs)
		}
	})

	t.Run("GET finds nothing: the create response", func(t *testing.T) {
		_, c := newRouteServer(t, map[string]route{
			"POST /events/definitions": {http.StatusOK, `{"id":"d1","title":"Errors"}`},
		})
		got, err := c.CreateEventDefinition(ctx, EventDefinition{Title: "Errors"}, true)
		if err != nil || got == nil || got.ID != "d1" {
			t.Fatalf("got %+v, %v; want the create response", got, err)
		}
	})
}

func TestUpdateEventDefinitionReadsBack(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"PUT /events/definitions/d1": {http.StatusOK, `{"id":"d1","title":"Errors"}`},
		"GET /events/definitions/d1": {http.StatusOK, `{"id":"d1","title":"Errors","state":"ENABLED"}`},
	})
	got, err := c.UpdateEventDefinition(context.Background(), "d1", EventDefinition{Title: "Errors"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "ENABLED" {
		t.Errorf("state = %q, want the GET's ENABLED", got.State)
	}
	// The ID goes in the body too, and no {"entity": ...} envelope on PUT.
	if reqs := s.recorded(); len(reqs) != 2 || !strings.HasPrefix(reqs[0], `PUT /events/definitions/d1?schedule=true {"id":"d1","title":"Errors"`) {
		t.Errorf("requests = %q", reqs)
	}
}

func TestCreateInputReadsBack(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"POST /system/inputs":    {http.StatusCreated, `{"id":"in1"}`},
		"GET /system/inputs/in1": {http.StatusOK, `{"id":"in1","title":"GELF","type":"gelf","attributes":{"port":12201}}`},
	})
	got, err := c.CreateInput(context.Background(), "GELF", "gelf", map[string]interface{}{"port": 12201})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "in1" || got.Attributes["port"] != float64(12201) {
		t.Errorf("got %+v, want the GET's input", got)
	}
	// Always global: the provider manages inputs cluster-wide.
	expectRequests(t, s,
		`POST /system/inputs {"title":"GELF","type":"gelf","global":true,"configuration":{"port":12201}}`,
		"GET /system/inputs/in1",
	)
}

func TestUpdateUserSendsNoPassword(t *testing.T) {
	s, c := newRouteServer(t, map[string]route{
		"PUT /users/u1":   {http.StatusNoContent, ``},
		"GET /users/jdoe": {http.StatusOK, `{"id":"u1","username":"jdoe"}`},
	})
	user := &User{Username: "jdoe", Email: "jdoe@example.com", Password: "old-secret", Permissions: []string{}}
	got, err := c.UpdateUser(context.Background(), "u1", user)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "u1" {
		t.Errorf("got %+v, want the GET's user", got)
	}
	reqs := s.recorded()
	if len(reqs) != 2 || !strings.HasPrefix(reqs[0], "PUT /users/u1 ") || reqs[1] != "GET /users/jdoe" {
		t.Fatalf("requests = %q", reqs)
	}
	// A password change goes through ChangePassword, never the update body.
	if strings.Contains(reqs[0], "password") || strings.Contains(reqs[0], "old-secret") {
		t.Errorf("update body carries the password: %s", reqs[0])
	}
	if user.Password != "old-secret" {
		t.Error("UpdateUser modified the caller's user")
	}
}

func TestRequestBodiesForEmptyValues(t *testing.T) {
	ctx := context.Background()

	t.Run("entity shares: nil grantees sent as {}", func(t *testing.T) {
		s, c := newRouteServer(t, map[string]route{
			"POST /authz/shares/entities/grn::::stream:s1": {http.StatusOK, `{"entity":"grn::::stream:s1","active_shares":[]}`},
		})
		if _, err := c.UpdateEntityShares(ctx, "grn::::stream:s1", nil); err != nil {
			t.Fatal(err)
		}
		expectRequests(t, s, `POST /authz/shares/entities/grn::::stream:s1 {"selected_grantee_capabilities":{}}`)
	})

	t.Run("pipeline connection: nil pipelines sent as []", func(t *testing.T) {
		s, c := newRouteServer(t, map[string]route{
			"POST /system/pipelines/connections/to_stream": {http.StatusOK, `{"id":"pc1","stream_id":"s1","pipeline_ids":[]}`},
		})
		if _, err := c.SetPipelineConnection(ctx, "s1", nil); err != nil {
			t.Fatal(err)
		}
		reqs := s.recorded()
		if len(reqs) != 1 || !strings.Contains(reqs[0], `"pipeline_ids":[]`) {
			t.Errorf("requests = %q, want pipeline_ids sent as []", reqs)
		}
	})

	t.Run("token: no TTL, no body", func(t *testing.T) {
		s, c := newRouteServer(t, map[string]route{
			"POST /users/u1/tokens/ci": {http.StatusOK, `{"id":"t1","name":"ci","token":"x"}`},
		})
		if _, err := c.GenerateToken(ctx, "u1", "ci", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := c.GenerateToken(ctx, "u1", "ci", "PT1H"); err != nil {
			t.Fatal(err)
		}
		expectRequests(t, s,
			"POST /users/u1/tokens/ci",
			`POST /users/u1/tokens/ci {"token_ttl":"PT1H"}`,
		)
	})

	t.Run("index set delete: delete_indices in the query", func(t *testing.T) {
		s, c := newRouteServer(t, map[string]route{
			"DELETE /system/indices/index_sets/is1": {http.StatusNoContent, ``},
		})
		if err := c.DeleteIndexSet(ctx, "is1", true); err != nil {
			t.Fatal(err)
		}
		if err := c.DeleteIndexSet(ctx, "is1", false); err != nil {
			t.Fatal(err)
		}
		expectRequests(t, s,
			"DELETE /system/indices/index_sets/is1?delete_indices=true",
			"DELETE /system/indices/index_sets/is1?delete_indices=false",
		)
	})
}

func TestListStreamOutputIDs(t *testing.T) {
	ctx := context.Background()

	t.Run("IDs only", func(t *testing.T) {
		_, c := newRouteServer(t, map[string]route{
			"GET /streams/s1/outputs": {http.StatusOK, `{"total":2,"outputs":[{"id":"o1","title":"A"},{"id":"o2","title":"B"}]}`},
		})
		ids, err := c.ListStreamOutputIDs(ctx, "s1")
		if err != nil || len(ids) != 2 || ids[0] != "o1" || ids[1] != "o2" {
			t.Errorf("got %v, %v; want [o1 o2]", ids, err)
		}
	})

	t.Run("stream gone", func(t *testing.T) {
		// Nil, not an error: callers treat it as "nothing attached".
		_, c := newRouteServer(t, nil)
		ids, err := c.ListStreamOutputIDs(ctx, "s1")
		if err != nil || ids != nil {
			t.Errorf("got %v, %v; want nil, nil", ids, err)
		}
	})
}

func TestGetByIDFromList(t *testing.T) {
	ctx := context.Background()

	t.Run("pipeline connection by stream", func(t *testing.T) {
		_, c := newRouteServer(t, map[string]route{
			"GET /system/pipelines/connections": {http.StatusOK, `[{"id":"pc1","stream_id":"s1","pipeline_ids":["p1"]},{"id":"pc2","stream_id":"s2","pipeline_ids":[]}]`},
		})
		got, err := c.GetPipelineConnection(ctx, "s2")
		if err != nil || got == nil || got.ID != "pc2" {
			t.Errorf("got %+v, %v; want pc2", got, err)
		}
		if got, err := c.GetPipelineConnection(ctx, "s3"); err != nil || got != nil {
			t.Errorf("unknown stream: got %+v, %v; want nil, nil", got, err)
		}
	})

	t.Run("token by ID", func(t *testing.T) {
		_, c := newRouteServer(t, map[string]route{
			"GET /users/u1/tokens": {http.StatusOK, `{"tokens":[{"id":"t1","name":"ci"},{"id":"t2","name":"ci"}]}`},
		})
		// Names can repeat, IDs can't: the ID picks the right one.
		got, err := c.GetToken(ctx, "u1", "t2")
		if err != nil || got == nil || got.ID != "t2" {
			t.Errorf("got %+v, %v; want t2", got, err)
		}
		if got, err := c.GetToken(ctx, "u1", "t3"); err != nil || got != nil {
			t.Errorf("unknown token: got %+v, %v; want nil, nil", got, err)
		}
	})
}

func TestGetInputTypeCached(t *testing.T) {
	ctx := context.Background()
	s, c := newRouteServer(t, map[string]route{
		"GET /system/inputs/types/gelf": {http.StatusOK, `{"type":"gelf","requested_configuration":{}}`},
	})
	for i := 0; i < 3; i++ {
		if def, err := c.GetInputType(ctx, "gelf"); err != nil || def == nil {
			t.Fatalf("call %d: got %v, %v", i, def, err)
		}
		// A type Graylog doesn't know is cached too (as nil).
		if def, err := c.GetInputType(ctx, "plugin"); err != nil || def != nil {
			t.Fatalf("call %d: got %v, %v; want nil, nil", i, def, err)
		}
	}
	expectRequests(t, s, "GET /system/inputs/types/gelf", "GET /system/inputs/types/plugin")
}

func TestGranteeCapabilities(t *testing.T) {
	state := &EntityShareState{ActiveShares: []EntityActiveShare{
		{Grant: "g1", Grantee: "grn::::user:u1", Capability: "view"},
		{Grant: "g2", Grantee: "grn::::team:t1", Capability: "manage"},
	}}
	got := state.GranteeCapabilities()
	if len(got) != 2 || got["grn::::user:u1"] != "view" || got["grn::::team:t1"] != "manage" {
		t.Errorf("GranteeCapabilities() = %v", got)
	}
	if got := (&EntityShareState{}).GranteeCapabilities(); got == nil || len(got) != 0 {
		t.Errorf("no shares: got %#v, want an empty non-nil map", got)
	}
}

func TestParseRetryAfter(t *testing.T) {
	tests := []struct {
		name   string
		value  string
		want   time.Duration
		wantOK bool
	}{
		{name: "empty", value: "", wantOK: false},
		{name: "seconds", value: "5", want: 5 * time.Second, wantOK: true},
		{name: "zero", value: "0", want: 0, wantOK: true},
		{name: "negative", value: "-1", wantOK: false},
		{name: "capped", value: "3600", want: maxRetryAfterDelay, wantOK: true},
		{name: "date in the past", value: "Wed, 21 Oct 2015 07:28:00 GMT", wantOK: false},
		{name: "date far ahead, capped", value: time.Now().Add(2 * time.Hour).UTC().Format(http.TimeFormat), want: maxRetryAfterDelay, wantOK: true},
		{name: "garbage", value: "soon", wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseRetryAfter(tt.value)
			if ok != tt.wantOK || (ok && got != tt.want) {
				t.Errorf("parseRetryAfter(%q) = %v, %v; want %v, %v", tt.value, got, ok, tt.want, tt.wantOK)
			}
		})
	}

	t.Run("date ahead", func(t *testing.T) {
		// HTTP dates have a one-second resolution.
		got, ok := parseRetryAfter(time.Now().Add(10 * time.Second).UTC().Format(http.TimeFormat))
		if !ok || got <= 8*time.Second || got > 10*time.Second {
			t.Errorf("got %v, %v; want about 10s", got, ok)
		}
	})
}
