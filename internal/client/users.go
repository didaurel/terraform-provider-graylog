// users.go - CRUD methods for Graylog users
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// User represents a Graylog user account
//
// Graylog's write model (CreateUserRequest) requires separate first_name
// and last_name fields — full_name does not exist on write, it's only a
// read-only value Graylog computes from first_name/last_name (and can be
// present even when first_name/last_name are null, for legacy accounts
// such as the built-in "admin" user — confirmed via GET /api/users/admin).
// FullName is therefore omitempty and never populated when building a
// request: Create/Update only ever send FirstName/LastName.
type User struct {
	ID        string   `json:"id,omitempty"`
	Username  string   `json:"username"`
	Email     string   `json:"email"`
	FirstName string   `json:"first_name,omitempty"`
	LastName  string   `json:"last_name,omitempty"`
	FullName  string   `json:"full_name,omitempty"`
	Password  string   `json:"password,omitempty"`
	Roles     []string `json:"roles"`
	// Permissions is Graylog's legacy direct-permission-assignment field,
	// superseded by Roles. Still required (non-null) by the server on write
	// as of 7.1.8 — confirmed via a real "Null permissions" 400 error when
	// this field was omitted entirely. No omitempty: an empty slice must
	// still be marshaled as "[]", never left out of the request body.
	Permissions []string `json:"permissions"`
}

// GetUser retrieves a user by username
// Endpoint: GET /users/{username}
func (c *GraylogClient) GetUser(ctx context.Context, username string) (*User, error) {
	resp, err := c.do(ctx, http.MethodGet, "/users/"+url.PathEscape(username), nil)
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

	var user User
	if err := json.NewDecoder(resp.Body).Decode(&user); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &user, nil
}

// CreateUser creates a new user
// Endpoint: POST /users
func (c *GraylogClient) CreateUser(ctx context.Context, user *User) (*User, error) {
	jsonData, err := json.Marshal(user)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/users", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	// Graylog may not return the full user on creation, so we fetch it
	return c.GetUser(ctx, user.Username)
}

// UpdateUser updates an existing user.
//
// Unlike GET (which accepts the username), PUT requires the user's
// server-assigned ID in the URL — confirmed via a real empirical test:
// PUT /users/{username} fails on EVERY body (even a minimal one) with a
// 500 "state should be: hexString has 24 characters" error, because the
// path segment itself is being validated as a Mongo ObjectId. The same
// request succeeds (204) once the ID is used instead of the username.
//
// This endpoint's request model (Graylog's own ChangeUserRequest, per its
// Swagger metadata at /api/api-docs/users) has no password field at all —
// confirmed empirically: a password sent here is silently accepted (204)
// but never actually changes anything. Password changes have their own
// dedicated endpoint; see ChangePassword. user.Password is ignored by this
// method regardless of what the caller sets.
// Endpoint: PUT /users/{id}
func (c *GraylogClient) UpdateUser(ctx context.Context, id string, user *User) (*User, error) {
	// Copy rather than mutate the caller's struct — a client method
	// silently changing the object passed to it would be a surprising
	// side effect for anyone calling this later.
	body := *user
	body.Password = ""

	jsonData, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/users/"+url.PathEscape(id), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return nil, apiError(resp)
	}

	// Fetch the updated user to get the full state (by username, which GET
	// does accept)
	return c.GetUser(ctx, user.Username)
}

// changePasswordRequest is the body for ChangePassword. old_password is
// deliberately omitted: confirmed empirically (create a user, change its
// password via this endpoint with only "password" set while authenticated
// as an admin token, then verify the old password now fails and the new
// one works) that Graylog does not require it when the caller has
// sufficient privileges — it exists in the model for users changing their
// own password, which this provider (always acting as an admin/token) is
// not.
type changePasswordRequest struct {
	Password string `json:"password"`
}

// ChangePassword changes a user's password. This is a separate operation
// from UpdateUser — Graylog's PUT /users/{id} has no password field (see
// UpdateUser's doc comment); password changes go through their own
// endpoint instead.
// Endpoint: PUT /users/{id}/password
func (c *GraylogClient) ChangePassword(ctx context.Context, id, password string) error {
	jsonData, err := json.Marshal(changePasswordRequest{Password: password})
	if err != nil {
		return fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/users/"+url.PathEscape(id)+"/password", bytes.NewBuffer(jsonData))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return apiError(resp)
	}
	return nil
}

// DeleteUser deletes a user.
//
// Unlike UpdateUser, this one DOES take the username, not the ID —
// confirmed empirically: DELETE /users/{id} 404s ("Couldn't find user
// <id>") even for a user that demonstrably exists with that exact ID,
// while DELETE /users/{username} succeeds (204). Graylog's GET/PUT/DELETE
// trio on this resource is genuinely inconsistent about which identifier
// each one accepts — not a typo, verified by testing all three directly.
// Endpoint: DELETE /users/{username}
func (c *GraylogClient) DeleteUser(ctx context.Context, username string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/users/"+url.PathEscape(username), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the user is already gone — treat as success (see
	// DeleteInput for why).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
