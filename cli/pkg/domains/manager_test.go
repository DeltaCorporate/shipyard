package domains

import "testing"

func TestExtractBaseDomain(t *testing.T) {
	for hostname, want := range map[string]string{
		"example.com":       "example.com",
		"a.b.example.com":   "example.com",
		"*.example.com":     "example.com",
		"a.shop.co.uk":      "shop.co.uk",
		"*.co.uk":           "co.uk",
		"localhost":         "localhost",
		"app.internal.test": "internal.test",
	} {
		if got := extractBaseDomain(hostname); got != want {
			t.Errorf("%s: got %s, want %s", hostname, got, want)
		}
	}
}
