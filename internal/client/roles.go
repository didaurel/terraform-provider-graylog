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

// AuthzRole is a role as listed by /authz/roles: same fields as Role plus
// its ID, which /roles/{name} doesn't return. Role IDs are what other
// objects reference (e.g. an authentication backend's default_roles).
type AuthzRole struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
	ReadOnly    bool     `json:"read_only"`
}

// ListAuthzRoles returns every role with its ID (paginated, items under
// "roles" — confirmed empirically, 2026-12-26).
// Endpoint: GET /authz/roles
func (c *GraylogClient) ListAuthzRoles(ctx context.Context) ([]AuthzRole, error) {
	return listAllPages[AuthzRole](ctx, c, "/authz/roles", "roles")
}

// GetRoleID returns the ID of the role named name, or "" if there is none.
// Exact, case-sensitive match.
func (c *GraylogClient) GetRoleID(ctx context.Context, name string) (string, error) {
	roles, err := c.ListAuthzRoles(ctx)
	if err != nil {
		return "", err
	}
	for _, r := range roles {
		if r.Name == name {
			return r.ID, nil
		}
	}
	return "", nil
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
