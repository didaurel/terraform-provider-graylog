// roles.go - CRUD methods for Graylog roles
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Role represents a Graylog role
type Role struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	ReadOnly    bool     `json:"read_only"`
}

// RolesResponse represents the API response for the list of roles
type RolesResponse struct {
	Roles []Role `json:"roles"`
	Total int    `json:"total"`
}

// GetRole retrieves a role by name
// Endpoint: GET /roles/{rolename}
func (c *GraylogClient) GetRole(ctx context.Context, name string) (*Role, error) {
	resp, err := c.do(ctx, http.MethodGet, "/roles/"+url.PathEscape(name), nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil // Role not found (not an error)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var role Role
	if err := json.NewDecoder(resp.Body).Decode(&role); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &role, nil
}

// CreateRole creates a new role
// Endpoint: POST /roles
func (c *GraylogClient) CreateRole(ctx context.Context, role *Role) (*Role, error) {
	jsonData, err := json.Marshal(role)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/roles", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var createdRole Role
	if err := json.NewDecoder(resp.Body).Decode(&createdRole); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &createdRole, nil
}

// UpdateRole updates an existing role
// Endpoint: PUT /roles/{rolename}
func (c *GraylogClient) UpdateRole(ctx context.Context, name string, role *Role) (*Role, error) {
	jsonData, err := json.Marshal(role)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/roles/"+url.PathEscape(name), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var updatedRole Role
	if err := json.NewDecoder(resp.Body).Decode(&updatedRole); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &updatedRole, nil
}

// DeleteRole deletes a role
// Endpoint: DELETE /roles/{rolename}
func (c *GraylogClient) DeleteRole(ctx context.Context, name string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/roles/"+url.PathEscape(name), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the role is already gone — treat as success (see
	// DeleteInput for why).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	// 204 No Content = deletion succeeded
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
