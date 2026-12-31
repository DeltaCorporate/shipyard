package registry

import "testing"

// Deploys compare the date of the credentials: only new credentials may change it.
func TestDateOfTheCredentials(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m, err := NewManager()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	const old = "2020-01-01 00:00:00"
	year := func() int {
		t.Helper()
		saved, err := m.GetRegistry("ghcr.io")
		if err != nil {
			t.Fatal(err)
		}
		return saved.CreatedAt.Year()
	}
	for _, registry := range []string{"ghcr.io", "docker.io"} {
		if err := m.AddRegistry(registry, "me", "first", false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.db.GetConnection().Exec("UPDATE registry_credentials SET created_at = ?", old); err != nil {
		t.Fatal(err)
	}
	for _, registry := range []string{"ghcr.io", "docker.io"} {
		if err := m.SetDefaultRegistry(registry); err != nil {
			t.Fatal(err)
		}
	}
	if got := year(); got != 2020 {
		t.Errorf("choosing the default registry changed the date to %d", got)
	}
	if err := m.AddRegistry("ghcr.io", "me", "second", false); err != nil {
		t.Fatal(err)
	}
	if got := year(); got == 2020 {
		t.Error("a new token kept the old date")
	}
	if saved, err := m.GetRegistry("ghcr.io"); err != nil || saved.Password != "second" {
		t.Errorf("got %v, %v", saved, err)
	}
}
