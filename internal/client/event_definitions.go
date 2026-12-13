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

// eventDefinitionConfigKeys lists, per processor type, the config keys
// this provider manages — the ones Graylog actually requires on create,
// plus "conditions" (needed for a real threshold alert — see below). A
// type NOT in this map is passed through unfiltered (every key the
// response returns becomes part of state as-is): this registry only
// exists because aggregation-v1 specifically echoes back several extra
// keys with harmless defaults even when a request never set them
// (filters, query_parameters, stream_categories, use_cron_scheduling,
// cron_expression, cron_timezone — confirmed empirically, 2026-12-11: a
// 7-key request came back with 15 keys). Mapping every echoed key
// verbatim into state would create a permanent diff against a user's
// intentionally minimal config, and those extra keys' own shapes haven't
// been verified against this provider yet — same "only claim what's
// been checked" reasoning as NotificationSecretKeys. A key the registry
// doesn't recognize for a registered type is rejected at Create/Update
// time (see event_definition_resource.go) rather than silently dropped
// on Read, so a value the user explicitly set is never thrown away
// unannounced.
//
// "series" and "conditions" are both opaque JSON as far as this
// provider is concerned — their *sub*-shape isn't modeled in Go, it's
// whatever JSON the user writes into the "config" attribute's string.
// Confirmed empirically, 2026-12-12, against this Graylog instance:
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
//
// "use_cron_scheduling"/"cron_expression"/"cron_timezone" are an
// alternative to the fixed "execute_every_ms" interval. Confirmed
// empirically, 2026-12-13: cron_expression takes a 6-field Quartz
// expression (seconds first, e.g. "0 */5 * * * ?" for every 5
// minutes — NOT standard 5-field cron), cron_timezone an IANA zone id
// (e.g. "UTC"); both search_within_ms and execute_every_ms remain
// required even when use_cron_scheduling is true (confirmed via a
// direct 400 — "Missing required properties: searchWithinMs
// executeEveryMs" — when they were omitted), so this provider doesn't
// special-case them away.
//
// "use_cron_scheduling" surfaced a variant of the same padding problem
// its own doc comment above describes, but with a non-null default:
// confirmed empirically, 2026-12-13, that an omitted
// "use_cron_scheduling" always echoes back as the literal boolean
// false, not null — the "v != nil" check that filters "conditions"/
// "cron_expression"/"cron_timezone" (all null-by-default) doesn't
// catch this. eventDefinitionConfigKeyDefaults below registers that
// specific default so filterConfigToKnownKeys can drop it the same
// way. A consequence: a user who explicitly sets
// "use_cron_scheduling = false" in their own config (rather than
// omitting it, which means the same thing) will see a permanent diff,
// since the filtered state can never distinguish "explicitly false"
// from "defaulted to false" — intentionally left unhandled rather than
// guessed at, since Graylog's response gives this provider no way to
// tell the two apart. Omit the key for interval scheduling; set it to
// true for cron.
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
	},
}

// eventDefinitionConfigKeyDefaults registers, per processor type and
// config key, a non-null default value that Graylog echoes back when
// the key was never set — see eventDefinitionConfigKeys' doc comment
// for why this exists alongside the plain "v != nil" check.
// filterConfigToKnownKeys drops a key whose response value equals its
// registered default here, in addition to dropping null values.
var eventDefinitionConfigKeyDefaults = map[string]map[string]interface{}{
	"aggregation-v1": {
		"use_cron_scheduling": false,
	},
}

// EventDefinitionConfigKeyDefault returns the registered default value
// for a processor type's config key, and whether one is registered at
// all (see eventDefinitionConfigKeyDefaults' doc comment).
func EventDefinitionConfigKeyDefault(processorType, key string) (interface{}, bool) {
	defaults, ok := eventDefinitionConfigKeyDefaults[processorType]
	if !ok {
		return nil, false
	}
	v, ok := defaults[key]
	return v, ok
}

// EventDefinitionConfigKeys returns the set of config keys this
// provider manages for a processor type, and whether that type is
// registered at all (see eventDefinitionConfigKeys' doc comment for
// what "registered" means and why an unregistered type is NOT an
// error — it just isn't filtered/validated).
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
