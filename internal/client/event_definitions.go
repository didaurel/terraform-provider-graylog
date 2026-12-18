// event_definitions.go - CRUD methods for Graylog event definitions
//
// An event definition describes WHEN to raise an event (a condition —
// aggregation-v1, correlation-v1, sigma-v1, ...) and WHICH notifications
// (graylog_event_notification, by ID) to fire when it does. Like
// Input/EventNotification, the condition ("config") varies entirely by
// type, so it's a generic map exposed to Terraform as a JSON string —
// see event_definition_resource.go.
//
// Unlike Input/EventNotification, there is no read/write field name
// asymmetry — "config", "notifications", etc. are used consistently
// everywhere (confirmed empirically, 2026-12-11), so a single Go type
// covers GET responses, the "entity" part of POST's body, and PUT's
// body — same situation as EventNotification.
//
// Also confirmed empirically: Graylog's deserializer for a condition
// config (e.g. aggregation-v1's AggregationEventProcessorConfig) rejects
// an unrecognized property outright ("Unable to map property X") rather
// than silently ignoring it, unlike Input's generic map-based
// configuration which tolerates anything. A typo in a Terraform user's
// config fails loudly at apply time instead of vanishing silently.
//
// Also confirmed empirically: Create's own POST response is not a
// reliable source for "state" — a request with schedule=true can still
// come back "DISABLED" in that same response, while an immediate
// follow-up GET already reports "ENABLED" (scheduling evidently isn't
// synchronous with the write). CreateEventDefinition and
// UpdateEventDefinition both do a follow-up GET rather than trust the
// write response directly, for exactly this reason.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// EventDefinitionNotificationSettings controls grace period / backlog
// behavior shared by every notification this definition fires.
type EventDefinitionNotificationSettings struct {
	GracePeriodMs int64 `json:"grace_period_ms"`
	BacklogSize   int64 `json:"backlog_size"`
}

// EventDefinitionNotificationHandler references one
// graylog_event_notification (by ID) this definition should fire.
// NotificationParameters is itself polymorphic by type (like
// EventNotificationConfig) and defaults to null when omitted — confirmed
// empirically, 2026-12-11 — so it's a generic map here too.
type EventDefinitionNotificationHandler struct {
	NotificationID         string                 `json:"notification_id"`
	NotificationParameters map[string]interface{} `json:"notification_parameters,omitempty"`
}

// EventDefinition represents a Graylog event definition, as returned by
// GET/POST/PUT, and as the shape of POST's "entity" and PUT's full body
// (see package doc comment).
type EventDefinition struct {
	ID                   string                               `json:"id,omitempty"`
	Title                string                               `json:"title"`
	Description          string                               `json:"description"`
	Priority             int64                                `json:"priority"`
	Alert                bool                                 `json:"alert"`
	KeySpec              []string                             `json:"key_spec"`
	NotificationSettings EventDefinitionNotificationSettings  `json:"notification_settings"`
	Notifications        []EventDefinitionNotificationHandler `json:"notifications"`
	Config               map[string]interface{}               `json:"config"`
	// State is read-only in practice: confirmed empirically that it's
	// controlled by the "schedule" query param on Create/Update (see
	// CreateEventDefinition/UpdateEventDefinition), not by sending this
	// field in the body — omitempty keeps it out of write requests.
	State string `json:"state,omitempty"`
}

// createEventDefinitionRequest is POST's body shape: the new object
// wrapped under "entity" — same entity-sharing envelope as
// EventNotification's create request.
type createEventDefinitionRequest struct {
	Entity EventDefinition `json:"entity"`
}

// eventDefinitionConfigKeys lists, per processor type, Graylog's
// COMPLETE set of config keys — confirmed empirically, 2026-12-13, via
// a deliberately bogus key ("Unable to map property X. Known
// properties include: ..."), the same discovery trick used for
// email-notification-v1's full field list in notifications.go.
//
// This registry is used ONLY as a fallback (see
// config_filter.go's filterToReference), not as a
// restrictive allowlist. An earlier version of this file used it that
// way — rejecting any config key outside it at Create/Update, and
// filtering the response to only those keys on Read — which actually
// made the resource LESS usable: aggregation-v1 does have more fields
// than this provider's own tests exercise (filters, query_parameters,
// stream_categories — real Graylog fields, just not yet given a
// verified Go-level shape here), and a user who needed one of them
// simply couldn't. Worse, a registered key with a non-null default
// (use_cron_scheduling, which echoes back as the literal `false` when
// omitted rather than null) needed its own separate default-tracking
// map just to avoid a permanent diff for the common case, and a user
// who explicitly wrote `use_cron_scheduling = false` still hit a
// permanent diff anyway, since a static allowlist has no way to tell
// "the user set this" from "Graylog defaulted this".
//
// The fix: let the user's OWN config (or, on a plain Read, whatever
// was already in state) decide which keys belong in state — Graylog
// already rejects a genuinely unknown key on its own (the same 400
// this registry's own key list was discovered from), so this provider
// doesn't need to validate that itself. This registry only matters
// for the one case where there's no model to read from at all:
// `terraform import`'s first Read, before any state exists — then it
// falls back to this full list rather than passing through
// everything unfiltered, so an import doesn't show every server-side
// default value Graylog happens to echo back for a brand-new resource
// it knows nothing else about.
//
// Sub-shapes verified so far, confirmed empirically, 2026-12-12/13,
// against this Graylog instance (filters/query_parameters/
// stream_categories are NOT verified — pass through as opaque JSON,
// same as everything else in "config"):
//   - a series entry is {"type": "<fn>", "id": "<ref-name>", "field":
//     "<field>"} — "field" is omittable (null) for "count", required
//     for the others. Valid "type" values come from
//     GET /events/entity_types's "aggregation_functions": avg, card,
//     count, max, min, stddev, sum, sumofsquares, variance, percentage,
//     percentile, latest.
//   - a non-empty "series" MUST be paired with "conditions" or Create
//     is rejected ("Aggregation with series must also contain
//     conditions") — an empty "conditions": {} does NOT satisfy this;
//     it needs a real "expression" tree: {"expression": {"expr": ">",
//     "left": {"expr": "number-ref", "ref": "<series id>"}, "right":
//     {"expr": "number", "value": 0}}}. Only ">" with a "number-ref"/
//     "number" pair has been verified; other operators (<, >=, <=, ==)
//     and boolean combinators (&&, ||) are presumed symmetric but
//     unconfirmed.
//   - "use_cron_scheduling"/"cron_expression"/"cron_timezone" are an
//     alternative to the fixed "execute_every_ms" interval.
//     cron_expression takes a 6-field Quartz expression (seconds
//     first, e.g. "0 */5 * * * ?" for every 5 minutes — NOT standard
//     5-field cron), cron_timezone an IANA zone id (e.g. "UTC"); both
//     search_within_ms and execute_every_ms remain required even when
//     use_cron_scheduling is true (confirmed via a direct 400 —
//     "Missing required properties: searchWithinMs executeEveryMs" —
//     when they were omitted), so this provider doesn't special-case
//     them away.
var eventDefinitionConfigKeys = map[string]map[string]bool{
	"aggregation-v1": {
		"query":               true,
		"streams":             true,
		"group_by":            true,
		"series":              true,
		"conditions":          true,
		"search_within_ms":    true,
		"execute_every_ms":    true,
		"event_limit":         true,
		"use_cron_scheduling": true,
		"cron_expression":     true,
		"cron_timezone":       true,
		"filters":             true,
		"query_parameters":    true,
		"stream_categories":   true,
	},
}

// EventDefinitionConfigKeys returns the fallback set of config keys
// for a processor type (see eventDefinitionConfigKeys' doc comment),
// and whether that type is registered at all.
func EventDefinitionConfigKeys(processorType string) (map[string]bool, bool) {
	keys, ok := eventDefinitionConfigKeys[processorType]
	return keys, ok
}

// CreateEventDefinition creates a new event definition. schedule
// controls the resulting state (ENABLED if true, DISABLED if false —
// confirmed empirically, 2026-12-11).
// Endpoint: POST /events/definitions
func (c *GraylogClient) CreateEventDefinition(ctx context.Context, def EventDefinition, schedule bool) (*EventDefinition, error) {
	jsonData, err := json.Marshal(createEventDefinitionRequest{Entity: def})
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	query := url.Values{"schedule": {fmt.Sprintf("%t", schedule)}}
	resp, err := c.do(ctx, http.MethodPost, "/events/definitions?"+query.Encode(), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var created EventDefinition
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}

	// The POST response's own "state" field is unreliable: confirmed
	// empirically (2026-12-11) that a request with schedule=true can
	// still come back "DISABLED" in this same response, while an
	// immediate follow-up GET already reports "ENABLED" — scheduling
	// this definition with the live scheduler evidently isn't
	// synchronous with the write itself. A follow-up GET (same remedy as
	// CreateInput's own follow-up GetInput, different root cause) gets
	// the authoritative state.
	full, err := c.GetEventDefinition(ctx, created.ID)
	if err != nil {
		return nil, err
	}
	if full == nil {
		// Shouldn't happen — it was just created — but fall back to the
		// create response rather than silently dropping its data.
		return &created, nil
	}
	return full, nil
}

// GetEventDefinition retrieves an event definition by ID.
// Endpoint: GET /events/definitions/{id}
func (c *GraylogClient) GetEventDefinition(ctx context.Context, id string) (*EventDefinition, error) {
	resp, err := c.do(ctx, http.MethodGet, "/events/definitions/"+url.PathEscape(id), nil)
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

	var definition EventDefinition
	if err := json.NewDecoder(resp.Body).Decode(&definition); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &definition, nil
}

// eventDefinitionsResponse wraps the GET /events/definitions list
// response shape (confirmed empirically, 2026-12-17): a paginated
// envelope (total/page/per_page/count/query/context) with bare
// EventDefinition-compatible objects (plus several fields this provider
// doesn't model, like _scope/_entity_source/updated_at/matched_at/
// scheduler, harmlessly ignored by json.Unmarshal) under
// "event_definitions".
type eventDefinitionsResponse struct {
	EventDefinitions []EventDefinition `json:"event_definitions"`
}

// ListEventDefinitions retrieves every event definition.
// Endpoint: GET /events/definitions
func (c *GraylogClient) ListEventDefinitions(ctx context.Context) ([]EventDefinition, error) {
	resp, err := c.do(ctx, http.MethodGet, "/events/definitions", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var list eventDefinitionsResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return list.EventDefinitions, nil
}

// GetEventDefinitionByTitle finds a single event definition by title.
// Graylog does not enforce title uniqueness, so this errors on more than
// one match — same pattern as GetStreamByTitle.
func (c *GraylogClient) GetEventDefinitionByTitle(ctx context.Context, title string) (*EventDefinition, error) {
	definitions, err := c.ListEventDefinitions(ctx)
	if err != nil {
		return nil, err
	}

	var matches []EventDefinition
	for i := range definitions {
		if definitions[i].Title == title {
			matches = append(matches, definitions[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d event definitions match title %q, use id instead", len(matches), title)
	}
}

// UpdateEventDefinition updates an existing event definition. def.ID is
// set to id before sending — confirmed empirically that, like
// EventNotification, the body must include "id" matching the path.
// schedule behaves the same as on CreateEventDefinition, symmetric in
// both directions (confirmed empirically, 2026-12-11: PUT with
// schedule=false disables a previously-enabled definition the same way
// Create does). The response is the full updated object directly.
// Endpoint: PUT /events/definitions/{id}
func (c *GraylogClient) UpdateEventDefinition(ctx context.Context, id string, def EventDefinition, schedule bool) (*EventDefinition, error) {
	def.ID = id
	jsonData, err := json.Marshal(def)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	query := url.Values{"schedule": {fmt.Sprintf("%t", schedule)}}
	resp, err := c.do(ctx, http.MethodPut, "/events/definitions/"+url.PathEscape(id)+"?"+query.Encode(), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var updated EventDefinition
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}

	// Defensive follow-up GET, same reasoning as
	// CreateEventDefinition's — not independently confirmed to race the
	// same way on Update (the one PUT tested directly did report the
	// correct state immediately), but cheap insurance against the same
	// class of eventual-consistency issue.
	full, err := c.GetEventDefinition(ctx, id)
	if err != nil {
		return nil, err
	}
	if full == nil {
		return &updated, nil
	}
	return full, nil
}

// DeleteEventDefinition deletes an event definition. Confirmed
// empirically that this endpoint returns 200 on a normal delete but 204
// on an already-deleted ID (both treated as success here); 404 is
// treated as success too, same convention as every other Delete* in
// this package.
// Endpoint: DELETE /events/definitions/{id}
func (c *GraylogClient) DeleteEventDefinition(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/events/definitions/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return apiError(resp)
	}
	return nil
}
