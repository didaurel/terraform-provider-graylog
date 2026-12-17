// pipelines.go - CRUD methods for Graylog pipelines
//
// Same shape/behavior as pipeline rules (see pipeline_rules.go's doc
// comment for the shared empirical findings: nullable description, full
// -replace PUT, duplicate title -> raw HTTP 500 MongoDB write error). One
// real difference confirmed empirically: Graylog does NOT validate that a
// pipeline's source actually references existing rule titles — a "rule
// \"typo'd_or_deleted_rule\"" inside a stage is accepted at create/update
// time with no error, and only fails silently at processing time. A
// genuinely malformed source (doesn't even parse as "pipeline \"x\" ...")
// can also surface as a raw HTTP 500 Java NullPointerException rather than
// the clean 400 array of parse errors a merely-invalid-but-parseable source
// gets — apiError() surfaces either shape as-is, no special-casing needed.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Pipeline represents a Graylog pipeline.
//
// Title is NOT settable, same reasoning (and same empirical confirmation)
// as PipelineRule.Title: Graylog derives it from the `pipeline "NAME"`
// line inside Source, overwriting whatever "title" was sent.
type Pipeline struct {
	ID          string  `json:"id,omitempty"`
	Title       string  `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Source      string  `json:"source"`
	CreatedAt   string  `json:"created_at,omitempty"`
	ModifiedAt  string  `json:"modified_at,omitempty"`
	Scope       string  `json:"_scope,omitempty"`
}

// GetPipeline retrieves a pipeline by ID.
// Endpoint: GET /system/pipelines/pipeline/{pipelineId}
func (c *GraylogClient) GetPipeline(ctx context.Context, id string) (*Pipeline, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/pipelines/pipeline/"+url.PathEscape(id), nil)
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

	var pipeline Pipeline
	if err := json.NewDecoder(resp.Body).Decode(&pipeline); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &pipeline, nil
}

// ListPipelines retrieves every pipeline. Unlike most list endpoints in
// this provider, this one returns a bare JSON array, not an {"x": [...]}
// envelope — confirmed empirically.
// Endpoint: GET /system/pipelines/pipeline
func (c *GraylogClient) ListPipelines(ctx context.Context) ([]Pipeline, error) {
	resp, err := c.do(ctx, http.MethodGet, "/system/pipelines/pipeline", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var pipelines []Pipeline
	if err := json.NewDecoder(resp.Body).Decode(&pipelines); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return pipelines, nil
}

// GetPipelineByTitle finds a pipeline by its title. Pipeline titles are
// enforced unique by a MongoDB index (see this package's doc comment),
// but the same ambiguous-match handling as GetStreamByTitle is kept here
// anyway, consistent with every other *ByTitle lookup in this provider
// rather than assuming that constraint can never be bypassed (e.g. two
// pipelines imported from different content packs).
func (c *GraylogClient) GetPipelineByTitle(ctx context.Context, title string) (*Pipeline, error) {
	pipelines, err := c.ListPipelines(ctx)
	if err != nil {
		return nil, err
	}

	var matches []Pipeline
	for i := range pipelines {
		if pipelines[i].Title == title {
			matches = append(matches, pipelines[i])
		}
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		return nil, fmt.Errorf("%d pipelines match title %q, use id instead", len(matches), title)
	}
}

// CreatePipeline creates a new pipeline.
// Endpoint: POST /system/pipelines/pipeline
func (c *GraylogClient) CreatePipeline(ctx context.Context, pipeline *Pipeline) (*Pipeline, error) {
	jsonData, err := json.Marshal(pipeline)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/system/pipelines/pipeline", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var created Pipeline
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &created, nil
}

// UpdatePipeline updates an existing pipeline. This is a full replace:
// omitting Description clears it.
// Endpoint: PUT /system/pipelines/pipeline/{pipelineId}
func (c *GraylogClient) UpdatePipeline(ctx context.Context, id string, pipeline *Pipeline) (*Pipeline, error) {
	jsonData, err := json.Marshal(pipeline)
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/system/pipelines/pipeline/"+url.PathEscape(id), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var updated Pipeline
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &updated, nil
}

// DeletePipeline deletes a pipeline.
// Endpoint: DELETE /system/pipelines/pipeline/{pipelineId}
func (c *GraylogClient) DeletePipeline(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/system/pipelines/pipeline/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// A 404 means the pipeline is already gone — treat as success (see
	// DeleteInput for why).
	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
