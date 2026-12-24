package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type jsonTestItem struct {
	Name string `json:"name"`
}

func newJSONTestServer(t *testing.T, status int, respBody string, gotBody *string) *GraylogClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gotBody != nil {
			b, _ := io.ReadAll(r.Body)
			*gotBody = string(b)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(respBody))
	}))
	t.Cleanup(server.Close)
	return NewGraylogClientWithToken(server.URL, "t")
}

func TestDoJSONDecodes(t *testing.T) {
	var sent string
	c := newJSONTestServer(t, http.StatusOK, `{"name":"out"}`, &sent)

	got, err := doJSON[jsonTestItem](context.Background(), c, http.MethodPost, "/x", jsonTestItem{Name: "in"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "out" {
		t.Errorf("decoded = %+v", got)
	}
	if sent != `{"name":"in"}` {
		t.Errorf("sent body = %q", sent)
	}
}

func TestDoJSONNoBody(t *testing.T) {
	var sent string
	c := newJSONTestServer(t, http.StatusOK, `{}`, &sent)
	if _, err := doJSON[jsonTestItem](context.Background(), c, http.MethodGet, "/x", nil); err != nil {
		t.Fatal(err)
	}
	if sent != "" {
		t.Errorf("sent body = %q, want none", sent)
	}
}

func TestDoJSONStatusHandling(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		opts    []requestOption
		wantNil bool
		wantErr string
	}{
		{"default accepts 200", http.StatusOK, nil, false, ""},
		{"default rejects 201", http.StatusCreated, nil, false, "API error 201"},
		{"accept 201", http.StatusCreated, []requestOption{accept(http.StatusOK, http.StatusCreated)}, false, ""},
		{"404 is an error by default", http.StatusNotFound, nil, false, "API error 404"},
		{"notFoundIsNil", http.StatusNotFound, []requestOption{notFoundIsNil()}, true, ""},
		{"500 still an error with notFoundIsNil", http.StatusInternalServerError, []requestOption{notFoundIsNil()}, false, "API error 500"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// 500 on POST isn't retried, keeping the test fast
			c := newJSONTestServer(t, tc.status, `{"name":"x"}`, nil)
			got, err := doJSON[jsonTestItem](context.Background(), c, http.MethodPost, "/x", nil, tc.opts...)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if (got == nil) != tc.wantNil {
				t.Errorf("got = %+v, want nil = %t", got, tc.wantNil)
			}
		})
	}
}

func TestDoJSONDecodeError(t *testing.T) {
	c := newJSONTestServer(t, http.StatusOK, `not json`, nil)
	_, err := doJSON[jsonTestItem](context.Background(), c, http.MethodGet, "/x", nil)
	if err == nil || !strings.Contains(err.Error(), "error decoding JSON") {
		t.Fatalf("err = %v, want a decoding error", err)
	}
}

func TestDoNoContent(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		opts    []requestOption
		wantErr bool
	}{
		{"204 accepted", http.StatusNoContent, []requestOption{accept(http.StatusNoContent, http.StatusOK)}, false},
		{"404 with notFoundIsOK", http.StatusNotFound, []requestOption{accept(http.StatusNoContent), notFoundIsOK()}, false},
		{"404 without option", http.StatusNotFound, []requestOption{accept(http.StatusNoContent)}, true},
		{"400", http.StatusBadRequest, []requestOption{accept(http.StatusNoContent), notFoundIsOK()}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newJSONTestServer(t, tc.status, ``, nil)
			err := c.doNoContent(context.Background(), http.MethodDelete, "/x", nil, tc.opts...)
			if (err != nil) != tc.wantErr {
				t.Errorf("err = %v, wantErr %t", err, tc.wantErr)
			}
		})
	}
}
