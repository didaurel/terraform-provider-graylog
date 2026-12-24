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
	"context"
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
	return doJSON[Pipeline](ctx, c, http.MethodGet, "/system/pipelines/pipeline/"+url.PathEscape(id), nil, notFoundIsNil())
}

// ListPipelines retrieves every pipeline. Unlike most list endpoints in
// this provider, this one returns a bare JSON array, not an {"x": [...]}
// envelope — confirmed empirically.
// Endpoint: GET /system/pipelines/pipeline
func (c *GraylogClient) ListPipelines(ctx context.Context) ([]Pipeline, error) {
	pipelines, err := doJSON[[]Pipeline](ctx, c, http.MethodGet, "/system/pipelines/pipeline", nil)
	if err != nil {
		return nil, err
	}
	return *pipelines, nil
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
	return doJSON[Pipeline](ctx, c, http.MethodPost, "/system/pipelines/pipeline", pipeline, accept(http.StatusCreated, http.StatusOK))
}

// UpdatePipeline updates an existing pipeline. This is a full replace:
// omitting Description clears it.
// Endpoint: PUT /system/pipelines/pipeline/{pipelineId}
func (c *GraylogClient) UpdatePipeline(ctx context.Context, id string, pipeline *Pipeline) (*Pipeline, error) {
	return doJSON[Pipeline](ctx, c, http.MethodPut, "/system/pipelines/pipeline/"+url.PathEscape(id), pipeline)
}

// DeletePipeline deletes a pipeline.
// Endpoint: DELETE /system/pipelines/pipeline/{pipelineId}
func (c *GraylogClient) DeletePipeline(ctx context.Context, id string) error {
	// A 404 means the pipeline is already gone — treat as success (see
	// DeleteInput for why).
	return c.doNoContent(ctx, http.MethodDelete, "/system/pipelines/pipeline/"+url.PathEscape(id), nil,
		accept(http.StatusNoContent, http.StatusOK), notFoundIsOK())
}
