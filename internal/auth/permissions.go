package auth

import (
	"strings"

	"nexroute/internal/storage"
)

type apiPermRule struct {
	prefix      string
	exact       bool
	readOnly    bool
	permissions []string
}

var apiPermissionRules = []apiPermRule{
	{prefix: "/api/keys", permissions: []string{"manageApiKeys"}},
	{prefix: "/api/teams", permissions: []string{"manageApiKeys"}},
	{prefix: "/api/settings", exact: true, readOnly: true, permissions: []string{"manageProviders", "manageModels", "manageAdvanced", "manageTools", "manageApiKeys"}},
	{prefix: "/api/proxy-pools", readOnly: true, permissions: []string{"manageAdvanced", "manageProviders"}},
	{prefix: "/api/providers", exact: true, readOnly: true, permissions: []string{"manageProviders", "manageApiKeys"}},
	{prefix: "/api/provider-nodes", exact: true, readOnly: true, permissions: []string{"manageProviders", "manageApiKeys"}},
	{prefix: "/api/models", readOnly: true, permissions: []string{"manageModels", "manageProviders", "manageApiKeys"}},
	{prefix: "/api/model-editor", readOnly: true, permissions: []string{"manageModels", "manageProviders", "manageApiKeys"}},
	{prefix: "/api/combos", readOnly: true, permissions: []string{"manageModels", "manageProviders", "manageApiKeys"}},
	{prefix: "/api/models", permissions: []string{"manageModels"}},
	{prefix: "/api/model-editor", permissions: []string{"manageModels"}},
	{prefix: "/api/combos", permissions: []string{"manageModels"}},
	{prefix: "/api/prompt-injection", permissions: []string{"manageModels"}},
	{prefix: "/api/model-bypass", permissions: []string{"manageModels"}},
	{prefix: "/api/plugins", readOnly: true, permissions: []string{"manageTools", "manageModels"}},
	{prefix: "/api/plugins", permissions: []string{"manageTools"}},
	{prefix: "/api/providers", permissions: []string{"manageProviders"}},
	{prefix: "/api/provider-nodes", permissions: []string{"manageProviders"}},
	{prefix: "/api/pricing", permissions: []string{"manageProviders"}},
	{prefix: "/api/quota", readOnly: true, permissions: []string{"manageProviders", "viewUsage"}},
	{prefix: "/api/quota", permissions: []string{"manageProviders"}},
	{prefix: "/api/token-saver", permissions: []string{"manageTools"}},
	{prefix: "/api/translator", permissions: []string{"manageAdvanced"}},
	{prefix: "/api/proxy-pools", permissions: []string{"manageAdvanced"}},
	{prefix: "/api/guardrails", permissions: []string{"manageAdvanced"}},
	{prefix: "/api/usage", permissions: []string{"viewUsage"}},
}

// RequiredPermissionsForAPI returns the set of permissions any of which authorizes
// an API-key session to call (pathname, method). Nil means admin-only.
func RequiredPermissionsForAPI(pathname, method string) []string {
	verb := strings.ToUpper(strings.TrimSpace(method))
	isRead := verb == "GET" || verb == "HEAD"

	var best []string
	bestScore := -1
	for _, rule := range apiPermissionRules {
		var matches bool
		if rule.exact {
			matches = pathname == rule.prefix
		} else {
			matches = pathname == rule.prefix || strings.HasPrefix(pathname, rule.prefix+"/")
		}
		if !matches {
			continue
		}
		if rule.readOnly && !isRead {
			continue
		}
		score := len(rule.prefix) * 2
		if rule.readOnly {
			score += 1
		}
		if rule.exact {
			score += 2
		}
		if score > bestScore {
			bestScore = score
			best = rule.permissions
		}
	}
	return best
}

// CanAccessAPI reports whether perms permits an API-key session to call (pathname, method).
func CanAccessAPI(perms storage.Permissions, pathname, method string) bool {
	needed := RequiredPermissionsForAPI(pathname, method)
	if len(needed) == 0 {
		return false
	}
	m := perms.ToMap()
	for _, key := range needed {
		if m[key] {
			return true
		}
	}
	return false
}

// ClampSubKeyPermissions ensures an API-key session can never escalate privileges
// when creating a sub-key. Sub-keys minted by API-key sessions receive viewUsage only.
func ClampSubKeyPermissions(granterRole string, requested storage.Permissions) storage.Permissions {
	if granterRole != "admin" {
		return storage.DefaultPermissions()
	}
	return requested
}
