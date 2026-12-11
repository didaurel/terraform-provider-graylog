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

// Input represents a Graylog input, as returned by GET.
type Input struct {
	ID            string                 `json:"id,omitempty"`
	Title         string                 `json:"title"`
	Type          string                 `json:"type"`
	Global        bool                   `json:"global,omitempty"`
	Attributes    map[string]interface{} `json:"attributes,omitempty"`
	CreatorUserID string                 `json:"creator_user_id,omitempty"`
	CreatedAt     string                 `json:"created_at,omitempty"`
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
