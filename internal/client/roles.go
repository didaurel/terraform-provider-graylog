// roles.go - CRUD methods for Graylog roles
package client

import (
	"context"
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

// GetRole retrieves a role by name (nil if it doesn't exist)
// Endpoint: GET /roles/{rolename}
func (c *GraylogClient) GetRole(ctx context.Context, name string) (*Role, error) {
	return doJSON[Role](ctx, c, http.MethodGet, "/roles/"+url.PathEscape(name), nil, notFoundIsNil())
}

// CreateRole creates a new role
// Endpoint: POST /roles
func (c *GraylogClient) CreateRole(ctx context.Context, role *Role) (*Role, error) {
	return doJSON[Role](ctx, c, http.MethodPost, "/roles", role, accept(http.StatusCreated, http.StatusOK))
}

// UpdateRole updates an existing role
// Endpoint: PUT /roles/{rolename}
func (c *GraylogClient) UpdateRole(ctx context.Context, name string, role *Role) (*Role, error) {
	return doJSON[Role](ctx, c, http.MethodPut, "/roles/"+url.PathEscape(name), role)
}

// DeleteRole deletes a role. A 404 means the role is already gone — treated
// as success (see DeleteInput for why).
// Endpoint: DELETE /roles/{rolename}
func (c *GraylogClient) DeleteRole(ctx context.Context, name string) error {
	return c.doNoContent(ctx, http.MethodDelete, "/roles/"+url.PathEscape(name), nil,
		accept(http.StatusNoContent, http.StatusOK), notFoundIsOK())
}
