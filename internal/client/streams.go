// streams.go - CRUD methods for Graylog streams
//
// Streams have a two-step create lifecycle: POST /streams creates it in a
// PAUSED state (confirmed empirically: a freshly created stream always
// comes back with "disabled": true regardless of what's sent) and returns
// only {"stream_id": "..."}, not the full object — a separate
// POST /streams/{id}/resume (or /pause, its exact symmetric counterpart,
// also confirmed empirically) is required to change that, and a separate
// GET to fetch the full representation. CreateStream only creates and
// fetches; whether to also resume it is the resource layer's decision
// (driven by the "disabled" attribute), not baked in here.
//
// POST also wraps the payload under an "entity" key (confirmed via a real
// 400 "entity cannot be null" / CreateEntityRequest error without it) —
// PUT does NOT use this wrapper, it takes the stream fields directly.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Stream represents a Graylog stream
type Stream struct {
	ID                             string `json:"id,omitempty"`
	Title                          string `json:"title"`
	Description                    string `json:"description,omitempty"`
	IndexSetID                     string `json:"index_set_id"`
	MatchingType                   string `json:"matching_type,omitempty"`
	RemoveMatchesFromDefaultStream bool   `json:"remove_matches_from_default_stream"`

	// Read-only, set by Graylog
	CreatorUserID string `json:"creator_user_id,omitempty"`
	CreatedAt     string `json:"created_at,omitempty"`
	Disabled      bool   `json:"disabled,omitempty"`
	IsDefault     bool   `json:"is_default,omitempty"`
	IsEditable    bool   `json:"is_editable,omitempty"`
}

// createStreamRequest is the POST-only "entity" wrapper (see package doc).
type createStreamRequest struct {
	Entity *Stream `json:"entity"`
}

// createStreamResponse is all POST /streams actually returns.
type createStreamResponse struct {
	StreamID string `json:"stream_id"`
}

// streamsResponse is the envelope returned by the list endpoint
type streamsResponse struct {
	Streams []Stream `json:"streams"`
	Total   int      `json:"total"`
}

// GetStream retrieves a stream by ID
// Endpoint: GET /streams/{id}
func (c *GraylogClient) GetStream(ctx context.Context, id string) (*Stream, error) {
	resp, err := c.do(ctx, http.MethodGet, "/streams/"+url.PathEscape(id), nil)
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

	var stream Stream
	if err := json.NewDecoder(resp.Body).Decode(&stream); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &stream, nil
}

// ListStreams retrieves every stream — used to look one up by title.
// Endpoint: GET /streams
func (c *GraylogClient) ListStreams(ctx context.Context) ([]Stream, error) {
	resp, err := c.do(ctx, http.MethodGet, "/streams", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var list streamsResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return list.Streams, nil
}

// GetStreamByTitle finds a stream by its title. Returns nil (no error) if
// no stream has that title, and an error if more than one does — Graylog
// does not enforce stream titles to be unique, so silently returning the
// first match would risk wiring a data source consumer to the wrong
// stream's ID without any indication something's off.
func (c *GraylogClient) GetStreamByTitle(ctx context.Context, title string) (*Stream, error) {
	streams, err := c.ListStreams(ctx)
	if err != nil {
		return nil, err
	}

	var matches []Stream
	for i := range streams {
		if streams[i].Title == title {
			matches = append(matches, streams[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d streams match title %q, use id instead", len(matches), title)
	}
}

// CreateStream creates a new stream and returns it (always paused at this
// point — see package doc comment; the resource layer decides whether to
// call ResumeStream afterward).
// Endpoint: POST /streams
func (c *GraylogClient) CreateStream(ctx context.Context, stream *Stream) (*Stream, error) {
	jsonData, err := json.Marshal(createStreamRequest{Entity: stream})
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/streams", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var created createStreamResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}

	return c.GetStream(ctx, created.StreamID)
}

// ResumeStream activates (unpauses) a stream.
// Endpoint: POST /streams/{id}/resume
func (c *GraylogClient) ResumeStream(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodPost, "/streams/"+url.PathEscape(id)+"/resume", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}

// PauseStream pauses a stream (symmetric counterpart to ResumeStream,
// confirmed empirically).
// Endpoint: POST /streams/{id}/pause
func (c *GraylogClient) PauseStream(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodPost, "/streams/"+url.PathEscape(id)+"/pause", nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}

// UpdateStream updates an existing stream. Unlike Create, PUT takes the
// stream fields directly (no "entity" wrapper) and returns the full
// updated object — confirmed empirically, no extra GET needed.
// Endpoint: PUT /streams/{id}
func (c *GraylogClient) UpdateStream(ctx context.Context, id string, stream *Stream) (*Stream, error) {
	jsonData, err := json.Marshal(stream)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/streams/"+url.PathEscape(id), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var updated Stream
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &updated, nil
}

// DeleteStream deletes a stream.
// Endpoint: DELETE /streams/{id}
func (c *GraylogClient) DeleteStream(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/streams/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the stream is already gone — treat as success (see
	// DeleteInput for why).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
