package rbac

import "billionmail-core/internal/model"

// Normalize both legacy cached model rows and already-normalized role names.
func legacyRoleNames(value interface{}) []string {
	switch roles := value.(type) {
	case []string:
		return append([]string(nil), roles...)
	case []model.Role:
		names := make([]string, 0, len(roles))
		for _, role := range roles {
			names = append(names, role.RoleName)
		}
		return names
	default:
		return []string{}
	}
}
