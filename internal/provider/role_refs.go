// role_refs.go - role references given by name or by ID.
//
// Graylog stores role IDs wherever an object references roles (e.g. an
// authentication backend's default_roles), and does not validate them: a
// role NAME is accepted and stored as is, then silently grants nothing
// (confirmed in Graylog's source: ProvisionerService calls
// user.setRoleIds(defaultRoles)). Users naturally write names, and 0.1.8's
// documentation even said to, so this provider accepts either: names are
// converted to IDs before being sent, and state keeps whichever form the
// configuration used.
package provider

import (
	"fmt"
	"sort"
	"strings"

	"github.com/didaurel/terraform-provider-graylog/internal/client"
)

// resolveRoleRefs converts refs (role names or IDs) to role IDs. A ref
// matching a role ID is kept as is; otherwise it must match a role name
// (exact, case-sensitive). Errors list every ref that matched nothing,
// and refs that point to the same role twice (by name and by ID): the
// stored set would have one ID for two config entries, which state could
// not reproduce.
func resolveRoleRefs(refs []string, roles []client.AuthzRole) ([]string, error) {
	byID := make(map[string]bool, len(roles))
	idByName := make(map[string]string, len(roles))
	for _, r := range roles {
		byID[r.ID] = true
		idByName[r.Name] = r.ID
	}

	ids := make([]string, 0, len(refs))
	seen := map[string]string{} // id -> first ref resolving to it
	var unknown, dups []string
	for _, ref := range refs {
		id := ref
		if !byID[ref] {
			var ok bool
			if id, ok = idByName[ref]; !ok {
				unknown = append(unknown, ref)
				continue
			}
		}
		if first, ok := seen[id]; ok {
			dups = append(dups, fmt.Sprintf("%q and %q", first, ref))
			continue
		}
		seen[id] = ref
		ids = append(ids, id)
	}

	switch {
	case len(unknown) > 0:
		sort.Strings(unknown)
		return nil, fmt.Errorf("no role with this name or ID: %s", quoteJoin(unknown))
	case len(dups) > 0:
		sort.Strings(dups)
		return nil, fmt.Errorf("these entries reference the same role: %s", strings.Join(dups, ", "))
	}
	sort.Strings(ids)
	return ids, nil
}

// roleRefsForState converts the role IDs Graylog stores back to the form
// the configuration uses, so the plan stays empty: for each stored value,
// prior (the previous state, or the plan on Create/Update) decides: the ID
// itself if prior has it, the role's name if prior has that; with no
// match (import, or a change made outside Terraform) the name, as the more
// readable form. A stored value that is no role ID at all (a name stored
// by 0.1.8, or a deleted role) is kept as is.
func roleRefsForState(stored, prior []string, roles []client.AuthzRole) []string {
	nameByID := make(map[string]string, len(roles))
	for _, r := range roles {
		nameByID[r.ID] = r.Name
	}
	inPrior := make(map[string]bool, len(prior))
	for _, p := range prior {
		inPrior[p] = true
	}

	out := make([]string, 0, len(stored))
	for _, v := range stored {
		name, isID := nameByID[v]
		switch {
		case inPrior[v], !isID:
			out = append(out, v)
		default:
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func quoteJoin(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = fmt.Sprintf("%q", v)
	}
	return strings.Join(quoted, ", ")
}
