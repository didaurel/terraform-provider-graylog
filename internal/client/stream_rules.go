// stream_rules.go - CRUD methods for Graylog stream rules
//
// Unlike stream creation, POST/PUT here do NOT use an "entity" wrapper —
// confirmed empirically, the plain field set works directly. Both POST
// and PUT only return {"streamrule_id": "..."}, so Create/Update fetch
// the full object with a follow-up GET, same pattern as CreateUser.
package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// StreamRule represents a single matching rule on a Graylog stream.
//
// Type is Graylog's numeric rule type code (as used by the REST API
// directly, not re-mapped to names, to stay a 1:1 match with the wire
// format): 1 = exact match, 2 = regex, 3 = greater than, 4 = smaller than,
// 5 = field presence, 6 = contains, 7 = always match, 8 = match input.
type StreamRule struct {
	ID          string `json:"id,omitempty"`
	StreamID    string `json:"stream_id,omitempty"`
	Field       string `json:"field"`
	Type        int64  `json:"type"`
	Value       string `json:"value,omitempty"`
	Inverted    bool   `json:"inverted"`
	Description string `json:"description,omitempty"`
}

// streamRuleWriteResponse is all POST/PUT .../rules actually return.
type streamRuleWriteResponse struct {
	StreamRuleID string `json:"streamrule_id"`
}

// GetStreamRule retrieves a single rule on a stream.
// Endpoint: GET /streams/{streamID}/rules/{ruleID}
func (c *GraylogClient) GetStreamRule(ctx context.Context, streamID, ruleID string) (*StreamRule, error) {
	path := fmt.Sprintf("/streams/%s/rules/%s", url.PathEscape(streamID), url.PathEscape(ruleID))
	return doJSON[StreamRule](ctx, c, http.MethodGet, path, nil, notFoundIsNil())
}

// CreateStreamRule creates a new rule on a stream and returns the full
// object (the create response only contains the new ID).
// Endpoint: POST /streams/{streamID}/rules
func (c *GraylogClient) CreateStreamRule(ctx context.Context, streamID string, rule *StreamRule) (*StreamRule, error) {
	path := fmt.Sprintf("/streams/%s/rules", url.PathEscape(streamID))
	created, err := doJSON[streamRuleWriteResponse](ctx, c, http.MethodPost, path, rule, accept(http.StatusCreated, http.StatusOK))
	if err != nil {
		return nil, err
	}
	return c.GetStreamRule(ctx, streamID, created.StreamRuleID)
}

// UpdateStreamRule updates an existing rule and returns the full updated
// object (the update response only contains the ID, same as create).
// Endpoint: PUT /streams/{streamID}/rules/{ruleID}
func (c *GraylogClient) UpdateStreamRule(ctx context.Context, streamID, ruleID string, rule *StreamRule) (*StreamRule, error) {
	path := fmt.Sprintf("/streams/%s/rules/%s", url.PathEscape(streamID), url.PathEscape(ruleID))
	updated, err := doJSON[streamRuleWriteResponse](ctx, c, http.MethodPut, path, rule)
	if err != nil {
		return nil, err
	}
	return c.GetStreamRule(ctx, streamID, updated.StreamRuleID)
}

// DeleteStreamRule deletes a rule from a stream.
// Endpoint: DELETE /streams/{streamID}/rules/{ruleID}
func (c *GraylogClient) DeleteStreamRule(ctx context.Context, streamID, ruleID string) error {
	// A 404 means the rule (or its parent stream) is already gone — treat
	// as success (see DeleteInput for why).
	path := fmt.Sprintf("/streams/%s/rules/%s", url.PathEscape(streamID), url.PathEscape(ruleID))
	return c.doNoContent(ctx, http.MethodDelete, path, nil, accept(http.StatusNoContent, http.StatusOK), notFoundIsOK())
}
