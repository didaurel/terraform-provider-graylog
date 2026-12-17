// inputs.go - CRUD methods for Graylog inputs
//
// Input configuration varies entirely by input type (syslog UDP has
// bind_address/port/recv_buffer_size, AWS inputs have completely
// different keys, etc.) — there's no single fixed schema to model, so
// Configuration is a generic map, exposed to Terraform as a JSON string
// (see stream_rule... no, see input_resource.go's "configuration"
// attribute) rather than hand-writing a schema per input type.
//
// Also note the read/write field name asymmetry: the create/update
// request body uses "configuration", but GET responses return the same
// data under "attributes" — confirmed empirically (POST accepted
// "configuration" with 201, the stored object's GET response has it under
// "attributes"). Two separate Go types reflect this honestly instead of
// hiding it behind one dual-purpose field.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Input represents a Graylog input, as returned by GET. StaticFields is
// always present (an empty object, never omitted, confirmed empirically)
// even when no static field has ever been added.
type Input struct {
	ID            string                 `json:"id,omitempty"`
	Title         string                 `json:"title"`
	Type          string                 `json:"type"`
	Global        bool                   `json:"global,omitempty"`
	Attributes    map[string]interface{} `json:"attributes,omitempty"`
	CreatorUserID string                 `json:"creator_user_id,omitempty"`
	CreatedAt     string                 `json:"created_at,omitempty"`
	StaticFields  map[string]string      `json:"static_fields,omitempty"`
}

// inputWriteRequest is the body shape for POST/PUT (see package doc
// comment for why this isn't just Input).
type inputWriteRequest struct {
	Title         string                 `json:"title"`
	Type          string                 `json:"type"`
	Global        bool                   `json:"global"`
	Configuration map[string]interface{} `json:"configuration"`
}

// inputWriteResponse is all POST/PUT actually return.
type inputWriteResponse struct {
	ID string `json:"id"`
}

// InputTypeField is one configuration field's metadata, as returned by
// GET /system/inputs/types/{type}. Only IsEncrypted is used by this
// provider (see GetInputType), but the field names match Graylog's own
// JSON for clarity if more are needed later.
type InputTypeField struct {
	IsEncrypted bool `json:"is_encrypted"`
}

// InputTypeDefinition describes a Graylog input type's configuration
// fields — fetched to authoritatively tell which configuration keys are
// secret (is_encrypted: true), since Graylog's actual API responses for
// an encrypted value's current state are not a reliable way to tell on
// their own (see EncryptedFieldNames' doc comment).
type InputTypeDefinition struct {
	Type                   string                    `json:"type"`
	RequestedConfiguration map[string]InputTypeField `json:"requested_configuration"`
}

// EncryptedFieldNames returns the set of configuration keys that are
// secret (is_encrypted: true) for this input type — the authoritative
// source for "is this field a secret", confirmed empirically to matter:
// Graylog represents an already-set encrypted value differently depending
// on which endpoint returns it (GET /system/inputs/{id}'s single-object
// response uses {"is_set": true}, GET /system/inputs' list response uses
// {"encrypted_value": "...", "salt": "..."} instead), so detecting "is
// this an encrypted field" from the value's shape alone is fragile.
func (d *InputTypeDefinition) EncryptedFieldNames() map[string]bool {
	names := make(map[string]bool, len(d.RequestedConfiguration))
	for key, field := range d.RequestedConfiguration {
		if field.IsEncrypted {
			names[key] = true
		}
	}
	return names
}

// GetInputType retrieves an input type's configuration field metadata.
// Returns nil (no error) if the type doesn't exist (e.g. a typo, or a
// plugin-provided type not installed on this instance) rather than
// erroring, since callers treat "no metadata" as "no known encrypted
// fields" rather than a hard failure.
//
// Memoized per input type on the client (inputTypeCache): this is called
// on every graylog_input Read and ModifyPlan, but a type's field metadata
// is static for the life of a Graylog version, so there's no reason to
// repeat the request for the same type across every resource instance of
// that type, every single plan/apply.
// Endpoint: GET /system/inputs/types/{type}
func (c *GraylogClient) GetInputType(ctx context.Context, inputType string) (*InputTypeDefinition, error) {
	if cached, ok := c.inputTypeCache.Load(inputType); ok {
		def, _ := cached.(*InputTypeDefinition)
		return def, nil
	}

	resp, err := c.do(ctx, http.MethodGet, "/system/inputs/types/"+url.PathEscape(inputType), nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		c.inputTypeCache.Store(inputType, (*InputTypeDefinition)(nil))
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var def InputTypeDefinition
	if err := json.NewDecoder(resp.Body).Decode(&def); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	c.inputTypeCache.Store(inputType, &def)
	return &def, nil
}

// GetInput retrieves an input by ID
// Endpoint: GET /system/inputs/{id}
func (c *GraylogClient) GetInput(ctx context.Context, id string) (*Input, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/inputs/"+url.PathEscape(id), nil)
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

	var input Input
	if err := json.NewDecoder(resp.Body).Decode(&input); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &input, nil
}

// inputsResponse is the envelope GET /system/inputs returns.
type inputsResponse struct {
	Inputs []Input `json:"inputs"`
}

// ListInputs retrieves every input.
// Endpoint: GET /system/inputs
func (c *GraylogClient) ListInputs(ctx context.Context) ([]Input, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/inputs", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var list inputsResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return list.Inputs, nil
}

// GetInputByTitle finds an input by its title. Returns nil (no error) if
// no input has that title, and an error if more than one does — same
// non-unique-title reasoning as GetStreamByTitle/GetIndexSetByTitle.
func (c *GraylogClient) GetInputByTitle(ctx context.Context, title string) (*Input, error) {
	inputs, err := c.ListInputs(ctx)
	if err != nil {
		return nil, err
	}

	var matches []Input
	for i := range inputs {
		if inputs[i].Title == title {
			matches = append(matches, inputs[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d inputs match title %q, use id instead", len(matches), title)
	}
}

// CreateInput creates a new global input and returns the full object (the
// create response only contains the new ID).
// Endpoint: POST /system/inputs
func (c *GraylogClient) CreateInput(ctx context.Context, title, inputType string, configuration map[string]interface{}) (*Input, error) {
	jsonData, err := json.Marshal(inputWriteRequest{
		Title:         title,
		Type:          inputType,
		Global:        true,
		Configuration: configuration,
	})
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/system/inputs", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var created inputWriteResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}

	return c.GetInput(ctx, created.ID)
}

// UpdateInput updates an existing input and returns the full updated
// object (the update response only contains the ID, same as create).
// Endpoint: PUT /system/inputs/{id}
func (c *GraylogClient) UpdateInput(ctx context.Context, id, title, inputType string, configuration map[string]interface{}) (*Input, error) {
	jsonData, err := json.Marshal(inputWriteRequest{
		Title:         title,
		Type:          inputType,
		Global:        true,
		Configuration: configuration,
	})
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/system/inputs/"+url.PathEscape(id), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	return c.GetInput(ctx, id)
}

// DeleteInput deletes an input.
// Endpoint: DELETE /system/inputs/{id}
func (c *GraylogClient) DeleteInput(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/system/inputs/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the desired end state (the input doesn't exist) is
	// already reached — e.g. it was deleted outside Terraform between
	// plan and apply. Treating that as an error would leave the resource
	// stuck in state forever requiring a manual `state rm` (same
	// convention as e.g. the AWS provider's deletes).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}

// staticFieldRequest is the body shape for POST .../staticfields.
type staticFieldRequest struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// AddInputStaticField adds (or overwrites, if key already exists — this is
// an upsert, confirmed empirically: re-POSTing an existing key with a new
// value replaces the old one, still returning 201) a static field on an
// input. There is no PUT/bulk-replace endpoint for static fields, only
// this per-key add and DeleteInputStaticField below — a full
// resource-level update must diff old vs. new and call the two
// accordingly.
// Endpoint: POST /system/inputs/{inputId}/staticfields
func (c *GraylogClient) AddInputStaticField(ctx context.Context, inputID, key, value string) error {
	jsonData, err := json.Marshal(staticFieldRequest{Key: key, Value: value})
	if err != nil {
		return fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/system/inputs/"+url.PathEscape(inputID)+"/staticfields", bytes.NewBuffer(jsonData))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}

// DeleteInputStaticField removes a static field from an input.
// Endpoint: DELETE /system/inputs/{inputId}/staticfields/{key}
func (c *GraylogClient) DeleteInputStaticField(ctx context.Context, inputID, key string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/system/inputs/"+url.PathEscape(inputID)+"/staticfields/"+url.PathEscape(key), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the key is already gone — treat as success (see
	// DeleteInput for why).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}

// InputState represents a Graylog input's run state on one cluster node (a
// separate resource from the input definition itself — see package doc
// comment for the general read/write asymmetry theme, and
// StartInputCluster/StopInputCluster below for the specifics). "message_input"
// (a redundant copy of the Input itself) and the failure-detail fields are
// in the raw response too but aren't needed here, only State is.
type InputState struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// ListClusterInputStates retrieves every input's run state on every node,
// keyed by node ID. The single-node /system/inputstates/{id} endpoint
// (used in an earlier version of this provider) only acts on the node that
// happens to receive the request — per that endpoint's own error message
// ("No input state for input id ... on this node"), confirming it's
// node-scoped. The actual multi-node consequence (a global input managed
// by graylog_input showing different started/state on each refresh,
// depending on which node answers) is inferred from that, not reproduced
// against a real multi-node cluster — this dev instance only has one node.
// /cluster/inputstates (used by ListClusterInputStates/StartInputCluster/
// StopInputCluster) acts and reports across the whole cluster instead,
// confirmed empirically (PUT/DELETE/GET all keyed by node ID in their
// response). There is no per-input filter on this endpoint, so finding one
// input's state means scanning every node's list — the resource layer does
// the aggregation (see aggregateInputState in the provider package), since
// "started"/"state" need to reconcile potentially-different per-node
// results into one value, not just extract a single one.
// Endpoint: GET /cluster/inputstates
func (c *GraylogClient) ListClusterInputStates(ctx context.Context) (map[string][]InputState, error) {
	resp, err := c.do(ctx, http.MethodGet, "/cluster/inputstates", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var states map[string][]InputState
	if err := json.NewDecoder(resp.Body).Decode(&states); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return states, nil
}

// StartInputCluster starts (or restarts) an input on every cluster node.
// Confirmed empirically: a freshly created input is already running on its
// own on every node (Graylog starts it automatically, unlike streams which
// are created paused) — this is only needed to (re)start one that was
// explicitly stopped.
// Endpoint: PUT /cluster/inputstates/{inputId}
func (c *GraylogClient) StartInputCluster(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodPut, "/cluster/inputstates/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return apiError(resp)
	}
	return nil
}

// StopInputCluster stops an input on every cluster node without deleting it.
// Endpoint: DELETE /cluster/inputstates/{inputId}
func (c *GraylogClient) StopInputCluster(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/cluster/inputstates/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 here means there's already no running state (already stopped,
	// or the input itself is gone) — already-reached desired end state,
	// same "404 = success" convention as DeleteInput.
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return apiError(resp)
	}
	return nil
}
