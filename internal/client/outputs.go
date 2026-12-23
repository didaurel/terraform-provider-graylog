// outputs.go - CRUD methods for Graylog outputs (message forwarding
// destinations: GELF, TCP/UDP raw, syslog, and several Enterprise-only
// types — see GET /system/outputs/available on your instance for the
// full list and each type's real config field names).
//
// Graylog only partially validates "configuration" against the output
// type's schema (checked on 7.2.3): an unknown key is rejected with a
// ValidationApiError, but required fields are not enforced — POST with
// configuration: {} for a GelfOutput succeeds with 201. An incomplete
// config just won't work at runtime, with no apply-time feedback.
//
// Attaching an output to a stream (the old "stream_output" concept from a
// since-unmaintained community provider) has NO public REST route in this
// Graylog version — confirmed via this instance's own Swagger docs
// (GET /api-docs/streams lists every /streams/... route, none mention
// outputs) and via Graylog's own source on master (StreamResource has no
// output attach/detach endpoint either). graylog_output is standalone;
// there is nothing this provider can do to wire one into a stream.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// Output represents a Graylog output.
type Output struct {
	ID            string                 `json:"id,omitempty"`
	Title         string                 `json:"title"`
	Type          string                 `json:"type"`
	CreatorUserID string                 `json:"creator_user_id,omitempty"`
	CreatedAt     string                 `json:"created_at,omitempty"`
	Configuration map[string]interface{} `json:"configuration"`
	ContentPack   *string                `json:"content_pack,omitempty"`
}

// GetOutput retrieves an output by ID.
// Endpoint: GET /system/outputs/{outputId}
func (c *GraylogClient) GetOutput(ctx context.Context, id string) (*Output, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/outputs/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var output Output
	if err := json.NewDecoder(resp.Body).Decode(&output); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &output, nil
}

// outputsResponse is the envelope GET /system/outputs returns.
type outputsResponse struct {
	Outputs []Output `json:"outputs"`
}

// ListOutputs retrieves every output.
// Endpoint: GET /system/outputs
func (c *GraylogClient) ListOutputs(ctx context.Context) ([]Output, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/outputs", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var list outputsResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return list.Outputs, nil
}

// GetOutputByTitle finds an output by its title. Returns nil (no error)
// if no output has that title, and an error if more than one does — same
// non-unique-title reasoning as GetStreamByTitle/GetIndexSetByTitle.
func (c *GraylogClient) GetOutputByTitle(ctx context.Context, title string) (*Output, error) {
	outputs, err := c.ListOutputs(ctx)
	if err != nil {
		return nil, err
	}

	var matches []Output
	for i := range outputs {
		if outputs[i].Title == title {
			matches = append(matches, outputs[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d outputs match title %q, use id instead", len(matches), title)
	}
}

// CreateOutput creates a new output.
// Endpoint: POST /system/outputs
func (c *GraylogClient) CreateOutput(ctx context.Context, title, outputType string, configuration map[string]interface{}) (*Output, error) {
	jsonData, err := json.Marshal(Output{Title: title, Type: outputType, Configuration: configuration})
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/system/outputs", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var created Output
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &created, nil
}

// outputUpdateRequest is PUT's body shape — title/configuration only (no
// "id", no "type": confirmed empirically that PUT accepts this directly,
// unlike graylog_index_set/graylog_lookup_table which require "id" to
// match the URL path).
type outputUpdateRequest struct {
	Title         string                 `json:"title"`
	Configuration map[string]interface{} `json:"configuration"`
}

// UpdateOutput updates an existing output's title/configuration, then
// does a defensive follow-up GET: PUT's own response echoes created_at in
// a different (but equivalent) format than GET does ("+0000" vs "Z",
// confirmed empirically) — time.Parse(time.RFC3339Nano, ...) rejects the
// "+0000" form (no colon), which would make normalizeTimestamp fall back
// to the raw string and show a cosmetic diff against the canonical "Z"
// form GET always returns. Same "trust GET, not the write response" idiom
// as CreateStream.
// Endpoint: PUT /system/outputs/{outputId}
func (c *GraylogClient) UpdateOutput(ctx context.Context, id, title string, configuration map[string]interface{}) (*Output, error) {
	jsonData, err := json.Marshal(outputUpdateRequest{Title: title, Configuration: configuration})
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/system/outputs/"+url.PathEscape(id), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}
	// Discard PUT's own body — see doc comment above.
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		return nil, fmt.Errorf("error draining response body: %w", err)
	}

	return c.GetOutput(ctx, id)
}

// DeleteOutput deletes an output.
// Endpoint: DELETE /system/outputs/{outputId}
func (c *GraylogClient) DeleteOutput(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/system/outputs/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the output is already gone — treat as success (see
	// DeleteInput for why).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
