package provider

import (
	"reflect"
	"sort"
	"testing"
)

// TestStaticFieldsDiff covers Update's pure diff logic: a key unchanged
// between old and new must NOT be in toUpsert (this used to upsert every
// key in new unconditionally).
func TestStaticFieldsDiff(t *testing.T) {
	tests := []struct {
		name         string
		old, new     map[string]string
		wantToDelete []string
		wantToUpsert map[string]string
	}{
		{
			name:         "no change",
			old:          map[string]string{"environment": "staging"},
			new:          map[string]string{"environment": "staging"},
			wantToDelete: nil,
			wantToUpsert: map[string]string{},
		},
		{
			name:         "value changed",
			old:          map[string]string{"environment": "staging"},
			new:          map[string]string{"environment": "production"},
			wantToDelete: nil,
			wantToUpsert: map[string]string{"environment": "production"},
		},
		{
			name:         "key added, one unchanged",
			old:          map[string]string{"environment": "staging"},
			new:          map[string]string{"environment": "staging", "team": "sre"},
			wantToDelete: nil,
			wantToUpsert: map[string]string{"team": "sre"},
		},
		{
			name:         "key removed",
			old:          map[string]string{"environment": "staging", "team": "sre"},
			new:          map[string]string{"environment": "staging"},
			wantToDelete: []string{"team"},
			wantToUpsert: map[string]string{},
		},
		{
			name:         "empty to empty",
			old:          map[string]string{},
			new:          map[string]string{},
			wantToDelete: nil,
			wantToUpsert: map[string]string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotToDelete, gotToUpsert := staticFieldsDiff(tt.old, tt.new)
			sort.Strings(gotToDelete)
			if !reflect.DeepEqual(gotToDelete, tt.wantToDelete) {
				t.Errorf("toDelete = %v, want %v", gotToDelete, tt.wantToDelete)
			}
			if !reflect.DeepEqual(gotToUpsert, tt.wantToUpsert) {
				t.Errorf("toUpsert = %v, want %v", gotToUpsert, tt.wantToUpsert)
			}
		})
	}
}
