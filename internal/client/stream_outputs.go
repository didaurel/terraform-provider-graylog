// stream_outputs.go - attach/detach outputs to/from a stream.
//
// Routes (StreamOutputResource, checked on 7.2.3):
//   - GET    /streams/{streamId}/outputs            -> {"total": n, "outputs": [...]}; 404 if the stream doesn't exist
//   - POST   /streams/{streamId}/outputs            {"outputs": [ids]} -> 202; adds to the existing set,
//     attaching an already-attached output is a no-op; 404 if an output doesn't exist
//   - DELETE /streams/{streamId}/outputs/{outputId} -> 204, also when the output wasn't attached
//
// Deleting an output detaches it from every stream on Graylog's side.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

type streamOutputsResponse struct {
	Total   int      `json:"total"`
	Outputs []Output `json:"outputs"`
}

type addStreamOutputsRequest struct {
	Outputs []string `json:"outputs"`
}

// ListStreamOutputIDs returns the IDs of the outputs attached to a stream,
// or nil (and no error) if the stream doesn't exist.
// Endpoint: GET /streams/{streamId}/outputs
func (c *GraylogClient) ListStreamOutputIDs(ctx context.Context, streamID string) ([]string, error) {
	resp, err := c.do(ctx, http.MethodGet, "/streams/"+url.PathEscape(streamID)+"/outputs", nil)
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

	var body streamOutputsResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	ids := make([]string, 0, len(body.Outputs))
	for _, o := range body.Outputs {
		ids = append(ids, o.ID)
	}
	return ids, nil
}

// AttachStreamOutput attaches an output to a stream. Idempotent.
// Endpoint: POST /streams/{streamId}/outputs
func (c *GraylogClient) AttachStreamOutput(ctx context.Context, streamID, outputID string) error {
	jsonData, err := json.Marshal(addStreamOutputsRequest{Outputs: []string{outputID}})
	if err != nil {
		return fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/streams/"+url.PathEscape(streamID)+"/outputs", bytes.NewBuffer(jsonData))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusAccepted, http.StatusOK, http.StatusNoContent:
		return nil
	default:
		return apiError(resp)
	}
}

// DetachStreamOutput detaches an output from a stream. A 404 (stream gone)
// is treated as success: the attachment no longer exists either way.
// Endpoint: DELETE /streams/{streamId}/outputs/{outputId}
func (c *GraylogClient) DetachStreamOutput(ctx context.Context, streamID, outputID string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/streams/"+url.PathEscape(streamID)+"/outputs/"+url.PathEscape(outputID), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusOK, http.StatusNotFound:
		return nil
	default:
		return apiError(resp)
	}
}
