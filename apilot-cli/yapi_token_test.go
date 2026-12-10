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
		method, _ := body["method"].(string)
		path, _ := body["path"].(string)
		y.saved = append(y.saved, token+" "+strings.ToUpper(method)+" "+path)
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

// pingFile is the controller of a project written by writeNamedProject.
const pingFile = "src/main/java/com/example/ping/PingController.java"

// writeNamedProject writes a Maven project of one controller into a directory
// of the given name and returns it.
func writeNamedProject(t *testing.T, name, path string) string {
	t.Helper()
	dir := writeProject(t, map[string]string{
		name + "/pom.xml":     testSourcesPom,
		name + "/" + pingFile: javaController("PingController", path, "String"),
	})
	return filepath.Join(dir, name)
}

const shopParentPom = `<?xml version="1.0" encoding="UTF-8"?>
<project xmlns="http://maven.apache.org/POM/4.0.0">
  <modelVersion>4.0.0</modelVersion>
  <groupId>com.example</groupId>
  <artifactId>shop-parent</artifactId>
  <version>1.0.0</version>
  <packaging>pom</packaging>
  <modules>
    <module>order-service</module>
  </modules>
</project>
`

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
		{"a file of it", []string{filepath.Join(orders, filepath.FromSlash(pingFile))}, "orders-token GET /orders"},
		{"a directory of it, with --project-root", []string{filepath.Join(orders, "src"), "--project-root", orders}, "orders-token GET /orders"},
		{"a project name in --params, which the engine replaces", []string{orders, "--params", `{"projectName":"billing-service"}`}, "orders-token GET /orders"},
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

// A YApi export is saved to the server set for the exported project, named like
// its token setting; a project without its own server is saved to yapi.server,
// and a server given with --params comes first.
func TestYapiExportUsesTheServerOfTheProject(t *testing.T) {
	defaultYapi := &tokenYapi{tokens: map[string]bool{"orders-token": true}}
	defaultServer := httptest.NewServer(defaultYapi)
	defer defaultServer.Close()
	billingYapi := &tokenYapi{tokens: map[string]bool{"billing-token": true}}
	billingServer := httptest.NewServer(billingYapi)
	defer billingServer.Close()

	orders := writeNamedProject(t, "orders-service", "orders")
	billing := writeNamedProject(t, "billing-service", "billing")
	useSettings(t, map[string]string{
		"yapi.server":                 defaultServer.URL,
		"yapi.server.billing-service": billingServer.URL,
		"yapi.token.orders-service":   "orders-token",
		"yapi.token.billing-service":  "billing-token",
	})

	for _, tc := range []struct {
		name        string
		args        []string
		wantDefault string
		wantBilling string
	}{
		{"a project without its own server", []string{orders}, "orders-token GET /orders", ""},
		{"a project with its own server", []string{billing}, "", "billing-token GET /billing"},
		{"a file of it", []string{filepath.Join(billing, filepath.FromSlash(pingFile))}, "", "billing-token GET /billing"},
		{"a server given with --params", []string{billing, "--params", `{"server":"` + defaultServer.URL + `","token":"orders-token"}`}, "orders-token GET /billing", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"export"}, tc.args...)
			args = append(args, "--formatter", "yapi", "--no-deps")
			stdout, stderr, exitCode := runCLISeparate(args...)
			if exitCode != 0 {
				t.Fatalf("exit code %d, stderr: %s", exitCode, stderr)
			}
			for _, s := range []struct {
				name  string
				yapi  *tokenYapi
				saved string
			}{{"the default server", defaultYapi, tc.wantDefault}, {"billing's server", billingYapi, tc.wantBilling}} {
				saved := s.yapi.take()
				if s.saved == "" && len(saved) != 0 || s.saved != "" && (len(saved) != 1 || saved[0] != s.saved) {
					t.Errorf("%s saved %v, want [%s]\nstdout: %s", s.name, saved, s.saved, stdout)
				}
			}
		})
	}
}

// In a multi-module build, a selected file belongs to the topmost aggregator,
// whose directory names the project, while a module directory exported on its
// own names itself; --project-root names the project in both.
func TestYapiExportNamesAModuleProjectLikeItsRoot(t *testing.T) {
	yapi := &tokenYapi{tokens: map[string]bool{"parent-token": true, "module-token": true}}
	server := httptest.NewServer(yapi)
	defer server.Close()

	dir := writeProject(t, map[string]string{
		"shop-parent/pom.xml":                   shopParentPom,
		"shop-parent/order-service/pom.xml":     testSourcesPom,
		"shop-parent/order-service/" + pingFile: javaController("PingController", "orders", "String"),
	})
	parent := filepath.Join(dir, "shop-parent")
	module := filepath.Join(parent, "order-service")
	file := filepath.Join(module, filepath.FromSlash(pingFile))
	useSettings(t, map[string]string{
		"yapi.server":              server.URL,
		"yapi.token.shop-parent":   "parent-token",
		"yapi.token.order-service": "module-token",
	})

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"a file of the module", []string{file}, "parent-token GET /orders"},
		{"the module directory", []string{module}, "module-token GET /orders"},
		{"a file of the module, with --project-root", []string{file, "--project-root", module}, "module-token GET /orders"},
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

// Without a server, the export prints the YApi import document and says that
// nothing was saved, with the command of each missing setting.
func TestYapiExportWithoutServerNamesTheSetting(t *testing.T) {
	billing := writeNamedProject(t, "billing-service", "billing")
	for _, tc := range []struct {
		name     string
		settings map[string]string
		want     []string
		absent   []string
	}{
		{"the project's token", map[string]string{"yapi.token.billing-service": "billing-token"},
			[]string{"no YApi server is set", "apilot set yapi.server <url>"}, []string{"apilot set yapi.token"}},
		{"no settings", map[string]string{},
			[]string{"neither a YApi server nor a token", "apilot set yapi.server <url>", "apilot set yapi.token.billing-service <token>"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useSettings(t, tc.settings)
			stdout, stderr, exitCode := runCLISeparate("export", billing, "--formatter", "yapi", "--no-deps")
			if exitCode != 0 {
				t.Fatalf("exit code %d, stderr: %s", exitCode, stderr)
			}
			var doc []map[string]any
			if err := json.Unmarshal([]byte(stdout), &doc); err != nil || len(doc) != 1 {
				t.Fatalf("not an import document: %v\n%s", err, stdout)
			}
			for _, want := range tc.want {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr lacks %q:\n%s", want, stderr)
				}
			}
			for _, unwanted := range tc.absent {
				if strings.Contains(stderr, unwanted) {
					t.Errorf("stderr names %q:\n%s", unwanted, stderr)
				}
			}
		})
	}
}
