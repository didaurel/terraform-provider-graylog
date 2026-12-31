// views.go - Graylog views (dashboards and saved searches) and the
// searches they reference
//
// A view (ViewsResource, 7.x) is a dashboard (type DASHBOARD) or a saved
// search (type SEARCH). Its
// search_id references a search (SearchResource): the queries and the
// search types its widgets compute. Searches can't be updated or deleted:
// saving a dashboard with different queries creates a new search, and
// Graylog cleans up the searches no view references. The query, widget
// and search type IDs inside are chosen by the client.
//
// Views and searches are handled as JSON objects so that properties this
// provider doesn't know survive an update.
package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

const (
	viewsPath    = "/views"
	searchesPath = "/views/search"

	ViewTypeDashboard = "DASHBOARD"
	ViewTypeSearch    = "SEARCH"
)

// CreateSearch creates a search from body (any "id" is dropped) and
// returns its ID.
// Endpoint: POST /views/search
func (c *GraylogClient) CreateSearch(ctx context.Context, body map[string]any) (string, error) {
	request := make(map[string]any, len(body))
	for k, v := range body {
		if k != "id" {
			request[k] = v
		}
	}
	created, err := doJSON[map[string]any](ctx, c, http.MethodPost, searchesPath, request, accept(http.StatusCreated, http.StatusOK))
	if err != nil {
		return "", err
	}
	id, _ := (*created)["id"].(string)
	if id == "" {
		return "", fmt.Errorf("graylog returned no ID for the created search")
	}
	return id, nil
}

// GetSearch retrieves a search; nil if there is none.
// Endpoint: GET /views/search/{id}
func (c *GraylogClient) GetSearch(ctx context.Context, id string) (map[string]any, error) {
	return getObject(ctx, c, searchesPath+"/"+url.PathEscape(id))
}

// GetView retrieves a view; nil if there is none.
// Endpoint: GET /views/{id}
func (c *GraylogClient) GetView(ctx context.Context, id string) (map[string]any, error) {
	return getObject(ctx, c, viewsPath+"/"+url.PathEscape(id))
}

func getObject(ctx context.Context, c *GraylogClient, path string) (map[string]any, error) {
	object, err := doJSON[map[string]any](ctx, c, http.MethodGet, path, nil, notFoundIsNil())
	if err != nil || object == nil {
		return nil, err
	}
	return *object, nil
}

// viewRequest is the create/update body (CreateEntityRequest).
type viewRequest struct {
	Entity map[string]any `json:"entity"`
}

// CreateView creates a view and returns it as created; Graylog sets the
// owner to the authenticated user.
// Endpoint: POST /views
func (c *GraylogClient) CreateView(ctx context.Context, view map[string]any) (map[string]any, error) {
	created, err := doJSON[map[string]any](ctx, c, http.MethodPost, viewsPath, viewRequest{Entity: view}, accept(http.StatusOK, http.StatusCreated))
	if err != nil {
		return nil, err
	}
	return *created, nil
}

// UpdateView replaces view id. Graylog stores the view as sent: it must
// carry id, owner and created_at, so update a view read with GetView.
// Endpoint: PUT /views/{id}
func (c *GraylogClient) UpdateView(ctx context.Context, id string, view map[string]any) (map[string]any, error) {
	body := make(map[string]any, len(view)+1)
	for k, v := range view {
		body[k] = v
	}
	body["id"] = id
	updated, err := doJSON[map[string]any](ctx, c, http.MethodPut, viewsPath+"/"+url.PathEscape(id), viewRequest{Entity: body})
	if err != nil {
		return nil, err
	}
	return *updated, nil
}

// DeleteView deletes a view; a 404 means it's already gone. The search it
// references is left for Graylog to clean up.
// Endpoint: DELETE /views/{id}
func (c *GraylogClient) DeleteView(ctx context.Context, id string) error {
	return c.doNoContent(ctx, http.MethodDelete, viewsPath+"/"+url.PathEscape(id), nil, accept(http.StatusOK, http.StatusNoContent), notFoundIsOK())
}

// viewSummary is a list item of /dashboards and /search/saved
// (ViewSummaryDTO, 7.x): the view without its state.
type viewSummary struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// GetViewIDByTitle finds the view of type viewType (ViewTypeDashboard or
// ViewTypeSearch) titled title and returns its ID: "" (no error) if none
// is, an error if several are (Graylog doesn't enforce unique titles).
// Endpoints: GET /dashboards, GET /search/saved (PageListResponse, each
// listing one view type only)
func (c *GraylogClient) GetViewIDByTitle(ctx context.Context, viewType, title string) (string, error) {
	path := "/dashboards"
	kind := "dashboards"
	if viewType == ViewTypeSearch {
		path = "/search/saved"
		kind = "saved searches"
	}
	views, err := listAllPages[viewSummary](ctx, c, path, "elements")
	if err != nil {
		return "", err
	}
	match, err := uniqueMatch(views, title, kind, "title", func(v *viewSummary) string { return v.Title })
	if err != nil || match == nil {
		return "", err
	}
	return match.ID, nil
}
