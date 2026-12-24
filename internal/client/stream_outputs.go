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
	"context"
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
	body, err := doJSON[streamOutputsResponse](ctx, c, http.MethodGet, "/streams/"+url.PathEscape(streamID)+"/outputs", nil, notFoundIsNil())
	if err != nil || body == nil {
		return nil, err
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
	return c.doNoContent(ctx, http.MethodPost, "/streams/"+url.PathEscape(streamID)+"/outputs",
		addStreamOutputsRequest{Outputs: []string{outputID}},
		accept(http.StatusAccepted, http.StatusOK, http.StatusNoContent))
}

// DetachStreamOutput detaches an output from a stream. A 404 (stream gone)
// is treated as success: the attachment no longer exists either way.
// Endpoint: DELETE /streams/{streamId}/outputs/{outputId}
func (c *GraylogClient) DetachStreamOutput(ctx context.Context, streamID, outputID string) error {
	return c.doNoContent(ctx, http.MethodDelete, "/streams/"+url.PathEscape(streamID)+"/outputs/"+url.PathEscape(outputID), nil,
		accept(http.StatusNoContent, http.StatusOK), notFoundIsOK())
}
