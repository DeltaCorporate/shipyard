package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRollbackRefusesAnInvalidFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "paas.yaml"), []byte("app:\n  name: blog\n  image: a:1\nhelth: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	back, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(back)
	if err := runRollback("v1"); err == nil || !strings.Contains(err.Error(), `unknown key "helth"`) {
		t.Errorf("got %v", err)
	}
}
