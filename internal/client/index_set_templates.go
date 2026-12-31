// index_set_templates.go - CRUD methods for Graylog index set templates
//
// A template holds the settings the web interface pre-fills when creating
// an index set (IndexSetTemplateResource, 7.x). Index sets created through
// the API don't reference templates. Built-in templates are read-only,
// and the cluster's default template can't be deleted.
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

const indexSetTemplatesPath = "/system/indices/index_sets/templates"

// IndexSetTemplateConfig is a template's index_set_config: an index set's
// settings, without title or index prefix.
type IndexSetTemplateConfig struct {
	Shards                          int64  `json:"shards"`
	Replicas                        int64  `json:"replicas"`
	IndexAnalyzer                   string `json:"index_analyzer"`
	FieldTypeRefreshInterval        int64  `json:"field_type_refresh_interval"`
	IndexOptimizationMaxNumSegments int64  `json:"index_optimization_max_num_segments"`
	IndexOptimizationDisabled       bool   `json:"index_optimization_disabled"`

	IndexSetStrategies
}

// IndexSetTemplate represents a Graylog index set template.
type IndexSetTemplate struct {
	ID             string                 `json:"id,omitempty"`
	Title          string                 `json:"title"`
	Description    string                 `json:"description"`
	IndexSetConfig IndexSetTemplateConfig `json:"index_set_config"`

	// Read-only, set by Graylog
	BuiltIn bool `json:"built_in,omitempty"`
	Default bool `json:"default,omitempty"`
}

// indexSetTemplateRequest is the create/update body
// (IndexSetTemplateRequest, 7.x): no id or read-only fields.
type indexSetTemplateRequest struct {
	Title          string                 `json:"title"`
	Description    string                 `json:"description"`
	IndexSetConfig IndexSetTemplateConfig `json:"index_set_config"`
}

// NewIndexSetTemplate builds a template with the same defaults as
// NewIndexSet for the settings this provider doesn't expose. Set the
// strategies through IndexSetConfig's SetRotation/SetRetention or
// SetDataTiering.
func NewIndexSetTemplate(title, description string, shards, replicas int64, indexAnalyzer string) *IndexSetTemplate {
	return &IndexSetTemplate{
		Title:       title,
		Description: description,
		IndexSetConfig: IndexSetTemplateConfig{
			Shards:                          shards,
			Replicas:                        replicas,
			IndexAnalyzer:                   indexAnalyzer,
			FieldTypeRefreshInterval:        5000,
			IndexOptimizationMaxNumSegments: 1,
		},
	}
}

func (t *IndexSetTemplate) request() indexSetTemplateRequest {
	return indexSetTemplateRequest{Title: t.Title, Description: t.Description, IndexSetConfig: t.IndexSetConfig}
}

// GetIndexSetTemplate retrieves a template by ID; nil if there is none.
// Endpoint: GET /system/indices/index_sets/templates/{id}
func (c *GraylogClient) GetIndexSetTemplate(ctx context.Context, id string) (*IndexSetTemplate, error) {
	return doJSON[IndexSetTemplate](ctx, c, http.MethodGet, indexSetTemplatesPath+"/"+url.PathEscape(id), nil, notFoundIsNil())
}

// CreateIndexSetTemplate creates a template and returns it as created.
// Endpoint: POST /system/indices/index_sets/templates
func (c *GraylogClient) CreateIndexSetTemplate(ctx context.Context, template *IndexSetTemplate) (*IndexSetTemplate, error) {
	return doJSON[IndexSetTemplate](ctx, c, http.MethodPost, indexSetTemplatesPath, template.request(), accept(http.StatusOK, http.StatusCreated))
}

// UpdateIndexSetTemplate updates a template. Graylog answers 204 with no
// body, so the template is read back afterwards (nil if it vanished).
// Endpoint: PUT /system/indices/index_sets/templates/{id}
func (c *GraylogClient) UpdateIndexSetTemplate(ctx context.Context, id string, template *IndexSetTemplate) (*IndexSetTemplate, error) {
	if err := c.doNoContent(ctx, http.MethodPut, indexSetTemplatesPath+"/"+url.PathEscape(id), template.request(), accept(http.StatusNoContent, http.StatusOK)); err != nil {
		return nil, err
	}
	return c.GetIndexSetTemplate(ctx, id)
}

// defaultTemplateConfigPath reads the cluster config entry holding the
// default template's ID (IndexSetDefaultTemplate, 7.x): Graylog has no
// dedicated GET for it.
const defaultTemplateConfigPath = "/system/cluster_config/org.graylog2.indexer.indexset.template.IndexSetDefaultTemplate"

type indexSetDefaultTemplate struct {
	ID string `json:"id"`
}

// GetDefaultIndexSetTemplateID returns the ID of the cluster's default
// index set template, or "" if none is recorded (Graylog then answers
// 204 with no body).
// Endpoint: GET /system/cluster_config/org.graylog2.indexer.indexset.template.IndexSetDefaultTemplate
func (c *GraylogClient) GetDefaultIndexSetTemplateID(ctx context.Context) (string, error) {
	resp, err := c.send(ctx, http.MethodGet, defaultTemplateConfigPath, nil, []requestOption{accept(http.StatusOK, http.StatusNoContent)})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return "", nil
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if len(bytes.TrimSpace(body)) == 0 || string(bytes.TrimSpace(body)) == "null" {
		return "", nil
	}
	var config indexSetDefaultTemplate
	if err := json.Unmarshal(body, &config); err != nil {
		return "", fmt.Errorf("error decoding JSON: %w", err)
	}
	return config.ID, nil
}

// SetDefaultIndexSetTemplate makes template id the cluster's default.
// Graylog answers 404 for an unknown template and 400 for a built-in one
// ("Built-in templates cannot be set as default!").
// Endpoint: PUT /system/indices/index_set_defaults
func (c *GraylogClient) SetDefaultIndexSetTemplate(ctx context.Context, id string) error {
	return c.doNoContent(ctx, http.MethodPut, "/system/indices/index_set_defaults", indexSetDefaultTemplate{ID: id}, accept(http.StatusOK, http.StatusNoContent))
}

// DeleteIndexSetTemplate deletes a template; a 404 means it's already
// gone. Graylog refuses to delete the default template or a built-in one.
// Endpoint: DELETE /system/indices/index_sets/templates/{id}
func (c *GraylogClient) DeleteIndexSetTemplate(ctx context.Context, id string) error {
	return c.doNoContent(ctx, http.MethodDelete, indexSetTemplatesPath+"/"+url.PathEscape(id), nil, accept(http.StatusNoContent, http.StatusOK), notFoundIsOK())
}

// GetIndexSetTemplateByTitle finds a template by title: nil (no error) if
// none has it, an error if several do (Graylog doesn't enforce unique
// titles).
// Endpoint: GET /system/indices/index_sets/templates/paginated
// (PageListResponse)
func (c *GraylogClient) GetIndexSetTemplateByTitle(ctx context.Context, title string) (*IndexSetTemplate, error) {
	templates, err := listAllPages[IndexSetTemplate](ctx, c, indexSetTemplatesPath+"/paginated", "elements")
	if err != nil {
		return nil, err
	}
	return uniqueMatch(templates, title, "index set templates", "title", func(t *IndexSetTemplate) string { return t.Title })
}
