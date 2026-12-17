// entity_shares.go - CRUD methods for Graylog's entity-sharing system
// (/authz/shares), the modern equivalent of a since-unmaintained community
// provider's "share_entity" resource.
//
// Entities (streams, dashboards, event definitions, outputs, ...) are
// addressed by GRN ("Graylog Resource Name"), a string of the form
// "grn::::<entity_type>:<entity_id>" — confirmed empirically (the two
// middle colons are a currently-always-empty cluster-id segment, not a
// typo). Grantees (who the entity is shared with) are GRNs too: a user is
// "grn::::user:<userId>", the built-in "everyone" team is
// "grn::::builtin-team:everyone" — confirmed empirically via this
// resource's own "available_grantees" response.
//
// There is NO plain GET for "what are entity X's current shares" — only
// GET /authz/shares/user/{userId} (shares granted TO a user, the inverse
// direction) exists as a GET. Reading an entity's current shares means
// POST .../entities/{entityGRN}/prepare (confirmed: its response includes
// "active_shares", a list of {grant, grantee, capability} — this is also
// what the Graylog UI itself uses to populate the sharing dialog before a
// change, even though semantically it's a read).
//
// POST /authz/shares/entities/{entityGRN} ("update") is a FULL REPLACE of
// selected_grantee_capabilities, not a merge — confirmed empirically:
// sending {} after a share existed removed it (active_shares went from
// one entry back to zero). This is what makes a clean create/update/delete
// mapping possible: create/update send the desired map, delete sends {}.
//
// Both the update and prepare endpoints return the same response shape in
// practice (confirmed empirically), even though update's Swagger type is
// "any" (intentionally not modeled as a stable contract) — decoding only
// the few fields this provider needs (entity, active_shares) from both is
// safe regardless, since json.Unmarshal ignores fields it doesn't know
// about.
//
// Graylog does NOT auto-grant the creating user an "own" (or any) share on
// an entity — confirmed empirically (2026-12-16, audit n°29's concern)
// with a genuinely non-root user: creating a stream and immediately
// calling prepare on it returns active_shares: [], not a self-grant. A
// graylog_entity_share resource's full-replace Update is therefore safe
// to use even when the entity's creator differs from whoever runs
// Terraform — there is no owner capability this provider would need to
// preserve or exclude.
//
// Important gap, confirmed empirically: this API does NOT validate that
// the entity (or even the grantee) actually exists — sharing a completely
// nonexistent stream ID succeeds with 200 and a real grant is persisted.
// Practically, this means Read/GetEntityShares can never detect "the
// underlying entity was deleted outside Terraform" the way every other
// resource in this provider's Read does via a 404 — there is no such
// signal available. A graylog_entity_share resource whose target entity
// gets deleted elsewhere will keep reporting its last-known shares
// forever until destroyed explicitly.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// EntityActiveShare is one granted capability, as returned under
// "active_shares" by both the update and prepare endpoints.
type EntityActiveShare struct {
	Grant      string `json:"grant"`
	Grantee    string `json:"grantee"`
	Capability string `json:"capability"`
}

// EntityShareState is the subset of the (otherwise much larger, and not
// contractually stable on the update endpoint — see package doc comment)
// response this provider actually needs.
type EntityShareState struct {
	Entity       string              `json:"entity"`
	ActiveShares []EntityActiveShare `json:"active_shares"`
}

// GranteeCapabilities reduces ActiveShares to the grantee->capability map
// this provider's resource model actually stores.
func (s *EntityShareState) GranteeCapabilities() map[string]string {
	m := make(map[string]string, len(s.ActiveShares))
	for _, share := range s.ActiveShares {
		m[share.Grantee] = share.Capability
	}
	return m
}

// entityShareRequest is the body shape for both prepare and update.
type entityShareRequest struct {
	SelectedGranteeCapabilities map[string]string `json:"selected_grantee_capabilities"`
}

// GetEntityShares fetches entityGRN's current shares via "prepare" — see
// package doc comment for why this is the only read available, and for
// its "entity existence is not checked" limitation.
// Endpoint: POST /authz/shares/entities/{entityGRN}/prepare
func (c *GraylogClient) GetEntityShares(ctx context.Context, entityGRN string) (*EntityShareState, error) {
	jsonData, err := json.Marshal(entityShareRequest{SelectedGranteeCapabilities: map[string]string{}})
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/authz/shares/entities/"+url.PathEscape(entityGRN)+"/prepare", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var state EntityShareState
	if err := json.NewDecoder(resp.Body).Decode(&state); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &state, nil
}

// UpdateEntityShares replaces entityGRN's entire set of grantee
// capabilities with granteeCapabilities (full replace, not a merge — see
// package doc comment). Pass an empty map to clear every share this
// resource manages (used for Delete).
// Endpoint: POST /authz/shares/entities/{entityGRN}
func (c *GraylogClient) UpdateEntityShares(ctx context.Context, entityGRN string, granteeCapabilities map[string]string) (*EntityShareState, error) {
	if granteeCapabilities == nil {
		granteeCapabilities = map[string]string{}
	}

	jsonData, err := json.Marshal(entityShareRequest{SelectedGranteeCapabilities: granteeCapabilities})
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/authz/shares/entities/"+url.PathEscape(entityGRN), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var state EntityShareState
	if err := json.NewDecoder(resp.Body).Decode(&state); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &state, nil
}
