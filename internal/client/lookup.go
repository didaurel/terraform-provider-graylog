// lookup.go - shared helper for the Get*ByTitle / Get*ByName lookups
package client

import "fmt"

// uniqueMatch returns the single item whose key equals want, nil (no
// error) if none does, and an error if several do. Graylog does not
// enforce title/name uniqueness for most entities, so silently returning
// the first match would risk wiring a data source consumer to the wrong
// object's ID without any indication something's off.
//
// kind and field only shape the error message: "<n> <kind> match <field>
// <want>, use id instead" (e.g. "2 streams match title \"x\", ...").
func uniqueMatch[T any](items []T, want, kind, field string, key func(*T) string) (*T, error) {
	var match *T
	n := 0
	for i := range items {
		if key(&items[i]) == want {
			match = &items[i]
			n++
		}
	}

	switch n {
	case 0:
		return nil, nil
	case 1:
		return match, nil
	default:
		return nil, fmt.Errorf("%d %s match %s %q, use id instead", n, kind, field, want)
	}
}
