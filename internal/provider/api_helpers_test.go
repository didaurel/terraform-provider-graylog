package provider

// Unit tests for the resource helpers that call the Graylog API, against
// a scripted httptest server: input type metadata and the input state
// mapper built on it, static field add/sync, and role name resolution.
// Error responses use 400, which the client doesn't retry.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// fakeGraylog records every request ("METHOD /path" plus the body, if
// any) and answers with routes["METHOD /path"], a status and a JSON body;
// an unrouted request gets a 404.
type fakeGraylog struct {
	t      *testing.T
	routes map[string]fakeResponse

	mu       sync.Mutex
	requests []string
}

type fakeResponse struct {
	status int
	body   string
}

func newFakeGraylog(t *testing.T, routes map[string]fakeResponse) (*fakeGraylog, *client.GraylogClient) {
	t.Helper()
	f := &fakeGraylog{t: t, routes: routes}
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	return f, client.NewGraylogClientWithToken(server.URL, "test-token")
}

func (f *fakeGraylog) serve(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		f.t.Errorf("reading request body: %s", err)
	}
	key := r.Method + " " + r.URL.Path
	f.mu.Lock()
	if len(body) > 0 {
		f.requests = append(f.requests, key+" "+strings.TrimSpace(string(body)))
	} else {
		f.requests = append(f.requests, key)
	}
	f.mu.Unlock()

	resp, ok := f.routes[key]
	if !ok {
		resp = fakeResponse{status: http.StatusNotFound, body: `{"message":"not found"}`}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.status)
	_, _ = w.Write([]byte(resp.body))
}

func (f *fakeGraylog) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

// staticFieldBody is the JSON body AddInputStaticField sends.
func staticFieldBody(key, value string) string {
	b, _ := json.Marshal(map[string]string{"key": key, "value": value})
	return string(b)
}

func errorSummary(diags diag.Diagnostics) string {
	for _, d := range diags {
		if d.Severity() == diag.SeverityError {
			return d.Summary()
		}
	}
	return ""
}

const gelfHTTPType = "org.graylog2.inputs.gelf.http.GELFHttpInput"

// gelfHTTPTypeRoute is the input type metadata for gelfHTTPType: one
// encrypted field set and one not.
var gelfHTTPTypeRoute = map[string]fakeResponse{
	"GET /system/inputs/types/" + gelfHTTPType: {http.StatusOK, `{
		"type": "` + gelfHTTPType + `",
		"requested_configuration": {
			"port":                 {"is_encrypted": false},
			"bind_address":         {"is_encrypted": false},
			"tls_key_password":     {"is_encrypted": true},
			"tls_client_auth_cert": {"is_encrypted": true}
		}
	}`},
}

func TestInputEncryptedFieldNames(t *testing.T) {
	ctx := context.Background()

	t.Run("type metadata", func(t *testing.T) {
		_, c := newFakeGraylog(t, gelfHTTPTypeRoute)
		got, diags := (&inputResource{client: c}).encryptedFieldNames(ctx, gelfHTTPType)
		if diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		want := map[string]bool{"tls_key_password": true, "tls_client_auth_cert": true}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("encryptedFieldNames() = %v, want %v", got, want)
		}
	})

	t.Run("type unknown to Graylog", func(t *testing.T) {
		// e.g. a plugin type not installed here: no known encrypted
		// fields, not an error.
		_, c := newFakeGraylog(t, nil)
		got, diags := (&inputResource{client: c}).encryptedFieldNames(ctx, "org.example.PluginInput")
		if diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if got == nil || len(got) != 0 {
			t.Errorf("encryptedFieldNames() = %#v, want an empty non-nil map", got)
		}
	})

	t.Run("API error", func(t *testing.T) {
		_, c := newFakeGraylog(t, map[string]fakeResponse{
			"GET /system/inputs/types/" + gelfHTTPType: {http.StatusBadRequest, `{"message":"bad request"}`},
		})
		got, diags := (&inputResource{client: c}).encryptedFieldNames(ctx, gelfHTTPType)
		if got != nil || errorSummary(diags) != "Error reading input type metadata" {
			t.Errorf("got %v, diags %v; want nil and an \"Error reading input type metadata\" error", got, diags)
		}
	})
}

func TestMapInputToState(t *testing.T) {
	ctx := context.Background()
	// As Graylog returns it: a set encrypted field as {"is_set": true},
	// an unset one omitted, and padded with server-side defaults.
	input := func() *client.Input {
		return &client.Input{
			ID:            "in1",
			Title:         "GELF HTTP",
			Type:          gelfHTTPType,
			CreatorUserID: "admin",
			CreatedAt:     "2026-12-09T11:59:17.385405948Z",
			Attributes: map[string]interface{}{
				"port":                  float64(12201),
				"bind_address":          "0.0.0.0",
				"tls_key_password":      map[string]interface{}{"is_set": true},
				"enable_cors":           true,
				"number_worker_threads": float64(4),
				"override_source":       nil,
			},
			StaticFields: map[string]string{"env": "prod"},
		}
	}

	t.Run("with a reference", func(t *testing.T) {
		_, c := newFakeGraylog(t, gelfHTTPTypeRoute)
		model := &inputResourceModel{
			Configuration: jsontypes.NewNormalizedValue(`{"port":12201,"bind_address":"0.0.0.0"}`),
		}
		if diags := (&inputResource{client: c}).mapInputToState(ctx, input(), model); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if model.ID.ValueString() != "in1" || model.Title.ValueString() != "GELF HTTP" || model.Type.ValueString() != gelfHTTPType ||
			model.CreatorUserID.ValueString() != "admin" {
			t.Errorf("scalar fields not mapped: %+v", model)
		}
		if got := model.CreatedAt.ValueString(); got != "2026-12-09T11:59:17.385Z" {
			t.Errorf("created_at = %q, want it normalized to milliseconds", got)
		}
		want := map[string]interface{}{"port": float64(12201), "bind_address": "0.0.0.0"}
		if got := decodedConfiguration(t, model.Configuration); !reflect.DeepEqual(got, want) {
			t.Errorf("configuration = %v, want %v", got, want)
		}
		if got := sortedStrings(t, model.SecretKeysSet); !reflect.DeepEqual(got, []string{"tls_key_password"}) {
			t.Errorf("secret_keys_set = %v, want [tls_key_password]", got)
		}
		wantFields := types.MapValueMust(types.StringType, map[string]attr.Value{"env": types.StringValue("prod")})
		if !model.StaticFields.Equal(wantFields) {
			t.Errorf("static_fields = %v, want %v", model.StaticFields, wantFields)
		}
	})

	t.Run("import: every non-null, non-secret key", func(t *testing.T) {
		_, c := newFakeGraylog(t, gelfHTTPTypeRoute)
		model := &inputResourceModel{Configuration: jsontypes.NewNormalizedNull()}
		if diags := (&inputResource{client: c}).mapInputToState(ctx, input(), model); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		want := map[string]interface{}{
			"port":                  float64(12201),
			"bind_address":          "0.0.0.0",
			"enable_cors":           true,
			"number_worker_threads": float64(4),
		}
		if got := decodedConfiguration(t, model.Configuration); !reflect.DeepEqual(got, want) {
			t.Errorf("configuration = %v, want %v", got, want)
		}
	})

	t.Run("type metadata unavailable", func(t *testing.T) {
		// Without knowing which keys are secret, nothing is mapped:
		// configuration keeps its prior value rather than risk storing a
		// secret.
		_, c := newFakeGraylog(t, map[string]fakeResponse{
			"GET /system/inputs/types/" + gelfHTTPType: {http.StatusBadRequest, `{"message":"bad request"}`},
		})
		prior := jsontypes.NewNormalizedValue(`{"port":12201}`)
		model := &inputResourceModel{Configuration: prior}
		diags := (&inputResource{client: c}).mapInputToState(ctx, input(), model)
		if errorSummary(diags) != "Error reading input type metadata" {
			t.Fatalf("diags = %v, want an \"Error reading input type metadata\" error", diags)
		}
		if !model.Configuration.Equal(prior) {
			t.Errorf("configuration = %v, want the prior value kept", model.Configuration)
		}
	})
}

func TestInputAddStaticFields(t *testing.T) {
	ctx := context.Background()

	t.Run("every field added", func(t *testing.T) {
		f, c := newFakeGraylog(t, map[string]fakeResponse{
			"POST /system/inputs/in1/staticfields": {http.StatusCreated, ``},
		})
		diags := (&inputResource{client: c}).addStaticFields(ctx, "in1", map[string]string{"env": "prod", "team": "ops"})
		if diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		got := f.recorded()
		sort.Strings(got)
		want := []string{
			"POST /system/inputs/in1/staticfields " + staticFieldBody("env", "prod"),
			"POST /system/inputs/in1/staticfields " + staticFieldBody("team", "ops"),
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("requests = %v, want %v", got, want)
		}
	})

	t.Run("no fields, no request", func(t *testing.T) {
		f, c := newFakeGraylog(t, nil)
		if diags := (&inputResource{client: c}).addStaticFields(ctx, "in1", map[string]string{}); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if got := f.recorded(); len(got) != 0 {
			t.Errorf("requests = %v, want none", got)
		}
	})

	t.Run("API error", func(t *testing.T) {
		_, c := newFakeGraylog(t, map[string]fakeResponse{
			"POST /system/inputs/in1/staticfields": {http.StatusBadRequest, `{"message":"invalid key"}`},
		})
		diags := (&inputResource{client: c}).addStaticFields(ctx, "in1", map[string]string{"bad key": "x"})
		if errorSummary(diags) != "Error adding static field" {
			t.Fatalf("diags = %v, want an \"Error adding static field\" error", diags)
		}
		if detail := diags[0].Detail(); !strings.Contains(detail, `"bad key"`) || !strings.Contains(detail, "in1") {
			t.Errorf("detail %q should name the field and the input", detail)
		}
	})
}

func TestInputSyncStaticFields(t *testing.T) {
	ctx := context.Background()
	oldFields := map[string]string{"gone": "1", "same": "2", "changed": "3"}
	newFields := map[string]string{"same": "2", "changed": "4", "added": "5"}

	t.Run("deletes, then upserts only the difference", func(t *testing.T) {
		f, c := newFakeGraylog(t, map[string]fakeResponse{
			"DELETE /system/inputs/in1/staticfields/gone": {http.StatusNoContent, ``},
			"POST /system/inputs/in1/staticfields":        {http.StatusCreated, ``},
		})
		if diags := (&inputResource{client: c}).syncStaticFields(ctx, "in1", oldFields, newFields); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		got := f.recorded()
		if len(got) != 3 || got[0] != "DELETE /system/inputs/in1/staticfields/gone" {
			t.Fatalf("requests = %v, want the DELETE first, then two POSTs", got)
		}
		upserts := append([]string(nil), got[1:]...)
		sort.Strings(upserts)
		want := []string{
			"POST /system/inputs/in1/staticfields " + staticFieldBody("added", "5"),
			"POST /system/inputs/in1/staticfields " + staticFieldBody("changed", "4"),
		}
		if !reflect.DeepEqual(upserts, want) {
			t.Errorf("upserts = %v, want %v (nothing for the unchanged field)", upserts, want)
		}
	})

	t.Run("delete error stops before any upsert", func(t *testing.T) {
		f, c := newFakeGraylog(t, map[string]fakeResponse{
			"DELETE /system/inputs/in1/staticfields/gone": {http.StatusBadRequest, `{"message":"no"}`},
			"POST /system/inputs/in1/staticfields":        {http.StatusCreated, ``},
		})
		diags := (&inputResource{client: c}).syncStaticFields(ctx, "in1", oldFields, newFields)
		if errorSummary(diags) != "Error removing static field" {
			t.Fatalf("diags = %v, want an \"Error removing static field\" error", diags)
		}
		if got := f.recorded(); len(got) != 1 {
			t.Errorf("requests = %v, want only the failed DELETE", got)
		}
	})

	t.Run("upsert error", func(t *testing.T) {
		_, c := newFakeGraylog(t, map[string]fakeResponse{
			"POST /system/inputs/in1/staticfields": {http.StatusBadRequest, `{"message":"no"}`},
		})
		diags := (&inputResource{client: c}).syncStaticFields(ctx, "in1", nil, map[string]string{"added": "5"})
		if errorSummary(diags) != "Error setting static field" {
			t.Fatalf("diags = %v, want an \"Error setting static field\" error", diags)
		}
	})

	t.Run("an already deleted field is not an error", func(t *testing.T) {
		// DELETE answers 404 when the key is already gone: same end state.
		_, c := newFakeGraylog(t, nil)
		if diags := (&inputResource{client: c}).syncStaticFields(ctx, "in1", map[string]string{"gone": "1"}, nil); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
	})
}

// rolesRoute answers the paginated role list with testRoles.
func rolesRoute(t *testing.T) map[string]fakeResponse {
	t.Helper()
	roles, err := json.Marshal(testRoles)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]fakeResponse{
		"GET /authz/roles": {http.StatusOK, fmt.Sprintf(`{"total":%d,"roles":%s}`, len(testRoles), roles)},
	}
}

func TestLDAPResolveDefaultRoles(t *testing.T) {
	ctx := context.Background()
	set := func(values ...string) types.Set {
		elems := make([]attr.Value, len(values))
		for i, v := range values {
			elems[i] = types.StringValue(v)
		}
		return types.SetValueMust(types.StringType, elems)
	}

	t.Run("no default roles, no API call", func(t *testing.T) {
		f, c := newFakeGraylog(t, nil)
		roles, ids, diags := (&ldapAuthenticationBackendResource{client: c}).resolveDefaultRoles(ctx, set())
		if diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if roles != nil || ids == nil || len(ids) != 0 {
			t.Errorf("got roles %v, ids %#v; want nil roles and an empty non-nil ID list", roles, ids)
		}
		if got := f.recorded(); len(got) != 0 {
			t.Errorf("requests = %v, want none", got)
		}
	})

	t.Run("names and IDs resolved to IDs", func(t *testing.T) {
		_, c := newFakeGraylog(t, rolesRoute(t))
		roles, ids, diags := (&ldapAuthenticationBackendResource{client: c}).resolveDefaultRoles(ctx, set("Reader", "id-admin"))
		if diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if !reflect.DeepEqual(roles, testRoles) {
			t.Errorf("roles = %v, want the listed roles", roles)
		}
		if want := []string{"id-admin", "id-reader"}; !reflect.DeepEqual(ids, want) {
			t.Errorf("ids = %v, want %v", ids, want)
		}
	})

	t.Run("unknown role", func(t *testing.T) {
		_, c := newFakeGraylog(t, rolesRoute(t))
		_, _, diags := (&ldapAuthenticationBackendResource{client: c}).resolveDefaultRoles(ctx, set("Nope"))
		if errorSummary(diags) != "Invalid default_roles" {
			t.Fatalf("diags = %v, want an \"Invalid default_roles\" error", diags)
		}
		// Reported on the attribute, so Terraform points at it.
		withPath, ok := diags[0].(diag.DiagnosticWithPath)
		if !ok || !withPath.Path().Equal(path.Root("default_roles")) {
			t.Errorf("diagnostic %v is not on default_roles", diags[0])
		}
	})

	t.Run("role list error", func(t *testing.T) {
		_, c := newFakeGraylog(t, map[string]fakeResponse{
			"GET /authz/roles": {http.StatusBadRequest, `{"message":"no"}`},
		})
		_, _, diags := (&ldapAuthenticationBackendResource{client: c}).resolveDefaultRoles(ctx, set("Reader"))
		if errorSummary(diags) != "Error listing roles" {
			t.Fatalf("diags = %v, want an \"Error listing roles\" error", diags)
		}
	})
}

func TestRoleSetRoleID(t *testing.T) {
	ctx := context.Background()

	t.Run("found", func(t *testing.T) {
		_, c := newFakeGraylog(t, rolesRoute(t))
		model := &roleResourceModel{Name: types.StringValue("Views Manager")}
		if diags := (&roleResource{client: c}).setRoleID(ctx, model); diags.HasError() {
			t.Fatalf("unexpected diags: %v", diags)
		}
		if got := model.ID.ValueString(); got != "id-views" {
			t.Errorf("id = %q, want id-views", got)
		}
	})

	t.Run("name matched exactly", func(t *testing.T) {
		// "reader" is not "Reader": names are case-sensitive.
		_, c := newFakeGraylog(t, rolesRoute(t))
		model := &roleResourceModel{Name: types.StringValue("reader")}
		diags := (&roleResource{client: c}).setRoleID(ctx, model)
		if errorSummary(diags) != "Error reading role ID" || !strings.Contains(diags[0].Detail(), "not listed") {
			t.Fatalf("diags = %v, want a \"not listed\" error", diags)
		}
	})

	t.Run("API error", func(t *testing.T) {
		_, c := newFakeGraylog(t, map[string]fakeResponse{
			"GET /authz/roles": {http.StatusBadRequest, `{"message":"no"}`},
		})
		model := &roleResourceModel{Name: types.StringValue("Reader")}
		diags := (&roleResource{client: c}).setRoleID(ctx, model)
		if errorSummary(diags) != "Error reading role ID" || !strings.Contains(diags[0].Detail(), "Could not look up") {
			t.Fatalf("diags = %v, want a \"Could not look up\" error", diags)
		}
	})
}
