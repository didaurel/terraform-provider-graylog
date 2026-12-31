// content_packs.go - Graylog content packs and their installations
//
// A content pack (ContentPackResource, 7.x) is a JSON document describing
// entities (inputs, streams, grok patterns, dashboards...), identified by
// id and rev: a revision can't be changed once uploaded. Installing a
// revision creates its entities, with values for the parameters it
// declares; uninstalling deletes the entities that installation created
// (not the ones it found already there or that another installation
// uses). Graylog refuses to delete a revision that is still installed.
package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

const contentPacksPath = "/system/content_packs"

// ValueReference is a typed value, as content packs carry them:
// {"@type": "string", "@value": "x"}. Types are boolean, double, float,
// integer, long and string.
type ValueReference struct {
	Type  string `json:"@type"`
	Value any    `json:"@value"`
}

// ContentPackEntity is one entity an installation created or found
// (NativeEntityDescriptor, 7.x).
type ContentPackEntity struct {
	ID                  string         `json:"id"`
	ContentPackEntityID string         `json:"content_pack_entity_id"`
	Title               string         `json:"title"`
	Type                map[string]any `json:"type"`
	FoundOnSystem       bool           `json:"found_on_system"`
}

// TypeName is the entity's type name ("stream", "grok_pattern"...).
func (e ContentPackEntity) TypeName() string {
	name, _ := e.Type["name"].(string)
	return name
}

// ContentPackInstallation is an installed revision.
type ContentPackInstallation struct {
	ID                  string                    `json:"_id"`
	ContentPackID       string                    `json:"content_pack_id"`
	ContentPackRevision int64                     `json:"content_pack_revision"`
	Parameters          map[string]ValueReference `json:"parameters"`
	Entities            []ContentPackEntity       `json:"entities"`
	Comment             string                    `json:"comment"`
}

func contentPackPath(id string, rev int64) string {
	return contentPacksPath + "/" + url.PathEscape(id) + "/" + strconv.FormatInt(rev, 10)
}

// CreateContentPack uploads a content pack revision. Graylog answers 201
// with no body, and 400 if that id and rev already exist.
// Endpoint: POST /system/content_packs
func (c *GraylogClient) CreateContentPack(ctx context.Context, pack map[string]any) error {
	return c.doNoContent(ctx, http.MethodPost, contentPacksPath, pack, accept(http.StatusCreated, http.StatusOK, http.StatusNoContent))
}

// GetContentPack retrieves a revision as uploaded (plus the properties
// Graylog fills in, such as created_at); nil if there is none.
// Endpoint: GET /system/content_packs/{id}/{rev} ({"content_pack": ...,
// "constraints_result": ...})
func (c *GraylogClient) GetContentPack(ctx context.Context, id string, rev int64) (map[string]any, error) {
	resp, err := getObject(ctx, c, contentPackPath(id, rev))
	if err != nil || resp == nil {
		return nil, err
	}
	pack, ok := resp["content_pack"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("content pack %s rev %d: response has no content_pack object", id, rev)
	}
	return pack, nil
}

// DeleteContentPackRevision deletes a revision; Graylog answers 400 while
// it is installed, and success when there was nothing to delete.
// Endpoint: DELETE /system/content_packs/{id}/{rev}
func (c *GraylogClient) DeleteContentPackRevision(ctx context.Context, id string, rev int64) error {
	return c.doNoContent(ctx, http.MethodDelete, contentPackPath(id, rev), nil, accept(http.StatusNoContent, http.StatusOK), notFoundIsOK())
}

// InstallContentPack installs a revision with a value for each parameter
// it declares (Graylog requires them all, typed as declared).
// Endpoint: POST /system/content_packs/{id}/{rev}/installations (body
// wrapped as {"entity": ...})
func (c *GraylogClient) InstallContentPack(ctx context.Context, id string, rev int64, parameters map[string]ValueReference, comment string) (*ContentPackInstallation, error) {
	if parameters == nil {
		parameters = map[string]ValueReference{}
	}
	body := map[string]any{"entity": map[string]any{"parameters": parameters, "comment": comment}}
	installation, err := doJSON[ContentPackInstallation](ctx, c, http.MethodPost, contentPackPath(id, rev)+"/installations", body, accept(http.StatusOK, http.StatusCreated))
	if err != nil {
		return nil, err
	}
	if installation.ID == "" {
		return nil, fmt.Errorf("graylog returned no ID for the installation of content pack %s rev %d", id, rev)
	}
	return installation, nil
}

// GetContentPackInstallation finds an installation of content pack id;
// nil if there is none. There's no GET by installation ID: it is searched
// in the pack's installations.
// Endpoint: GET /system/content_packs/{id}/installations
func (c *GraylogClient) GetContentPackInstallation(ctx context.Context, id, installationID string) (*ContentPackInstallation, error) {
	list, err := doJSON[struct {
		Installations []ContentPackInstallation `json:"installations"`
	}](ctx, c, http.MethodGet, contentPacksPath+"/"+url.PathEscape(id)+"/installations", nil, notFoundIsNil())
	if err != nil || list == nil {
		return nil, err
	}
	for i := range list.Installations {
		if list.Installations[i].ID == installationID {
			return &list.Installations[i], nil
		}
	}
	return nil, nil
}

// UninstallContentPack uninstalls an installation and returns the titles
// of the entities Graylog failed to delete (it drops the installation
// anyway, leaving them behind). An installation already gone is not an
// error.
// Endpoint: DELETE /system/content_packs/{id}/installations/{installation_id}
// ({"content_pack": ..., "uninstalled": {"entities", "failed_entities",
// "skipped_entities", ...}})
func (c *GraylogClient) UninstallContentPack(ctx context.Context, id, installationID string) (failed []string, err error) {
	resp, err := doJSON[map[string]any](ctx, c, http.MethodDelete, contentPacksPath+"/"+url.PathEscape(id)+"/installations/"+url.PathEscape(installationID), nil, notFoundIsNil())
	if err != nil || resp == nil {
		return nil, err
	}
	// Read leniently: the uninstall happened, a shape this client doesn't
	// expect must not turn it into an error.
	uninstalled, _ := (*resp)["uninstalled"].(map[string]any)
	entities, _ := uninstalled["failed_entities"].([]any)
	for _, e := range entities {
		entity, _ := e.(map[string]any)
		title, _ := entity["title"].(string)
		if title == "" {
			title = fmt.Sprint(entity["id"])
		}
		failed = append(failed, title)
	}
	return failed, nil
}
