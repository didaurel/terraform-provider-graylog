package provider

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
)

// The fuzz tests below run their seed corpus with every `go test`. To
// search for new failing inputs, run one explicitly, e.g.:
//
//	go test ./internal/provider -run '^$' -fuzz FuzzFilterToReference -fuzztime 60s
//
// A failing input is saved under testdata/fuzz/ and replayed by `go test`
// from then on: commit it with the fix.

// padKey is the key FuzzFilterToReference adds to every object to mimic
// Graylog's padding. Inputs already using it are skipped.
const padKey = "__graylog_padding"

// FuzzFilterToReference checks the properties that keep a plan empty after
// an apply: reading back exactly what was written changes nothing, adding
// Graylog-style null padding at any depth changes nothing either, and no key
// outside the reference ever reaches state.
func FuzzFilterToReference(f *testing.F) {
	seeds := []string{
		`{}`,
		`{"type":"guava_cache","max_size":1000,"expire_after_access":60,"expire_after_access_unit":"SECONDS","expire_after_write":0}`,
		`{"type":"aggregation-v1","query":"","streams":[],"group_by":[],"series":[{"id":"count-","type":"count"}],"conditions":null}`,
		`{"cron_expression":null,"use_cron_scheduling":false,"search_within_ms":60000}`,
		`{"a":{"b":{"c":[1,{"d":null},[true,"x"]]}}}`,
		`{"list":[{"x":1},{"y":2}],"empty":[],"nested":{}}`,
	}
	for _, s := range seeds {
		f.Add(s, s)
	}
	f.Add(`{"a":1,"b":2}`, `{"a":1}`)
	f.Add(`{"a":null}`, `{"a":null,"b":null}`)
	f.Add(`{"a":[1,2]}`, `{"a":[1]}`)
	f.Add(`{"a":"x"}`, `{"a":{"b":1}}`)

	noFallback := func() (map[string]bool, bool) { return nil, false }

	f.Fuzz(func(t *testing.T, fullJSON, refJSON string) {
		full, ok := decodeObject(fullJSON)
		if !ok {
			return
		}
		ref, refOK := decodeObject(refJSON)

		// Never panics, whatever the reference, and keeps only reference
		// keys when there is one.
		got := filterToReference(full, jsontypes.NewNormalizedValue(refJSON), noFallback)
		if refOK {
			for k := range got {
				if _, inRef := ref[k]; !inRef {
					t.Fatalf("key %q not in the reference reached the result: %v", k, got)
				}
			}
		}

		// Reading back what was written gives it back unchanged.
		self := filterToReference(full, jsontypes.NewNormalizedValue(fullJSON), noFallback)
		if !reflect.DeepEqual(self, full) {
			t.Fatalf("filtering against itself changed the value:\n got  %v\n want %v", self, full)
		}

		// So does reading it back with null padding added at every depth.
		if strings.Contains(fullJSON, padKey) {
			return
		}
		padded := filterToReference(pad(full).(map[string]interface{}), jsontypes.NewNormalizedValue(fullJSON), noFallback)
		if !reflect.DeepEqual(padded, full) {
			t.Fatalf("null padding leaked into the result:\n got  %v\n want %v", padded, full)
		}
	})
}

// decodeObject decodes s as a JSON object, the only shape a configuration
// can have.
func decodeObject(s string) (map[string]interface{}, bool) {
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(s), &m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

// pad returns a deep copy of v with padKey: null added to every object,
// including objects nested in arrays.
func pad(v interface{}) interface{} {
	switch x := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(x)+1)
		for k, e := range x {
			out[k] = pad(e)
		}
		out[padKey] = nil
		return out
	case []interface{}:
		out := make([]interface{}, len(x))
		for i, e := range x {
			out[i] = pad(e)
		}
		return out
	}
	return v
}

// FuzzResolveRoleRefs checks resolveRoleRefs against the roles it is given
// and, above all, that roleRefsForState turns the resolved IDs back into
// exactly the refs of the configuration, which is what keeps the plan
// empty after an apply.
//
// rolesSpec has one role per line, "id<TAB>name"; refsSpec one ref per line.
func FuzzResolveRoleRefs(f *testing.F) {
	roles := "64a1\tAdmin\n64a2\tReader\n64a3\tViews Manager"
	f.Add(roles, "Reader")
	f.Add(roles, "64a1")
	f.Add(roles, "Reader\n64a1\nViews Manager")
	f.Add(roles, "Reader\n64a2")   // same role twice: error
	f.Add(roles, "reader")         // names are case-sensitive: error
	f.Add(roles, "Unknown\nAdmin") // unknown: error
	f.Add("x\ty\ny\tz", "y")       // "y" is an ID before being a name
	f.Add("x\ty\ny\tz", "z\nx")    // names and IDs mixed
	f.Add("x\ty\ny\tz", "y\nz")    // both resolve to role "y": error
	f.Add("a\t\nb\tB", "\nB")      // empty name

	f.Fuzz(func(t *testing.T, rolesSpec, refsSpec string) {
		var roles []client.AuthzRole
		ids, names := map[string]bool{}, map[string]bool{}
		for _, line := range strings.Split(rolesSpec, "\n") {
			id, name, ok := strings.Cut(line, "\t")
			if !ok {
				continue
			}
			// Graylog role IDs and names are both unique.
			if ids[id] || names[name] {
				return
			}
			ids[id], names[name] = true, true
			roles = append(roles, client.AuthzRole{ID: id, Name: name})
		}
		refs := strings.Split(refsSpec, "\n")

		got, err := resolveRoleRefs(refs, roles)
		if err != nil {
			again, err2 := resolveRoleRefs(refs, roles)
			if err2 == nil || err2.Error() != err.Error() || again != nil {
				t.Fatalf("error not deterministic: %v, then %v", err, err2)
			}
			return
		}

		if len(got) != len(refs) {
			t.Fatalf("%d refs resolved to %d IDs: %q -> %q", len(refs), len(got), refs, got)
		}
		if !sort.StringsAreSorted(got) {
			t.Fatalf("IDs not sorted: %q", got)
		}
		for i, id := range got {
			if !ids[id] {
				t.Fatalf("%q is not a role ID", id)
			}
			if i > 0 && got[i-1] == id {
				t.Fatalf("duplicate ID %q in %q", id, got)
			}
		}

		back := roleRefsForState(got, refs, roles)
		want := append([]string(nil), refs...)
		sort.Strings(want)
		if !reflect.DeepEqual(back, want) {
			t.Fatalf("state would not match the configuration:\n refs  %q\n IDs   %q\n state %q", refs, got, back)
		}
	})
}
