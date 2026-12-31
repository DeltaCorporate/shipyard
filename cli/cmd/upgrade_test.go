package cmd

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUpgrade(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake binary is a shell script")
	}
	asset := assetName(runtime.GOOS, runtime.GOARCH)
	good := "#!/bin/sh\necho shipyard version v9.0.0\n"
	sum := func(content string) string {
		return fmt.Sprintf("%x  ./%s/%s\n", sha256.Sum256([]byte(content)), asset, asset)
	}
	for _, tc := range []struct{ name, binary, checksums, wantErr string }{
		{"upgrade", good, sum(good), ""},
		{"damaged download", good[:20], sum(good), "checksum"},
		{"no checksum", good, "", "no checksum"},
		{"does not start", "#!/bin/sh\nexit 1\n", sum("#!/bin/sh\nexit 1\n"), "does not start"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/releases/latest":
					http.Redirect(w, r, "/releases/tag/v9.0.0", http.StatusFound)
				case "/releases/tag/v9.0.0":
				case "/releases/download/v9.0.0/checksums.txt":
					fmt.Fprint(w, tc.checksums)
				case "/releases/download/v9.0.0/" + asset:
					fmt.Fprint(w, tc.binary)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			skipConfirm = true
			defer func() { skipConfirm = false }()

			dir := t.TempDir()
			target := filepath.Join(dir, "shipyard")
			if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
				t.Fatal(err)
			}
			err := runUpgrade(server.URL+"/releases", target)
			want := "old"
			if tc.wantErr == "" {
				want = good
				if err != nil {
					t.Error(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("got %v, want an error about %q", err, tc.wantErr)
			}
			if got, _ := os.ReadFile(target); string(got) != want {
				t.Errorf("binary is %q, want %q", got, want)
			}
			if files, _ := os.ReadDir(dir); len(files) != 1 {
				t.Errorf("files left behind: %v", files)
			}
		})
	}
}
