package server

import "sort"

// permKeys converts the map-shaped permission literals the tests build into the
// slice shape the auth middleware stores. It keeps those literals readable while
// every test goes through middleware.SetResolvedRolePermissions - the only
// writer production has, so a test cannot pass against a key nothing else sets.
func permKeys(set map[string]bool) []string {
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for k, granted := range set {
		if granted {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}
