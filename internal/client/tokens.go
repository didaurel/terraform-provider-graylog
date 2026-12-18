// tokens.go - CRUD methods for Graylog user API tokens
//
// Graylog's token API is deliberately minimal: generate (POST) and revoke
// (DELETE), with no update/renew endpoint (confirmed against the server's
// own Swagger metadata at /api/api-docs/users). The raw secret is returned
// exactly once, in the generate response, and never again afterward — a
// later GET of the token list returns only id/name/last_access/created_at/
// expires_at. All identifiers are by the user's server-assigned ID, not
// username (same "wants ID not username" pattern as UpdateUser).
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// Token represents a single Graylog API access token.
//
// Secret is only ever populated by GenerateToken's response — the list and
// get-by-id paths never return it, since Graylog shows the raw value once.
type Token struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Secret     string `json:"token,omitempty"`
	LastAccess string `json:"last_access"`
	CreatedAt  string `json:"created_at,omitempty"`
	ExpiresAt  string `json:"expires_at,omitempty"`
}

// tokenListResponse wraps the GET .../tokens response shape
type tokenListResponse struct {
	Tokens []Token `json:"tokens"`
}

// generateTokenRequest is the optional POST body — confirmed via the
// server's own Swagger model (UsersResource__GenerateTokenTTL): a single
// "token_ttl" field of free-form type, accepting an ISO-8601 duration
// string (e.g. "P365D"). Without it, Graylog applies its own default
// (30 days, observed empirically).
type generateTokenRequest struct {
	TokenTTL string `json:"token_ttl,omitempty"`
}

// ListTokens retrieves all API tokens for a user. A 404 (the user itself
// no longer exists — confirmed empirically: deleting a user and then
// listing its tokens returns {"message":"Couldn't find user with ID
// <...>"}) is treated as an empty list rather than an error, so callers
// like GetToken/the resource's Read fall through to their normal
// not-found handling instead of erroring on every subsequent plan.
// Endpoint: GET /users/{userId}/tokens
func (c *GraylogClient) ListTokens(ctx context.Context, userID string) ([]Token, error) {
	resp, err := c.do(ctx, http.MethodGet, "/users/"+url.PathEscape(userID)+"/tokens", nil)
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

	var list tokenListResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return list.Tokens, nil
}

// GetToken finds a single token by ID within a user's token list. Returns
// nil (no error) if no token with that ID exists, since there is no
// dedicated get-by-id endpoint — only the list.
func (c *GraylogClient) GetToken(ctx context.Context, userID, tokenID string) (*Token, error) {
	tokens, err := c.ListTokens(ctx, userID)
	if err != nil {
		return nil, err
	}

	for _, t := range tokens {
		if t.ID == tokenID {
			return &t, nil
		}
	}
	return nil, nil
}

// GetTokenByName finds a single token by name within a user's token list.
// Graylog does not enforce token name uniqueness (confirmed: nothing stops
// generating two tokens with the same name for the same user), so this
// errors on more than one match the same way GetStreamByTitle does.
func (c *GraylogClient) GetTokenByName(ctx context.Context, userID, name string) (*Token, error) {
	tokens, err := c.ListTokens(ctx, userID)
	if err != nil {
		return nil, err
	}

	var matches []Token
	for i := range tokens {
		if tokens[i].Name == name {
			matches = append(matches, tokens[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d tokens for user %s match name %q, use id instead", len(matches), userID, name)
	}
}

// GenerateToken creates a new API token for a user. ttl is an optional
// ISO-8601 duration string (e.g. "P90D"); pass "" to use Graylog's default.
//
// The response only contains id/name/token/last_access — created_at and
// expires_at are not returned here (confirmed empirically), so callers
// that need them must follow up with ListTokens/GetToken.
// Endpoint: POST /users/{userId}/tokens/{name}
func (c *GraylogClient) GenerateToken(ctx context.Context, userID, name, ttl string) (*Token, error) {
	// io.Reader, not *bytes.Buffer: a nil *bytes.Buffer assigned to an
	// io.Reader variable is a non-nil interface wrapping a nil pointer, so
	// c.do's own `body != nil` check (used to decide whether to set
	// Content-Type) would wrongly see it as present. Leaving reqBody as
	// its zero value (a true nil io.Reader) when there's no TTL avoids that.
	var reqBody io.Reader
	if ttl != "" {
		var body bytes.Buffer
		if err := json.NewEncoder(&body).Encode(generateTokenRequest{TokenTTL: ttl}); err != nil {
			return nil, fmt.Errorf("error marshaling JSON: %w", err)
		}
		reqBody = &body
	}

	path := "/users/" + url.PathEscape(userID) + "/tokens/" + url.PathEscape(name)
	resp, err := c.do(ctx, http.MethodPost, path, reqBody)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, apiError(resp)
	}

	var token Token
	if err := json.NewDecoder(resp.Body).Decode(&token); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &token, nil
}

// RevokeToken deletes an API token. idOrToken accepts either the token's
// ID or its raw secret value (per Graylog's own Swagger parameter name,
// "idOrToken") — this client always passes the ID, which it already has
// in Terraform state.
// Endpoint: DELETE /users/{userId}/tokens/{idOrToken}
func (c *GraylogClient) RevokeToken(ctx context.Context, userID, idOrToken string) error {
	path := "/users/" + url.PathEscape(userID) + "/tokens/" + url.PathEscape(idOrToken)
	resp, err := c.do(ctx, http.MethodDelete, path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the token (or its parent user) is already gone — treat
	// as success (see DeleteInput for why).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
