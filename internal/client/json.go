// json.go - request helpers shared by the per-object-type files: encode the
// body, send it through do(), check the status, decode the response.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
)

type requestOptions struct {
	accepted     []int
	notFoundNone bool
}

// requestOption tunes doJSON/doNoContent.
type requestOption func(*requestOptions)

// accept sets the success status codes (default: 200 only).
func accept(codes ...int) requestOption {
	return func(o *requestOptions) { o.accepted = codes }
}

// notFoundIsNil makes a 404 return (nil, nil): "doesn't exist", for GETs.
func notFoundIsNil() requestOption {
	return func(o *requestOptions) { o.notFoundNone = true }
}

// notFoundIsOK makes a 404 a success: "already gone", for DELETEs.
func notFoundIsOK() requestOption {
	return func(o *requestOptions) { o.notFoundNone = true }
}

// send marshals body (none if nil), calls do() and checks the status. It
// returns (nil, nil) for a tolerated 404; otherwise the caller must close
// the returned response's body.
func (c *GraylogClient) send(ctx context.Context, method, path string, body any, opts []requestOption) (*http.Response, error) {
	o := requestOptions{accepted: []int{http.StatusOK}}
	for _, opt := range opts {
		opt(&o)
	}

	var reader io.Reader
	if body != nil {
		jsonData, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("error marshaling JSON: %w", err)
		}
		reader = bytes.NewBuffer(jsonData)
	}

	resp, err := c.do(ctx, method, path, reader)
	if err != nil {
		return nil, err
	}

	if o.notFoundNone && resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, nil
	}
	if !slices.Contains(o.accepted, resp.StatusCode) {
		defer resp.Body.Close()
		return nil, apiError(resp)
	}
	return resp, nil
}

// doJSON sends body as JSON and decodes the response into a new T.
// Returns (nil, nil) on a 404 tolerated by notFoundIsNil/notFoundIsOK.
func doJSON[T any](ctx context.Context, c *GraylogClient, method, path string, body any, opts ...requestOption) (*T, error) {
	resp, err := c.send(ctx, method, path, body, opts)
	if err != nil || resp == nil {
		return nil, err
	}
	defer resp.Body.Close()

	var out T
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &out, nil
}

// doNoContent is doJSON for calls whose response body is ignored.
func (c *GraylogClient) doNoContent(ctx context.Context, method, path string, body any, opts ...requestOption) error {
	resp, err := c.send(ctx, method, path, body, opts)
	if err != nil || resp == nil {
		return err
	}
	resp.Body.Close()
	return nil
}
