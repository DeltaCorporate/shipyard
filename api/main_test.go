package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shipyard/cli/pkg/database"
)

const token = "0123456789abcdef0123456789abcdef"

func TestAccess(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	db, err := database.NewDB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dashboard := "http://localhost:3000"

	for name, tc := range map[string]struct {
		token, method, path, host, authorization, origin string
		want                                             int
	}{
		"local":                       {host: "127.0.0.1:8080", want: 200},
		"local IPv6":                  {host: "[::1]:8080", want: 200},
		"local dashboard":             {host: "localhost:8080", origin: dashboard, want: 200},
		"another page":                {host: "localhost:8080", origin: "https://evil.example", want: 403},
		"another page, resolve alert": {method: "POST", path: "/api/alerts/1/resolve", host: "localhost:8080", origin: "https://evil.example", want: 403},
		"sandboxed page":              {host: "localhost:8080", origin: "null", want: 403},
		"name that leads here":        {host: "evil.example:8080", want: 403},
		"no token":                    {token: token, host: "10.0.0.1:8080", want: 401},
		"no token, resolve alert":     {token: token, method: "POST", path: "/api/alerts/1/resolve", host: "10.0.0.1:8080", want: 401},
		"no token, live updates":      {token: token, path: "/api/monitoring/stream", host: "10.0.0.1:8080", want: 401},
		"no token, from here":         {token: token, host: "localhost:8080", want: 401},
		"wrong token":                 {token: token, host: "10.0.0.1:8080", authorization: "Bearer nope", want: 401},
		"wrong scheme":                {token: token, host: "10.0.0.1:8080", authorization: "Basic " + token, want: 401},
		"right token":                 {token: token, host: "10.0.0.1:8080", authorization: "Bearer " + token, want: 200},
		"health needs no token":       {token: token, path: "/api/health", host: "10.0.0.1:8080", want: 200},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.method == "" {
				tc.method = http.MethodGet
			}
			if tc.path == "" {
				tc.path = "/api/apps"
			}
			request := httptest.NewRequest(tc.method, tc.path, nil)
			request.Host = tc.host
			if tc.authorization != "" {
				request.Header.Set("Authorization", tc.authorization)
			}
			if tc.origin != "" {
				request.Header.Set("Origin", tc.origin)
			}
			response := httptest.NewRecorder()
			newHandler(db, tc.token, []string{dashboard}).ServeHTTP(response, request)
			if response.Code != tc.want {
				t.Errorf("got %d, want %d: %s", response.Code, tc.want, response.Body)
			}
			if got := response.Header().Get("Access-Control-Allow-Origin"); got != "" && got != dashboard {
				t.Errorf("%s can read the answer", got)
			}
		})
	}
}

// Browsers ask before they send the token.
func TestPreflight(t *testing.T) {
	for origin, want := range map[string]string{"https://dash.example.com": "https://dash.example.com", "https://evil.example": ""} {
		for _, origins := range [][]string{{"https://dash.example.com"}, nil} {
			if origins == nil {
				want = ""
			}
			request := httptest.NewRequest(http.MethodOptions, "/api/apps", nil)
			request.Header.Set("Origin", origin)
			request.Header.Set("Access-Control-Request-Method", "GET")
			request.Header.Set("Access-Control-Request-Headers", "authorization")
			response := httptest.NewRecorder()
			newHandler(nil, token, origins).ServeHTTP(response, request)
			if got := response.Header().Get("Access-Control-Allow-Origin"); got != want {
				t.Errorf("%s with %v: got %q, want %q", origin, origins, got, want)
			}
		}
	}
}

func TestCheckToken(t *testing.T) {
	for _, tc := range []struct {
		host, token string
		ok          bool
	}{
		{"127.0.0.1", "", true}, {"::1", "", true}, {"localhost", "", true},
		{"0.0.0.0", "", false}, {"", "", false}, {"::", "", false}, {"192.168.1.10", "", false}, {"shipyard.example.com", "", false},
		{"0.0.0.0", "short", false}, {"0.0.0.0", token, true},
	} {
		if err := checkToken(tc.host, tc.token); (err == nil) != tc.ok {
			t.Errorf("%q with token %q: %v", tc.host, tc.token, err)
		}
	}
}

func TestParseOrigins(t *testing.T) {
	got, err := parseOrigins(" https://Dash.example.com/, http://localhost:3000 ,")
	if err != nil || len(got) != 2 || got[0] != "https://dash.example.com" || got[1] != "http://localhost:3000" {
		t.Errorf("got %v, %v", got, err)
	}
	for _, list := range []string{"*", "https://*.example.com", "dash.example.com", "https://a.example.com/path"} {
		if _, err := parseOrigins(list); err == nil {
			t.Errorf("%s is accepted", list)
		}
	}
}

func TestOpenDatabase(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	db, err := openDatabase("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetOrCreateApp("blog"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(home, "other.db")
	if err := os.Rename(db.GetPath(), moved); err != nil {
		t.Fatal(err)
	}

	other, err := openDatabase(moved)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	var name string
	if err := other.GetConnection().QueryRow("SELECT name FROM apps").Scan(&name); err != nil || name != "blog" {
		t.Errorf("got %q, %v", name, err)
	}
	for _, bad := range []string{filepath.Join(home, "missing.db"), moved + "?mode=memory"} {
		if _, err := openDatabase(bad); err == nil {
			t.Errorf("%s is accepted", bad)
		}
	}
}

func TestOriginsWithTheirDefaultPort(t *testing.T) {
	got, err := parseOrigins("https://a.example.com:443,http://b.example.com:80,http://c.example.com:8443")
	if err != nil || strings.Join(got, " ") != "https://a.example.com http://b.example.com http://c.example.com:8443" {
		t.Errorf("got %v, %v", got, err)
	}
}

// The real program must use these checks.
func TestProgramRefusesUnsafeStarts(t *testing.T) {
	if os.Getenv("RUN_API") == "1" {
		os.Args = append([]string{"shipyard-api", "-port", "0"}, strings.Fields(os.Getenv("API_ARGS"))...)
		main()
		return
	}
	for args, want := range map[string]string{
		"-host 0.0.0.0":                   tokenVariable,
		"-host 127.0.0.1 -db /missing.db": "no such file",
		"-host [::1] -origins *":          "-origins",
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		program := exec.CommandContext(ctx, os.Args[0], "-test.run=TestProgramRefusesUnsafeStarts")
		program.Env = append(os.Environ(), "RUN_API=1", "API_ARGS="+args, "HOME="+t.TempDir(), tokenVariable+"=")
		out, err := program.CombinedOutput()
		cancel()
		if err == nil || !strings.Contains(string(out), want) {
			t.Errorf("%s: %v\n%s", args, err, out)
		}
	}
}

func TestDashboardShowsTheRealState(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	db, err := database.NewDB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveAlert("blog", "cpu_high", 80, 90, "warning", "CPU"); err != nil {
		t.Fatal(err)
	}
	if err := db.AcknowledgeAlert(1); err != nil {
		t.Fatal(err)
	}
	get := func(path string) string {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Host = "localhost"
		response := httptest.NewRecorder()
		newHandler(db, "", nil).ServeHTTP(response, request)
		return response.Body.String()
	}
	if got := get("/api/alerts"); !strings.Contains(got, `"status":"acknowledged"`) {
		t.Errorf("alerts: %s", got)
	}
	if _, err := db.GetConnection().Exec(`INSERT INTO deployments
		(app_id, version, image, image_tag, image_hash, config_json, config_hash, status, deployed_at)
		VALUES (1, 'v1', '', '', '', '{}', '', 'success', ?)`, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if got := get("/api/monitoring/summary"); !strings.Contains(got, `"deployments_last_day":1`) {
		t.Errorf("summary: %s", got)
	}
	for _, step := range []struct{ metric, pod, want string }{
		{"pods", "", `"status":"unknown"`}, {"cpu", "blog-1", `"status":"unknown"`}, {"replicas_ready", "", `"status":"running"`},
	} {
		if _, err := db.GetConnection().Exec(`INSERT INTO metrics (app_id, metric_type, value, unit, pod_name, timestamp)
			VALUES (1, ?, 2, '', ?, ?)`, step.metric, step.pod, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		if got := get("/api/apps"); !strings.Contains(got, step.want) {
			t.Errorf("after %s: %s", step.metric, got)
		}
	}
}
