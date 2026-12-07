package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// tokenYapi answers YApi's open API for any of its tokens and records the token
// each interface was saved with.
type tokenYapi struct {
	mu     sync.Mutex
	tokens map[string]bool
	saved  []string // "token METHOD path"
}

func (y *tokenYapi) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	y.mu.Lock()
	defer y.mu.Unlock()
	token := r.URL.Query().Get("token")
	var body map[string]any
	if r.Method == http.MethodPost {
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		token, _ = body["token"].(string)
	}
	reply := func(data any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 0, "data": data})
	}
	if !y.tokens[token] {
		_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 40011, "errmsg": "请登录..."})
		return
	}
	switch r.URL.Path {
	case "/api/project/get":
		reply(map[string]any{"_id": 7})
	case "/api/interface/getCatMenu":
		reply([]any{})
	case "/api/interface/add_cat":
		reply(map[string]any{"_id": 11})
	case "/api/interface/list":
		reply(map[string]any{"count": 0, "list": []any{}})
	case "/api/interface/save":
		y.saved = append(y.saved, token+" "+strings.ToUpper(body["method"].(string))+" "+body["path"].(string))
		reply([]any{})
	default:
		http.NotFound(w, r)
	}
}

func (y *tokenYapi) take() []string {
	y.mu.Lock()
	defer y.mu.Unlock()
	saved := y.saved
	y.saved = nil
	return saved
}

// writeNamedProject writes a Maven project of one controller into a directory
// of the given name and returns it.
func writeNamedProject(t *testing.T, name, path string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), name)
	files := map[string]string{
		"pom.xml": testSourcesPom,
		"src/main/java/com/example/ping/PingController.java": javaController("PingController", path, "String"),
	}
	for rel, content := range files {
		file := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// useSettings points the CLI at a configuration directory holding settings.
func useSettings(t *testing.T, settings map[string]string) {
	t.Helper()
	dir := t.TempDir()
	data, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APILOT_CONFIG_DIR", dir)
}

// A YApi export is saved with the token set for the exported project, named
// after its root directory, whether a directory or a file of it is exported; a
// project without its own token is saved with yapi.token.
func TestYapiExportUsesTheTokenOfTheProject(t *testing.T) {
	yapi := &tokenYapi{tokens: map[string]bool{"orders-token": true, "global-token": true}}
	server := httptest.NewServer(yapi)
	defer server.Close()

	orders := writeNamedProject(t, "orders-service", "orders")
	billing := writeNamedProject(t, "billing-service", "billing")
	useSettings(t, map[string]string{
		"yapi.server":               server.URL,
		"yapi.token":                "global-token",
		"yapi.token.orders-service": "orders-token",
	})

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"a directory", []string{orders}, "orders-token GET /orders"},
		{"a file of it", []string{filepath.Join(orders, "src", "main", "java", "com", "example", "ping", "PingController.java")}, "orders-token GET /orders"},
		{"a directory of it, with --project-root", []string{filepath.Join(orders, "src"), "--project-root", orders}, "orders-token GET /orders"},
		{"a project without its own token", []string{billing}, "global-token GET /billing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"export"}, tc.args...)
			args = append(args, "--formatter", "yapi", "--no-deps")
			stdout, stderr, exitCode := runCLISeparate(args...)
			if exitCode != 0 {
				t.Fatalf("exit code %d, stderr: %s", exitCode, stderr)
			}
			if saved := yapi.take(); len(saved) != 1 || saved[0] != tc.want {
				t.Errorf("saved %v, want [%s]\nstdout: %s", saved, tc.want, stdout)
			}
		})
	}
}

// With a server and no token for the exported project, the export prints the
// YApi import document and says which setting holds the project's token.
func TestYapiExportWithoutTokenNamesTheSetting(t *testing.T) {
	billing := writeNamedProject(t, "billing-service", "billing")
	useSettings(t, map[string]string{
		"yapi.server":               "http://127.0.0.1:1",
		"yapi.token.orders-service": "orders-token",
	})

	stdout, stderr, exitCode := runCLISeparate("export", billing, "--formatter", "yapi", "--no-deps")
	if exitCode != 0 {
		t.Fatalf("exit code %d, stderr: %s", exitCode, stderr)
	}
	var doc []map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil || len(doc) != 1 {
		t.Fatalf("not an import document: %v\n%s", err, stdout)
	}
	if !strings.Contains(stderr, "apilot set yapi.token.billing-service <token>") {
		t.Errorf("stderr does not name the setting:\n%s", stderr)
	}
}
