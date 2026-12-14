// pipeline_connections.go - manages which pipelines are connected to which
// stream in Graylog.
//
// Unlike every other resource in this provider, this is NOT a classic
// CRUD resource: Graylog stores exactly one connection document per
// stream (confirmed empirically — the same document "id" is returned
// again on a second POST to the same stream_id), and POST
// /system/pipelines/connections/to_stream is a full-replace upsert that
// serves as both create and update. There is no per-stream GET (confirmed:
// GET /system/pipelines/connections/to_stream/{streamId} 404s) — only the
// bulk GET /system/pipelines/connections (list all) works, so looking up
// one stream's connection means listing and filtering, same pattern as
// GetStreamByTitle. There is also no DELETE at all (confirmed: both
// plausible DELETE paths return 404/405) — "disconnecting everything" is
// done by POSTing an empty pipeline_ids list, which leaves the document in
// place (now with an empty list) rather than removing it; Graylog's own
// UI almost certainly works the same way.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// PipelineConnection represents which pipelines are connected to a stream.
type PipelineConnection struct {
	ID          string   `json:"id,omitempty"`
	StreamID    string   `json:"stream_id"`
	PipelineIDs []string `json:"pipeline_ids"`
}

// ListPipelineConnections retrieves every stream's pipeline connections.
// Endpoint: GET /system/pipelines/connections
func (c *GraylogClient) ListPipelineConnections(ctx context.Context) ([]PipelineConnection, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/pipelines/connections", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var connections []PipelineConnection
	if err := json.NewDecoder(resp.Body).Decode(&connections); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return connections, nil
}

// GetPipelineConnection finds a stream's connection document by stream ID.
// Returns (nil, nil) if the stream has no connection document at all —
// Graylog enforces one document per stream_id (confirmed empirically via a
// stable "id" across repeated POSTs to the same stream_id), so there's no
// "more than one match" case to guard against here, unlike
// GetStreamByTitle/GetIndexSetByTitle.
func (c *GraylogClient) GetPipelineConnection(ctx context.Context, streamID string) (*PipelineConnection, error) {
	connections, err := c.ListPipelineConnections(ctx)
	if err != nil {
		return nil, err
	}

	for i := range connections {
		if connections[i].StreamID == streamID {
			return &connections[i], nil
		}
	}
	return nil, nil
}

// SetPipelineConnection replaces the full set of pipelines connected to a
// stream (both create and update — see package doc comment). Pass an empty
// pipelineIDs to disconnect everything.
// Endpoint: POST /system/pipelines/connections/to_stream
func (c *GraylogClient) SetPipelineConnection(ctx context.Context, streamID string, pipelineIDs []string) (*PipelineConnection, error) {
	if pipelineIDs == nil {
		pipelineIDs = []string{}
	}
	jsonData, err := json.Marshal(PipelineConnection{StreamID: streamID, PipelineIDs: pipelineIDs})
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/system/pipelines/connections/to_stream", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, apiError(resp)
	}

	var connection PipelineConnection
	if err := json.NewDecoder(resp.Body).Decode(&connection); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &connection, nil
}
