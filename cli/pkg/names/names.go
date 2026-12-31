// Package names gives Kubernetes names to apps.
package names

import (
	"regexp"
	"strings"
)

// DNS converts a string to be DNS-1035 compliant
// - Replace underscores with hyphens
// - Convert to lowercase
// - Remove invalid characters
// - Ensure it starts with a letter and ends with alphanumeric
func DNS(name string) string {
	// Convert to lowercase and replace underscores with hyphens
	result := strings.ToLower(strings.ReplaceAll(name, "_", "-"))

	// Remove any characters that aren't alphanumeric or hyphens
	reg := regexp.MustCompile(`[^a-z0-9-]`)
	result = reg.ReplaceAllString(result, "")

	// Ensure it doesn't start or end with hyphen
	result = strings.Trim(result, "-")

	// Ensure it starts with a letter
	if len(result) > 0 && result[0] >= '0' && result[0] <= '9' {
		result = "app-" + result
	}

	// If empty after cleaning, use a default
	if result == "" {
		result = "my-app"
	}

	return result
}
