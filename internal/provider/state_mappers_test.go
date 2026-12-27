package provider

// Unit tests for the map*ToState functions that do more than copy fields:
// secret keys kept out of configuration, configuration filtered against
// the reference (plan or prior state) or, on import, a fallback, nullable
// API fields, and inverted booleans. The filtering itself is covered by
// config_filter_test.go; these check each mapper wires it correctly.

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// decodedConfiguration decodes a mapped configuration attribute, so tests
// compare content rather than key order.
func decodedConfiguration(t *testing.T, v jsontypes.Normalized) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(v.ValueString()), &m); err != nil {
		t.Fatalf("configuration %q is not a JSON object: %s", v.ValueString(), err)
	}
	return m
}

// sortedStrings returns a string set's elements, sorted.
func sortedStrings(t *testing.T, s types.Set) []string {
	t.Helper()
	values, diags := extractStringSet(context.Background(), s)
	if diags.HasError() {
		t.Fatalf("unexpected diags: %v", diags)
	}
	sort.Strings(values)
	return values
}

func strPtr(s string) *string { return &s }

func TestMapNotificationToState(t *testing.T) {
	// An http-notification-v1 as Graylog returns it: secrets as
	// {"is_set": ...}, padded with keys the user didn't write.
	notification := func() *client.EventNotification {
		return &client.EventNotification{
			ID:          "n1",
			Title:       "Webhook",
			Description: "Calls the webhook",
			Config: map[string]interface{}{
				"type":                  "http-notification-v1",
				"url":                   "https://hooks.example.com/graylog",
				"api_key_as_header":     false,
				"api_key":               "",
				"skip_tls_verification": false,
				"basic_auth":            map[string]interface{}{"is_set": true},
				"api_secret":            map[string]interface{}{"is_set": false},
				"time_zone":             nil,
			},
		}
	}

	t.Run("with a reference", func(t *testing.T) {
		model := &eventNotificationResourceModel{
			Configuration: jsontypes.NewNormalizedValue(`{"url":"https://hooks.example.com/graylog"}`),
		}
		if diags := mapNotificationToState(notification(), model); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if model.ID.ValueString() != "n1" || model.Title.ValueString() != "Webhook" || model.Description.ValueString() != "Calls the webhook" {
			t.Errorf("scalar fields not mapped: %+v", model)
		}
		if got := model.Type.ValueString(); got != "http-notification-v1" {
			t.Errorf("type = %q, want http-notification-v1", got)
		}
		want := map[string]interface{}{"url": "https://hooks.example.com/graylog"}
		if got := decodedConfiguration(t, model.Configuration); !reflect.DeepEqual(got, want) {
			t.Errorf("configuration = %v, want %v", got, want)
		}
		// Only the secret Graylog reports as set.
		if got := sortedStrings(t, model.SecretKeysSet); !reflect.DeepEqual(got, []string{"basic_auth"}) {
			t.Errorf("secret_keys_set = %v, want [basic_auth]", got)
		}
	})

	t.Run("import: registry keys, no secrets, no nulls", func(t *testing.T) {
		model := &eventNotificationResourceModel{Configuration: jsontypes.NewNormalizedNull()}
		if diags := mapNotificationToState(notification(), model); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		want := map[string]interface{}{
			"url":                   "https://hooks.example.com/graylog",
			"api_key_as_header":     false,
			"api_key":               "",
			"skip_tls_verification": false,
		}
		if got := decodedConfiguration(t, model.Configuration); !reflect.DeepEqual(got, want) {
			t.Errorf("configuration = %v, want %v", got, want)
		}
	})

	t.Run("type not in the registries", func(t *testing.T) {
		// No known keys and no known secrets: everything but "type" is
		// kept, so nothing is silently dropped.
		model := &eventNotificationResourceModel{Configuration: jsontypes.NewNormalizedNull()}
		n := &client.EventNotification{ID: "n2", Config: map[string]interface{}{
			"type":  "plugin-notification-v1",
			"token": "abc",
		}}
		if diags := mapNotificationToState(n, model); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if got, want := decodedConfiguration(t, model.Configuration), map[string]interface{}{"token": "abc"}; !reflect.DeepEqual(got, want) {
			t.Errorf("configuration = %v, want %v", got, want)
		}
		if got := sortedStrings(t, model.SecretKeysSet); len(got) != 0 {
			t.Errorf("secret_keys_set = %v, want empty", got)
		}
	})
}

func TestMapEventDefinitionToState(t *testing.T) {
	definition := func(state string) *client.EventDefinition {
		return &client.EventDefinition{
			ID:          "d1",
			Title:       "Errors",
			Description: "Too many errors",
			Priority:    2,
			Alert:       true,
			State:       state,
			NotificationSettings: client.EventDefinitionNotificationSettings{
				GracePeriodMs: 60000,
				BacklogSize:   5,
			},
			Notifications: []client.EventDefinitionNotificationHandler{{NotificationID: "n1"}},
			Config: map[string]interface{}{
				"type":             "aggregation-v1",
				"query":            "level:3",
				"streams":          []interface{}{},
				"search_within_ms": float64(300000),
				"not_in_registry":  "padding",
			},
		}
	}

	t.Run("with a reference", func(t *testing.T) {
		model := &eventDefinitionResourceModel{
			Configuration: jsontypes.NewNormalizedValue(`{"query":"level:3","search_within_ms":300000}`),
		}
		diags := mapEventDefinitionToState(definition("ENABLED"), model)
		if diags.HasError() || diags.WarningsCount() > 0 {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if model.ID.ValueString() != "d1" || model.Title.ValueString() != "Errors" || model.Description.ValueString() != "Too many errors" ||
			model.Priority.ValueInt64() != 2 || !model.Alert.ValueBool() {
			t.Errorf("scalar fields not mapped: %+v", model)
		}
		if !model.Enabled.ValueBool() {
			t.Error("enabled = false, want true for ENABLED")
		}
		if model.NotificationGracePeriodMs.ValueInt64() != 60000 || model.NotificationBacklogSize.ValueInt64() != 5 {
			t.Errorf("notification settings not mapped: %d, %d", model.NotificationGracePeriodMs.ValueInt64(), model.NotificationBacklogSize.ValueInt64())
		}
		if len(model.Notifications) != 1 || model.Notifications[0].NotificationID.ValueString() != "n1" {
			t.Errorf("notifications = %+v, want one handler for n1", model.Notifications)
		}
		if got := model.Type.ValueString(); got != "aggregation-v1" {
			t.Errorf("type = %q, want aggregation-v1", got)
		}
		want := map[string]interface{}{"query": "level:3", "search_within_ms": float64(300000)}
		if got := decodedConfiguration(t, model.Configuration); !reflect.DeepEqual(got, want) {
			t.Errorf("configuration = %v, want %v", got, want)
		}
	})

	t.Run("import: registry keys only", func(t *testing.T) {
		model := &eventDefinitionResourceModel{Configuration: jsontypes.NewNormalizedNull()}
		if diags := mapEventDefinitionToState(definition("DISABLED"), model); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if model.Enabled.ValueBool() {
			t.Error("enabled = true, want false for DISABLED")
		}
		got := decodedConfiguration(t, model.Configuration)
		for _, k := range []string{"query", "streams", "search_within_ms"} {
			if _, ok := got[k]; !ok {
				t.Errorf("configuration lacks registry key %q: %v", k, got)
			}
		}
		// "type" has its own attribute; unregistered padding is dropped.
		for _, k := range []string{"type", "not_in_registry"} {
			if _, ok := got[k]; ok {
				t.Errorf("configuration has %q: %v", k, got)
			}
		}
	})

	t.Run("unknown state", func(t *testing.T) {
		model := &eventDefinitionResourceModel{Configuration: jsontypes.NewNormalizedNull()}
		diags := mapEventDefinitionToState(definition("PAUSED"), model)
		if diags.HasError() || diags.WarningsCount() != 1 {
			t.Fatalf("diags = %v, want exactly one warning", diags)
		}
		if model.Enabled.ValueBool() {
			t.Error("enabled = true, want false for an unknown state")
		}
	})
}

func TestMapDataAdapterToState(t *testing.T) {
	r := &lookupDataAdapterResource{}
	adapter := &client.DataAdapter{
		ID:                    "a1",
		Title:                 "Hosts",
		Description:           "Host lookup",
		Name:                  "hosts",
		CustomErrorTTLEnabled: true,
		Config: map[string]interface{}{
			"type":       "csvfile",
			"path":       "/etc/graylog/hosts.csv",
			"separator":  ",",
			"check_type": nil,
		},
	}

	t.Run("nullable fields absent", func(t *testing.T) {
		model := &lookupDataAdapterResourceModel{
			Configuration: jsontypes.NewNormalizedValue(`{"type":"csvfile","path":"/etc/graylog/hosts.csv"}`),
		}
		if diags := r.mapDataAdapterToState(adapter, model); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if model.ID.ValueString() != "a1" || model.Title.ValueString() != "Hosts" || model.Description.ValueString() != "Host lookup" ||
			model.Name.ValueString() != "hosts" || !model.CustomErrorTTLEnabled.ValueBool() {
			t.Errorf("scalar fields not mapped: %+v", model)
		}
		if !model.CustomErrorTTL.IsNull() || !model.CustomErrorTTLUnit.IsNull() || !model.ContentPack.IsNull() {
			t.Errorf("absent fields should be null: ttl %v, unit %v, content_pack %v", model.CustomErrorTTL, model.CustomErrorTTLUnit, model.ContentPack)
		}
		want := map[string]interface{}{"type": "csvfile", "path": "/etc/graylog/hosts.csv"}
		if got := decodedConfiguration(t, model.Configuration); !reflect.DeepEqual(got, want) {
			t.Errorf("configuration = %v, want %v", got, want)
		}
	})

	t.Run("nullable fields present, import", func(t *testing.T) {
		withTTL := *adapter
		ttl := int64(5)
		withTTL.CustomErrorTTL = &ttl
		withTTL.CustomErrorTTLUnit = strPtr("MINUTES")
		withTTL.ContentPack = strPtr("pack-1")
		model := &lookupDataAdapterResourceModel{Configuration: jsontypes.NewNormalizedNull()}
		if diags := r.mapDataAdapterToState(&withTTL, model); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if model.CustomErrorTTL.ValueInt64() != 5 || model.CustomErrorTTLUnit.ValueString() != "MINUTES" || model.ContentPack.ValueString() != "pack-1" {
			t.Errorf("nullable fields not mapped: ttl %v, unit %v, content_pack %v", model.CustomErrorTTL, model.CustomErrorTTLUnit, model.ContentPack)
		}
		// No reference: every non-null key.
		want := map[string]interface{}{"type": "csvfile", "path": "/etc/graylog/hosts.csv", "separator": ","}
		if got := decodedConfiguration(t, model.Configuration); !reflect.DeepEqual(got, want) {
			t.Errorf("configuration = %v, want %v", got, want)
		}
	})
}

func TestMapCacheToState(t *testing.T) {
	r := &lookupCacheResource{}
	cache := &client.Cache{
		ID:          "c1",
		Title:       "Hosts cache",
		Description: "Caches host lookups",
		Name:        "hosts-cache",
		Config: map[string]interface{}{
			"type":              "guava_cache",
			"max_size":          float64(1000),
			"expire_after_read": nil,
		},
	}

	t.Run("with a reference", func(t *testing.T) {
		model := &lookupCacheResourceModel{Configuration: jsontypes.NewNormalizedValue(`{"type":"guava_cache"}`)}
		if diags := r.mapCacheToState(cache, model); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if model.ID.ValueString() != "c1" || model.Title.ValueString() != "Hosts cache" ||
			model.Description.ValueString() != "Caches host lookups" || model.Name.ValueString() != "hosts-cache" {
			t.Errorf("scalar fields not mapped: %+v", model)
		}
		if !model.ContentPack.IsNull() {
			t.Errorf("content_pack = %v, want null", model.ContentPack)
		}
		if got, want := decodedConfiguration(t, model.Configuration), map[string]interface{}{"type": "guava_cache"}; !reflect.DeepEqual(got, want) {
			t.Errorf("configuration = %v, want %v", got, want)
		}
	})

	t.Run("import", func(t *testing.T) {
		withPack := *cache
		withPack.ContentPack = strPtr("pack-1")
		model := &lookupCacheResourceModel{Configuration: jsontypes.NewNormalizedNull()}
		if diags := r.mapCacheToState(&withPack, model); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if model.ContentPack.ValueString() != "pack-1" {
			t.Errorf("content_pack = %v, want pack-1", model.ContentPack)
		}
		want := map[string]interface{}{"type": "guava_cache", "max_size": float64(1000)}
		if got := decodedConfiguration(t, model.Configuration); !reflect.DeepEqual(got, want) {
			t.Errorf("configuration = %v, want %v", got, want)
		}
	})
}

func TestMapBackendToState(t *testing.T) {
	ctx := context.Background()
	backend := func() *client.AuthenticationBackend {
		return &client.AuthenticationBackend{
			ID:           "b1",
			Title:        "Corporate LDAP",
			Description:  "Main directory",
			DefaultRoles: []string{"id-reader", "id-admin"},
			Config: client.LDAPBackendConfig{
				Servers:               []client.LDAPServer{{Host: "ldap1.example.com", Port: 636}, {Host: "ldap2.example.com", Port: 636}},
				TransportSecurity:     "tls",
				VerifyCertificates:    true,
				SystemUserDN:          "cn=graylog,dc=example,dc=com",
				SystemUserPassword:    map[string]interface{}{"is_set": true},
				UserSearchBase:        "ou=users,dc=example,dc=com",
				UserSearchPattern:     "(&(objectClass=person)(uid={0}))",
				UserUniqueIDAttribute: "entryUUID",
				UserNameAttribute:     "uid",
				UserFullNameAttribute: "cn",
				EmailAttributes:       []string{"mail", "rfc822Mailbox"},
			},
		}
	}

	t.Run("all fields", func(t *testing.T) {
		// default_roles keeps the form the configuration uses: a name
		// for Reader, an ID for Admin (see roleRefsForState).
		model := &ldapAuthenticationBackendResourceModel{
			DefaultRoles: types.SetValueMust(types.StringType, []attr.Value{types.StringValue("Reader"), types.StringValue("id-admin")}),
		}
		b := backend()
		b.DefaultUserTimezone = strPtr("Europe/Paris")
		if diags := mapBackendToState(ctx, b, model, testRoles); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if model.ID.ValueString() != "b1" || model.Title.ValueString() != "Corporate LDAP" || model.Description.ValueString() != "Main directory" {
			t.Errorf("scalar fields not mapped: %+v", model)
		}
		if got, want := sortedStrings(t, model.DefaultRoles), []string{"Reader", "id-admin"}; !reflect.DeepEqual(got, want) {
			t.Errorf("default_roles = %v, want %v", got, want)
		}
		if got, want := sortedStrings(t, model.DefaultRoleIDs), []string{"id-admin", "id-reader"}; !reflect.DeepEqual(got, want) {
			t.Errorf("default_role_ids = %v, want %v", got, want)
		}
		if got := model.DefaultUserTimezone.ValueString(); got != "Europe/Paris" {
			t.Errorf("default_user_timezone = %q, want Europe/Paris", got)
		}
		wantServers := []ldapServerModel{
			{Host: types.StringValue("ldap1.example.com"), Port: types.Int64Value(636)},
			{Host: types.StringValue("ldap2.example.com"), Port: types.Int64Value(636)},
		}
		if !reflect.DeepEqual(model.Servers, wantServers) {
			t.Errorf("servers = %+v, want %+v", model.Servers, wantServers)
		}
		if model.TransportSecurity.ValueString() != "tls" || !model.VerifyCertificates.ValueBool() ||
			model.SystemUserDN.ValueString() != "cn=graylog,dc=example,dc=com" ||
			model.UserSearchBase.ValueString() != "ou=users,dc=example,dc=com" ||
			model.UserSearchPattern.ValueString() != "(&(objectClass=person)(uid={0}))" ||
			model.UserUniqueIDAttribute.ValueString() != "entryUUID" ||
			model.UserNameAttribute.ValueString() != "uid" || model.UserFullNameAttribute.ValueString() != "cn" {
			t.Errorf("config fields not mapped: %+v", model)
		}
		if !model.SystemUserPasswordSet.ValueBool() {
			t.Error("system_user_password_set = false, want true")
		}
		// The write-only password itself never comes from a response.
		if !model.SystemUserPasswordWO.IsNull() {
			t.Errorf("system_user_password_wo = %v, want null", model.SystemUserPasswordWO)
		}
		wantEmail := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("mail"), types.StringValue("rfc822Mailbox")})
		if !model.EmailAttributes.Equal(wantEmail) {
			t.Errorf("email_attributes = %v, want %v", model.EmailAttributes, wantEmail)
		}
	})

	t.Run("no default roles, no timezone", func(t *testing.T) {
		// A response without default_roles (nil): both sets become
		// empty, not null, matching default_roles' default (empty set).
		model := &ldapAuthenticationBackendResourceModel{DefaultRoles: types.SetNull(types.StringType)}
		b := backend()
		b.DefaultRoles = nil
		b.Config.SystemUserPassword = map[string]interface{}{"is_set": false}
		if diags := mapBackendToState(ctx, b, model, testRoles); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if model.DefaultRoles.IsNull() || len(model.DefaultRoles.Elements()) != 0 {
			t.Errorf("default_roles = %v, want an empty set", model.DefaultRoles)
		}
		if model.DefaultRoleIDs.IsNull() || len(model.DefaultRoleIDs.Elements()) != 0 {
			t.Errorf("default_role_ids = %v, want an empty set", model.DefaultRoleIDs)
		}
		if !model.DefaultUserTimezone.IsNull() {
			t.Errorf("default_user_timezone = %v, want null", model.DefaultUserTimezone)
		}
		if model.SystemUserPasswordSet.ValueBool() {
			t.Error("system_user_password_set = true, want false")
		}
	})
}

func TestMapStreamToState(t *testing.T) {
	r := &streamResource{}
	for _, disabled := range []bool{false, true} {
		stream := &client.Stream{
			ID:                             "s1",
			Title:                          "App",
			Description:                    "App logs",
			IndexSetID:                     "is1",
			MatchingType:                   "OR",
			RemoveMatchesFromDefaultStream: true,
			CreatorUserID:                  "admin",
			CreatedAt:                      "2026-12-09T11:59:17.385405948Z",
			Disabled:                       disabled,
			IsDefault:                      false,
			IsEditable:                     true,
		}
		model := &streamResourceModel{}
		r.mapStreamToState(stream, model)

		// enabled is Graylog's disabled, inverted.
		if got := model.Enabled.ValueBool(); got != !disabled {
			t.Errorf("disabled = %v: enabled = %v, want %v", disabled, got, !disabled)
		}
		if model.ID.ValueString() != "s1" || model.Title.ValueString() != "App" || model.Description.ValueString() != "App logs" ||
			model.IndexSetID.ValueString() != "is1" || model.MatchingType.ValueString() != "OR" ||
			!model.RemoveMatchesFromDefaultStream.ValueBool() || model.CreatorUserID.ValueString() != "admin" ||
			model.Default.ValueBool() || !model.Editable.ValueBool() {
			t.Errorf("fields not mapped: %+v", model)
		}
		if got := model.CreatedAt.ValueString(); got != "2026-12-09T11:59:17.385Z" {
			t.Errorf("created_at = %q, want it normalized to milliseconds", got)
		}
	}
}

func TestMapExtractorToState(t *testing.T) {
	r := &extractorResource{}
	extractor := &client.Extractor{
		ID:              "e1",
		Title:           "split host",
		Type:            "split_and_index",
		CursorStrategy:  "copy",
		SourceField:     "message",
		TargetField:     "host",
		ExtractorConfig: map[string]interface{}{"split_by": " ", "index": float64(1)},
		Converters:      []map[string]interface{}{},
		ConditionType:   "none",
	}
	model := &extractorResourceModel{}
	if diags := r.mapExtractorToState(extractor, "i1", model); diags.HasError() {
		t.Fatalf("unexpected diags: %v", diags)
	}
	// input_id comes from the caller: Graylog's extractor has no such field.
	if model.ID.ValueString() != "e1" || model.InputID.ValueString() != "i1" || model.Title.ValueString() != "split host" ||
		model.Type.ValueString() != "split_and_index" || model.CursorStrategy.ValueString() != "copy" ||
		model.SourceField.ValueString() != "message" || model.TargetField.ValueString() != "host" ||
		model.ConditionType.ValueString() != "none" || model.ConditionValue.ValueString() != "" {
		t.Errorf("fields not mapped: %+v", model)
	}
	if got, want := decodedConfiguration(t, model.Configuration), extractor.ExtractorConfig; !reflect.DeepEqual(got, want) {
		t.Errorf("configuration = %v, want %v", got, want)
	}
	// Matches the converters default, so an extractor without converters
	// plans no diff.
	if got := model.Converters.ValueString(); got != "[]" {
		t.Errorf("converters = %q, want []", got)
	}
}
