// notifications.go - CRUD methods for Graylog event notifications
//
// Like Input, a notification's config varies entirely by type
// (http-notification-v1 has url/basic_auth/..., email-notification-v1 has
// completely different keys), so Config is a generic map exposed to
// Terraform as a JSON string — see event_notification_resource.go.
//
// Unlike Input, there is no field name asymmetry between read and write:
// "config" is used consistently everywhere (confirmed empirically,
// 2026-12-11), so a single Go type covers GET responses, the "entity"
// part of POST's body, and PUT's body.
//
// Also unlike Input, there's no equivalent of GET
// /system/inputs/types/{type} to discover which config keys are
// secret/encrypted for a given notification type — notification config
// classes are plugin-registered Java POJOs with no metadata endpoint of
// their own. Which keys are secret is therefore a hand-curated registry
// (see NotificationSecretKeys below), not something fetched live.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// EventNotification represents a Graylog event notification, as returned
// by GET/POST/PUT, and as the shape of POST's "entity" and PUT's full
// body (see package doc comment).
type EventNotification struct {
	ID          string                 `json:"id,omitempty"`
	Title       string                 `json:"title"`
	Description string                 `json:"description"`
	Config      map[string]interface{} `json:"config"`
}

// createEventNotificationRequest is POST's body shape: the new object
// wrapped under "entity". Graylog's entity-sharing envelope also allows a
// "share_request" sibling key; omitted here since this provider doesn't
// manage entity sharing.
type createEventNotificationRequest struct {
	Entity EventNotification `json:"entity"`
}

// notificationSecretKeys maps a notification type to its secret/encrypted
// config keys (Graylog represents an already-set one as {"is_set": true},
// same shape as an input's single-GET encrypted field — confirmed
// empirically for http-notification-v1's basic_auth/api_secret,
// 2026-12-11). Extend this by hand when adding support for a new
// notification type; there's no API to discover it automatically (see
// package doc comment).
var notificationSecretKeys = map[string]map[string]bool{
	"http-notification-v1": {
		"basic_auth": true,
		"api_secret": true,
	},
}

// NotificationSecretKeys returns the secret/encrypted config keys for a
// notification type, or an empty set for a type not in the registry
// above — same "unknown = no known secrets" fallback as
// InputTypeDefinition.EncryptedFieldNames, but here because the type
// genuinely isn't supported yet rather than because Graylog returned 404.
func NotificationSecretKeys(notificationType string) map[string]bool {
	if keys, ok := notificationSecretKeys[notificationType]; ok {
		return keys
	}
	return map[string]bool{}
}

// CreateEventNotification creates a new event notification. Unlike
// CreateInput, the response IS the full object already (confirmed
// empirically) — no follow-up GET needed.
// Endpoint: POST /events/notifications
func (c *GraylogClient) CreateEventNotification(ctx context.Context, title, description string, config map[string]interface{}) (*EventNotification, error) {
	jsonData, err := json.Marshal(createEventNotificationRequest{
		Entity: EventNotification{
			Title:       title,
			Description: description,
			Config:      config,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPost, "/events/notifications", bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var created EventNotification
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &created, nil
}

// GetEventNotification retrieves an event notification by ID.
// Endpoint: GET /events/notifications/{id}
func (c *GraylogClient) GetEventNotification(ctx context.Context, id string) (*EventNotification, error) {
	resp, err := c.do(ctx, http.MethodGet, "/events/notifications/"+url.PathEscape(id), nil)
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

	var notification EventNotification
	if err := json.NewDecoder(resp.Body).Decode(&notification); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &notification, nil
}

// UpdateEventNotification updates an existing event notification.
//
// Two things confirmed empirically (2026-12-11) that make this different
// from UpdateInput:
//   - The body must include "id" matching the path parameter, or Graylog
//     rejects the request with "Notification IDs don't match". UpdateInput's
//     body has no such field at all.
//   - config must include every key that should survive: an omitted
//     secret key (e.g. basic_auth) is WIPED here, not preserved like an
//     omitted encrypted key on UpdateInput. Input's configuration is a
//     generic map on a full-replace endpoint that still happens to
//     preserve omitted encrypted values server-side; a notification's
//     config is deserialized into a strongly-typed per-type Java builder
//     with no such preservation. Callers must resend secret config on
//     every update that should keep it set, not just when it changed.
//
// The response is the full updated object (confirmed empirically), same
// as CreateEventNotification.
// Endpoint: PUT /events/notifications/{id}
func (c *GraylogClient) UpdateEventNotification(ctx context.Context, id, title, description string, config map[string]interface{}) (*EventNotification, error) {
	jsonData, err := json.Marshal(EventNotification{
		ID:          id,
		Title:       title,
		Description: description,
		Config:      config,
	})
	if err != nil {
		return nil, fmt.Errorf("error marshaling JSON: %w", err)
	}

	resp, err := c.do(ctx, http.MethodPut, "/events/notifications/"+url.PathEscape(id), bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, apiError(resp)
	}

	var updated EventNotification
	if err := json.NewDecoder(resp.Body).Decode(&updated); err != nil {
		return nil, fmt.Errorf("error decoding JSON: %w", err)
	}
	return &updated, nil
}

// DeleteEventNotification deletes an event notification. Confirmed
// empirically that this endpoint is already idempotent on its own —
// deleting an already-deleted ID still returns 204, not 404 — but 404 is
// treated as success too, same convention as every other Delete* in this
// package, in case that ever changes.
// Endpoint: DELETE /events/notifications/{id}
func (c *GraylogClient) DeleteEventNotification(ctx context.Context, id string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/events/notifications/"+url.PathEscape(id), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil
	}
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return apiError(resp)
	}
	return nil
}
