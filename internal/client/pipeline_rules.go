// pipeline_rules.go - CRUD methods for Graylog pipeline rules
//
// Graylog addresses pipeline rules by an opaque server-assigned ID, same as
// grok patterns. Unlike grok patterns, "title" IS renamable in place (a real
// PUT with a new title succeeds, 200, no replace needed — confirmed
// empirically) but IS subject to a uniqueness constraint enforced by a
// MongoDB unique index: a duplicate title fails, but as a raw HTTP 500 with
// a MongoDB WriteError message, not a clean 400 — Graylog doesn't
// pre-validate this before attempting the write.
//
// "description" is genuinely nullable (confirmed: omitted on create -> null,
// not ""), unlike every other resource in this provider that pads an unset
// description to "" — so this is the one resource where Description must NOT
// get a schema Default(""), and PUT is a true full-replace: omitting
// "description" from the body clears an existing one back to null
// (confirmed empirically), so Description here is *string with
// `omitempty`, not a plain string.
//
// An invalid rule source (GRL syntax/semantic errors) is rejected outright
// with HTTP 400 and a body that is a bare JSON array of
// {type, line, position_in_line, reason} objects — NOT wrapped in the usual
// {"type":"ApiError","message":...} shape, but apiError() just dumps the raw
// body either way, so no special-casing is needed to surface it usefully.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// PipelineRule represents a Graylog pipeline rule.
//
// Title is NOT settable, despite the API accepting it in the request body
// (confirmed empirically, 2026-12-14): Graylog derives the real title from
// the `rule "NAME"` line inside Source, overwriting whatever "title" was
// sent — a POST with title="a" and `rule "b"` in the source comes back
// with title="b". Title has `omitempty` here and this provider never sets
// it on Create/Update, since there's nothing meaningful to send (every
// test configuration happened to use the same string for both, masking
// this until a deliberately-divergent test caught it).
type PipelineRule struct {
	ID          string  `json:"id,omitempty"`
	Title       string  `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Source      string  `json:"source"`
	CreatedAt   string  `json:"created_at,omitempty"`
	ModifiedAt  string  `json:"modified_at,omitempty"`
	Scope       string  `json:"_scope,omitempty"`
}

// GetPipelineRule retrieves a pipeline rule by ID.
// Endpoint: GET /system/pipelines/rule/{ruleId}
func (c *GraylogClient) GetPipelineRule(ctx context.Context, id string) (*PipelineRule, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/pipelines/rule/"+url.PathEscape(id), nil)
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

	var rule PipelineRule
	if err := json.NewDecoder(resp.Body).Decode(&rule); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &rule, nil
}

// ListPipelineRules retrieves every pipeline rule. Like
// ListPipelines, this returns a bare JSON array, not an {"x": [...]}
// envelope — confirmed empirically.
// Endpoint: GET /system/pipelines/rule
func (c *GraylogClient) ListPipelineRules(ctx context.Context) ([]PipelineRule, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/pipelines/rule", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var rules []PipelineRule
	if err := json.NewDecoder(resp.Body).Decode(&rules); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return rules, nil
}

// GetPipelineRuleByTitle finds a pipeline rule by its title. Pipeline
// rule titles are enforced unique by a MongoDB index (see this
// package's doc comment), but the same ambiguous-match handling as
// GetPipelineByTitle is kept here anyway, for the same reasons.
func (c *GraylogClient) GetPipelineRuleByTitle(ctx context.Context, title string) (*PipelineRule, error) {
	rules, err := c.ListPipelineRules(ctx)
	if err != nil {
		return nil, err
	}

	var matches []PipelineRule
	for i := range rules {
		if rules[i].Title == title {
			matches = append(matches, rules[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d pipeline rules match title %q, use id instead", len(matches), title)
	}
}

// CreatePipelineRule creates a new pipeline rule.
// Endpoint: POST /system/pipelines/rule
func (c *GraylogClient) CreatePipelineRule(ctx context.Context, rule *PipelineRule) (*PipelineRule, error) {
	jsonData, err := json.Marshal(rule)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/system/pipelines/rule", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var created PipelineRule
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &created, nil
}

// UpdatePipelineRule updates an existing pipeline rule. This is a full
// replace (see package doc comment): omitting Description clears it.
// Endpoint: PUT /system/pipelines/rule/{ruleId}
func (c *GraylogClient) UpdatePipelineRule(ctx context.Context, id string, rule *PipelineRule) (*PipelineRule, error) {
	jsonData, err := json.Marshal(rule)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/system/pipelines/rule/"+url.PathEscape(id), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var updated PipelineRule
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &updated, nil
}

// DeletePipelineRule deletes a pipeline rule.
// Endpoint: DELETE /system/pipelines/rule/{ruleId}
func (c *GraylogClient) DeletePipelineRule(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/system/pipelines/rule/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the rule is already gone — treat as success (see
	// DeleteInput for why).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
