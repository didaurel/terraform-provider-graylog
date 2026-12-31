// sidecar_configurations.go - CRUD methods for Graylog sidecar
// configurations and configuration variables
//
// A configuration is a template for one collector's configuration file
// (ConfigurationResource, 7.x). Sidecars whose tags match its tags get it
// assigned automatically. A configuration variable is a named value
// templates use as ${user.<name>} (ConfigurationVariableResource).
package client

import (
	"context"
	"net/http"
	"net/url"
)

const (
	sidecarConfigurationsPath = "/sidecar/configurations"
	sidecarVariablesPath      = "/sidecar/configuration_variables"
)

// deleteSidecarObjectStatuses: 202 when deleted, 304 Not Modified when
// there was nothing to delete (treated as already gone, like a 404).
var deleteSidecarObjectStatuses = accept(http.StatusAccepted, http.StatusNoContent, http.StatusOK, http.StatusNotModified)

// SidecarConfiguration represents a Graylog sidecar configuration.
type SidecarConfiguration struct {
	ID          string   `json:"id,omitempty"`
	CollectorID string   `json:"collector_id"`
	Name        string   `json:"name"`
	Color       string   `json:"color"`
	Template    string   `json:"template"`
	Tags        []string `json:"tags"`
}

// GetSidecarConfiguration retrieves a configuration by ID; nil if there's
// none. Endpoint: GET /sidecar/configurations/{id}
func (c *GraylogClient) GetSidecarConfiguration(ctx context.Context, id string) (*SidecarConfiguration, error) {
	return doJSON[SidecarConfiguration](ctx, c, http.MethodGet, sidecarConfigurationsPath+"/"+url.PathEscape(id), nil, notFoundIsNil())
}

// GetSidecarConfigurationIDByName finds a configuration by name and
// returns its ID: "" (no error) if none has it. Graylog refuses duplicate
// names, but an error still reports several matches.
// Endpoint: GET /sidecar/configurations (items are ConfigurationSummary:
// no template)
func (c *GraylogClient) GetSidecarConfigurationIDByName(ctx context.Context, name string) (string, error) {
	configurations, err := listAllPages[SidecarConfiguration](ctx, c, sidecarConfigurationsPath, "configurations")
	if err != nil {
		return "", err
	}
	match, err := uniqueMatch(configurations, name, "sidecar configurations", "name", func(s *SidecarConfiguration) string { return s.Name })
	if err != nil || match == nil {
		return "", err
	}
	return match.ID, nil
}

// CreateSidecarConfiguration creates a configuration. Graylog answers 400
// with its validation errors for an invalid one (duplicate name, empty
// color or template, a template that doesn't render...).
// Endpoint: POST /sidecar/configurations
func (c *GraylogClient) CreateSidecarConfiguration(ctx context.Context, configuration *SidecarConfiguration) (*SidecarConfiguration, error) {
	return doJSON[SidecarConfiguration](ctx, c, http.MethodPost, sidecarConfigurationsPath, configuration.request())
}

// UpdateSidecarConfiguration updates a configuration and returns it as
// saved. Graylog refuses to change collector_id while a sidecar uses it.
// Endpoint: PUT /sidecar/configurations/{id}
func (c *GraylogClient) UpdateSidecarConfiguration(ctx context.Context, id string, configuration *SidecarConfiguration) (*SidecarConfiguration, error) {
	return doJSON[SidecarConfiguration](ctx, c, http.MethodPut, sidecarConfigurationsPath+"/"+url.PathEscape(id), configuration.request())
}

// DeleteSidecarConfiguration deletes a configuration; Graylog answers 400
// while it's assigned to a sidecar.
// Endpoint: DELETE /sidecar/configurations/{id}
func (c *GraylogClient) DeleteSidecarConfiguration(ctx context.Context, id string) error {
	return c.doNoContent(ctx, http.MethodDelete, sidecarConfigurationsPath+"/"+url.PathEscape(id), nil, deleteSidecarObjectStatuses, notFoundIsOK())
}

// request is the create/update body: no id, and tags always a list.
func (s *SidecarConfiguration) request() SidecarConfiguration {
	r := *s
	r.ID = ""
	if r.Tags == nil {
		r.Tags = []string{}
	}
	return r
}

// SidecarConfigurationVariable represents a Graylog sidecar configuration
// variable.
type SidecarConfigurationVariable struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

// ListSidecarConfigurationVariables returns every variable.
// Endpoint: GET /sidecar/configuration_variables (a bare JSON array)
func (c *GraylogClient) ListSidecarConfigurationVariables(ctx context.Context) ([]SidecarConfigurationVariable, error) {
	list, err := doJSON[[]SidecarConfigurationVariable](ctx, c, http.MethodGet, sidecarVariablesPath, nil)
	if err != nil {
		return nil, err
	}
	return *list, nil
}

// GetSidecarConfigurationVariable finds a variable by ID in the list:
// Graylog has no GET by ID for them. Nil if there's none.
func (c *GraylogClient) GetSidecarConfigurationVariable(ctx context.Context, id string) (*SidecarConfigurationVariable, error) {
	variables, err := c.ListSidecarConfigurationVariables(ctx)
	if err != nil {
		return nil, err
	}
	for i := range variables {
		if variables[i].ID == id {
			return &variables[i], nil
		}
	}
	return nil, nil
}

// CreateSidecarConfigurationVariable creates a variable. Graylog answers
// 400 for an invalid or duplicate name, or empty content.
// Endpoint: POST /sidecar/configuration_variables
func (c *GraylogClient) CreateSidecarConfigurationVariable(ctx context.Context, variable *SidecarConfigurationVariable) (*SidecarConfigurationVariable, error) {
	return doJSON[SidecarConfigurationVariable](ctx, c, http.MethodPost, sidecarVariablesPath, variable.request())
}

// UpdateSidecarConfigurationVariable updates a variable and returns it as
// saved. Renaming it makes Graylog rewrite ${user.<old>} to
// ${user.<new>} in every configuration template.
// The body carries the id: Graylog's name-conflict check only leaves out
// the variable whose id is in the body, so without it, an update keeping
// the name fails with "A variable with that name already exists."
// Endpoint: PUT /sidecar/configuration_variables/{id}
func (c *GraylogClient) UpdateSidecarConfigurationVariable(ctx context.Context, id string, variable *SidecarConfigurationVariable) (*SidecarConfigurationVariable, error) {
	body := *variable
	body.ID = id
	return doJSON[SidecarConfigurationVariable](ctx, c, http.MethodPut, sidecarVariablesPath+"/"+url.PathEscape(id), body)
}

// DeleteSidecarConfigurationVariable deletes a variable; Graylog answers
// 400 while a configuration template still uses it.
// Endpoint: DELETE /sidecar/configuration_variables/{id}
func (c *GraylogClient) DeleteSidecarConfigurationVariable(ctx context.Context, id string) error {
	return c.doNoContent(ctx, http.MethodDelete, sidecarVariablesPath+"/"+url.PathEscape(id), nil, deleteSidecarObjectStatuses, notFoundIsOK())
}

func (v *SidecarConfigurationVariable) request() SidecarConfigurationVariable {
	r := *v
	r.ID = ""
	return r
}
