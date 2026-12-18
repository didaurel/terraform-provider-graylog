// authentication_backends.go - CRUD methods for Graylog authentication
// service backends (the modern replacement for the old single-purpose
// /system/ldap/settings endpoint, which 404s on this Graylog version —
// confirmed empirically). /system/authentication/services/backends is a
// common CRUD API for several backend types (LDAP, Active Directory, ...)
// discriminated by "config.type" — only "ldap" is modeled here.
//
// Every response (GET/POST/PUT) wraps the backend in {"backend": {...}},
// unlike every other resource in this provider, which returns the object
// directly — confirmed empirically across all three.
//
// Field names are snake_case on the wire (confirmed empirically: Graylog's
// own validation-error messages report missing-required-property names in
// camelCase, e.g. "userSearchBase", but those do NOT work as request body
// keys — the real keys are the snake_case ones below; same
// camelCase-in-error-vs-snake_case-on-wire trap as graylog_event_definition
// and graylog_lookup_data_adapter).
//
// config.transport_security is an enum serialized in lowercase ("none",
// "tls", "start_tls") — NOT the uppercase Java enum names ("NONE" is
// rejected with "Must be of type LDAPTransportSecurity"); confirmed via
// Graylog's own LDAPTransportSecurity.java source (@JsonProperty on each
// constant).
//
// config.system_user_password is write-only: a request sends it as a plain
// string (empty string is valid and means anonymous bind, confirmed
// empirically), but every response echoes back {"is_set": bool} instead of
// the real value, never the value itself. Modeled as interface{} here since
// the two shapes are incompatible — callers must not try to read this field
// back out of a GET/PUT response.
//
// POST returns HTTP 200, not 201 (confirmed empirically) — unlike almost
// every other "create" endpoint in this provider.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// LDAPServer is one entry in an LDAP authentication backend's "servers"
// failover list.
type LDAPServer struct {
	Host string `json:"host"`
	Port int64  `json:"port"`
}

// LDAPBackendConfig is the "config" shape for an LDAP-type authentication
// backend (config.type == "ldap").
type LDAPBackendConfig struct {
	Type                  string       `json:"type"`
	Servers               []LDAPServer `json:"servers"`
	TransportSecurity     string       `json:"transport_security"`
	VerifyCertificates    bool         `json:"verify_certificates"`
	SystemUserDN          string       `json:"system_user_dn"`
	SystemUserPassword    interface{}  `json:"system_user_password"`
	UserSearchBase        string       `json:"user_search_base"`
	UserSearchPattern     string       `json:"user_search_pattern"`
	UserUniqueIDAttribute string       `json:"user_unique_id_attribute"`
	UserNameAttribute     string       `json:"user_name_attribute"`
	UserFullNameAttribute string       `json:"user_full_name_attribute"`
	EmailAttributes       []string     `json:"email_attributes"`
}

// AuthenticationBackend represents a Graylog authentication service backend.
type AuthenticationBackend struct {
	ID                  string            `json:"id,omitempty"`
	Title               string            `json:"title"`
	Description         string            `json:"description"`
	DefaultRoles        []string          `json:"default_roles"`
	DefaultUserTimezone *string           `json:"default_user_timezone"`
	Config              LDAPBackendConfig `json:"config"`
}

// authBackendEnvelope mirrors the {"backend": {...}} wrapper every
// GET/POST/PUT response uses.
type authBackendEnvelope struct {
	Backend AuthenticationBackend `json:"backend"`
}

// GetAuthenticationBackend retrieves an authentication backend by ID.
// Endpoint: GET /system/authentication/services/backends/{id}
func (c *GraylogClient) GetAuthenticationBackend(ctx context.Context, id string) (*AuthenticationBackend, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/authentication/services/backends/"+url.PathEscape(id), nil)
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

	var envelope authBackendEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &envelope.Backend, nil
}

// authenticationBackendsResponse wraps the GET
// /system/authentication/services/backends list response shape (confirmed
// empirically, 2026-12-17): a paginated envelope (total/page/per_page/
// count/context) with bare AuthenticationBackend objects under
// "backends" — NOT individually wrapped in {"backend": {...}} the way a
// single GET-by-id response is. This asymmetry was confirmed directly
// (create one, then compare its single-GET response against its entry in
// the list response) rather than assumed from the single-GET shape.
type authenticationBackendsResponse struct {
	Backends []AuthenticationBackend `json:"backends"`
}

// ListAuthenticationBackends retrieves every authentication backend.
// Endpoint: GET /system/authentication/services/backends
func (c *GraylogClient) ListAuthenticationBackends(ctx context.Context) ([]AuthenticationBackend, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/authentication/services/backends", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var list authenticationBackendsResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return list.Backends, nil
}

// GetAuthenticationBackendByTitle finds a single authentication backend by
// title. Graylog does not enforce title uniqueness, so this errors on
// more than one match — same pattern as GetStreamByTitle.
func (c *GraylogClient) GetAuthenticationBackendByTitle(ctx context.Context, title string) (*AuthenticationBackend, error) {
	backends, err := c.ListAuthenticationBackends(ctx)
	if err != nil {
		return nil, err
	}

	var matches []AuthenticationBackend
	for i := range backends {
		if backends[i].Title == title {
			matches = append(matches, backends[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d authentication backends match title %q, use id instead", len(matches), title)
	}
}

// CreateAuthenticationBackend creates a new authentication backend.
// Endpoint: POST /system/authentication/services/backends
func (c *GraylogClient) CreateAuthenticationBackend(ctx context.Context, backend *AuthenticationBackend) (*AuthenticationBackend, error) {
	jsonData, err := json.Marshal(backend)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/system/authentication/services/backends", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	// Confirmed empirically: POST returns 200, not 201.
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, apiError(resp)
	}

	var envelope authBackendEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &envelope.Backend, nil
}

// UpdateAuthenticationBackend updates an existing authentication backend.
// Full replace: every field must be sent, not just the ones changing
// (matching the data adapter/cache pattern — not independently re-verified
// here for omitted-optional-config-keys, but system_user_password in
// particular must always be sent, even empty, since it's write-only and
// Graylog has nothing else to fall back to).
// Endpoint: PUT /system/authentication/services/backends/{id}
func (c *GraylogClient) UpdateAuthenticationBackend(ctx context.Context, id string, backend *AuthenticationBackend) (*AuthenticationBackend, error) {
	jsonData, err := json.Marshal(backend)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/system/authentication/services/backends/"+url.PathEscape(id), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var envelope authBackendEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &envelope.Backend, nil
}

// DeleteAuthenticationBackend deletes an authentication backend.
// Endpoint: DELETE /system/authentication/services/backends/{id}
func (c *GraylogClient) DeleteAuthenticationBackend(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/system/authentication/services/backends/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the backend is already gone — treat as success (see
	// DeleteInput for why).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
