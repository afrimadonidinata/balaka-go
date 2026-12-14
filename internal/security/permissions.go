package security

import "slices"

func KnownRole(role string) bool { _, ok := grants[role]; return ok }

func Can(roles []string, permission string) bool {
	for _, role := range roles {
		if slices.Contains(grants[role], permission) {
			return true
		}
	}
	return false
}
