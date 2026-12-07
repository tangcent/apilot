package yapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	formatter "github.com/tangcent/apilot/api-formatter"
	model "github.com/tangcent/apilot/api-model"
)

// fakeYapi answers the open-API calls the formatter makes for one project.
type fakeYapi struct {
	mu         sync.Mutex
	token      string
	categories map[string]int64
	existing   map[string]int64 // "METHOD path" -> id
	nextID     int64
	saved      []map[string]any
	failPath   string
}

func (f *fakeYapi) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(data any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 0, "errmsg": "成功！", "data": data})
	}
	fail := func(msg string) {
		_ = json.NewEncoder(w).Encode(map[string]any{"errcode": 40011, "errmsg": msg})
	}

	token := r.URL.Query().Get("token")
	var body map[string]any
	if r.Method == http.MethodPost {
		data, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(data, &body)
		token, _ = body["token"].(string)
	}
	if token != f.token {
		fail("请登录...")
		return
	}

	switch r.URL.Path {
	case "/api/project/get":
		reply(map[string]any{"_id": 7})
	case "/api/interface/getCatMenu":
		var cats []map[string]any
		for name, id := range f.categories {
			cats = append(cats, map[string]any{"_id": id, "name": name})
		}
		reply(cats)
	case "/api/interface/add_cat":
		f.nextID++
		f.categories[body["name"].(string)] = f.nextID
		reply(map[string]any{"_id": f.nextID})
	case "/api/interface/list":
		var list []map[string]any
		for key, id := range f.existing {
			parts := strings.SplitN(key, " ", 2)
			list = append(list, map[string]any{"_id": id, "method": parts[0], "path": parts[1]})
		}
		reply(map[string]any{"count": len(list), "list": list})
	case "/api/interface/save":
		if body["path"] == f.failPath {
			fail("path conflict")
			return
		}
		f.saved = append(f.saved, body)
		reply([]any{})
	default:
		http.NotFound(w, r)
	}
}

type mapSettings map[string]string

func (m mapSettings) Get(key string) string { return m[key] }

func TestFormatUploads(t *testing.T) {
	yapi := &fakeYapi{
		token:      "secret",
		categories: map[string]int64{"Order management.": 11},
		existing:   map[string]int64{"GET /orders": 501},
		nextID:     100,
	}
	server := httptest.NewServer(yapi)
	defer server.Close()

	list := model.ApiEndpoint{Name: "list", Folder: "OrderController", FolderDescription: "Order management.", Path: "/orders", Method: "GET"}
	ping := model.ApiEndpoint{Name: "ping", Folder: "HealthController", Path: "/ping", Method: "GET"}

	f := &YapiFormatter{client: server.Client()}
	out, err := f.Format([]model.ApiEndpoint{orderEndpoint(), list, ping}, formatter.FormatOptions{
		Settings: mapSettings{"yapi.server": server.URL + "/", "yapi.token": "secret"},
	})
	if err != nil {
		t.Fatalf("Format: %v", err)
	}

	var res Result
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("result is not JSON: %v\n%s", err, out)
	}
	if res.Project != 7 || res.Created != 2 || res.Updated != 1 || res.Failed != 0 {
		t.Fatalf("result = %+v", res)
	}
	if len(yapi.saved) != 3 {
		t.Fatalf("saved %d interfaces", len(yapi.saved))
	}
	byPath := map[string]map[string]any{}
	for _, s := range yapi.saved {
		byPath[s["path"].(string)] = s
	}
	// An existing interface is saved with its id; every save carries the token
	// and the category it belongs to, which is created when missing.
	if byPath["/orders"]["id"] != float64(501) || byPath["/orders"]["catid"] != float64(11) {
		t.Errorf("/orders saved as %v", byPath["/orders"])
	}
	if _, ok := byPath["/orders/{orderNo}"]["id"]; ok {
		t.Errorf("a new interface must not carry an id: %v", byPath["/orders/{orderNo}"])
	}
	if byPath["/ping"]["catid"] != float64(yapi.categories["HealthController"]) || yapi.categories["HealthController"] == 0 {
		t.Errorf("/ping category: saved %v, categories %v", byPath["/ping"]["catid"], yapi.categories)
	}
	for path, s := range byPath {
		if s["token"] != "secret" {
			t.Errorf("%s saved without the token", path)
		}
	}
}

func TestFormatReportsFailedSaves(t *testing.T) {
	yapi := &fakeYapi{token: "secret", categories: map[string]int64{}, existing: map[string]int64{}, failPath: "/ping"}
	server := httptest.NewServer(yapi)
	defer server.Close()

	f := &YapiFormatter{client: server.Client()}
	_, err := f.Format([]model.ApiEndpoint{
		{Name: "ping", Path: "/ping", Method: "GET"},
		{Name: "pong", Path: "/pong", Method: "GET"},
	}, formatter.FormatOptions{Params: json.RawMessage(`{"server":"` + server.URL + `","token":"secret"}`)})
	if err == nil {
		t.Fatal("expected a partial-failure error")
	}
	msg := err.Error()
	for _, want := range []string{
		"1 of 2", "created: 1", "updated: 0", "failed: 1", "GET /ping", "path conflict",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error %q lacks the result summary %q", msg, want)
		}
	}
}

func TestFormatRejectsBadToken(t *testing.T) {
	server := httptest.NewServer(&fakeYapi{token: "secret"})
	defer server.Close()
	f := &YapiFormatter{client: server.Client()}
	_, err := f.Format([]model.ApiEndpoint{{Name: "ping", Path: "/ping", Method: "GET"}},
		formatter.FormatOptions{Params: json.RawMessage(`{"server":"` + server.URL + `","token":"wrong"}`)})
	if err == nil || !strings.Contains(err.Error(), "/api/project/get") {
		t.Fatalf("expected the token check to fail, got %v", err)
	}
}

func TestFormatWithoutServerPrintsImportDocument(t *testing.T) {
	f := New()
	out, err := f.Format([]model.ApiEndpoint{
		orderEndpoint(),
		{Name: "list", Folder: "OrderController", FolderDescription: "Order management.", Path: "/orders", Method: "GET"},
		{Name: "ping", Folder: "HealthController", Path: "/ping", Method: "GET"},
	}, formatter.FormatOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var doc []struct {
		Name string           `json:"name"`
		List []map[string]any `json:"list"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("not an import document: %v\n%s", err, out)
	}
	if len(doc) != 2 || doc[0].Name != "Order management." || len(doc[0].List) != 2 || doc[1].Name != "HealthController" {
		t.Fatalf("import document = %+v", doc)
	}
	if _, ok := doc[0].List[0]["token"]; ok {
		t.Errorf("an import document carries no token: %v", doc[0].List[0])
	}

	empty, err := f.Format(nil, formatter.FormatOptions{})
	if err != nil || strings.TrimSpace(string(empty)) != "[]" {
		t.Fatalf("an empty export is an empty document, got %q, %v", empty, err)
	}
}

// The token is the one given with --params, else the yapi.token.<project>
// setting of the exported project, else the yapi.token setting.
func TestFormatUsesTheTokenOfTheProject(t *testing.T) {
	settings := mapSettings{
		"yapi.token":        "global-token",
		"yapi.token.orders": "orders-token",
	}
	for _, tc := range []struct {
		name   string
		params string
		want   string
	}{
		{"the project's own token", `{"projectName":"orders"}`, "orders-token"},
		{"a project without one", `{"projectName":"billing"}`, "global-token"},
		{"an export that names no project", `{}`, "global-token"},
		{"a token given with --params", `{"projectName":"orders","token":"param-token"}`, "param-token"},
		{"an empty token in --params", `{"projectName":"orders","token":""}`, "orders-token"},
		{"a project named like the start of another", `{"projectName":"order"}`, "global-token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			yapi := &fakeYapi{token: tc.want, categories: map[string]int64{}, existing: map[string]int64{}}
			server := httptest.NewServer(yapi)
			defer server.Close()
			withServer := mapSettings{"yapi.server": server.URL}
			for k, v := range settings {
				withServer[k] = v
			}

			var warnings strings.Builder
			f := &YapiFormatter{client: server.Client(), warnings: &warnings}
			out, err := f.Format([]model.ApiEndpoint{{Name: "ping", Path: "/ping", Method: "GET"}},
				formatter.FormatOptions{Params: json.RawMessage(tc.params), Settings: withServer})
			if err != nil {
				t.Fatalf("Format: %v", err)
			}
			var res Result
			if err := json.Unmarshal(out, &res); err != nil || res.Created != 1 {
				t.Fatalf("result = %s, %v", out, err)
			}
			if len(yapi.saved) != 1 || yapi.saved[0]["token"] != tc.want {
				t.Errorf("saved %v, want it saved with %s", yapi.saved, tc.want)
			}
			if warnings.Len() != 0 {
				t.Errorf("unexpected warning: %s", warnings.String())
			}
		})
	}
}

// The server is the one given with --params, else the yapi.server.<project>
// setting of the exported project, else the yapi.server setting. Each fake
// server knows only the token of its project, so a save also shows which token
// reached which server.
func TestFormatUsesTheServerOfTheProject(t *testing.T) {
	servers := map[string]*fakeYapi{}
	urls := map[string]string{}
	for name, token := range map[string]string{"default": "global-token", "orders": "orders-token", "param": "orders-token"} {
		yapi := &fakeYapi{token: token, categories: map[string]int64{}, existing: map[string]int64{}}
		server := httptest.NewServer(yapi)
		defer server.Close()
		servers[name] = yapi
		urls[name] = server.URL
	}
	for _, tc := range []struct {
		name   string
		params string
		want   string
	}{
		{"the project's own server", `{"projectName":"orders"}`, "orders"},
		{"a project without one", `{"projectName":"billing"}`, "default"},
		{"an export that names no project", `{}`, "default"},
		{"a server given with --params", `{"projectName":"orders","server":"` + urls["param"] + `"}`, "param"},
		{"an empty server in --params", `{"projectName":"orders","server":""}`, "orders"},
		{"a server of spaces in --params", `{"projectName":"orders","server":"  "}`, "orders"},
		{"a project named like the start of another", `{"projectName":"order"}`, "default"},
		{"a project whose server is only a slash", `{"projectName":"slash"}`, "default"},
		{"a project whose server is only spaces", `{"projectName":"blank"}`, "default"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, yapi := range servers {
				yapi.saved = nil
			}
			settings := mapSettings{
				"yapi.server":        urls["default"],
				"yapi.server.orders": " " + urls["orders"] + "/ ",
				"yapi.server.slash":  "/",
				"yapi.server.blank":  "  ",
				"yapi.token":         "global-token",
				"yapi.token.orders":  "orders-token",
			}
			var warnings strings.Builder
			f := &YapiFormatter{client: http.DefaultClient, warnings: &warnings}
			out, err := f.Format([]model.ApiEndpoint{{Name: "ping", Path: "/ping", Method: "GET"}},
				formatter.FormatOptions{Params: json.RawMessage(tc.params), Settings: settings})
			if err != nil {
				t.Fatalf("Format: %v", err)
			}
			var res Result
			if err := json.Unmarshal(out, &res); err != nil || res.Created != 1 {
				t.Fatalf("result = %s, %v", out, err)
			}
			if res.Server != urls[tc.want] {
				t.Errorf("result names server %s, want %s", res.Server, urls[tc.want])
			}
			for name, yapi := range servers {
				want := 0
				if name == tc.want {
					want = 1
				}
				if saved := len(yapi.saved); saved != want {
					t.Errorf("server %s saved %d interfaces, want %d", name, saved, want)
				}
			}
			if warnings.Len() != 0 {
				t.Errorf("unexpected warning: %s", warnings.String())
			}
		})
	}
}

// A server without a token for the exported project prints the import document
// and says which setting to set; without a server, the document is what was
// asked for and nothing is said.
func TestFormatWithoutTokenSaysWhichSettingToSet(t *testing.T) {
	ping := []model.ApiEndpoint{{Name: "ping", Path: "/ping", Method: "GET"}}
	for _, tc := range []struct {
		name     string
		params   string
		settings mapSettings
		warning  []string
	}{
		{"a project", `{"projectName":"billing"}`, mapSettings{"yapi.server": "https://yapi.example.com", "yapi.token.orders": "orders-token"},
			[]string{"https://yapi.example.com", "apilot set yapi.token.billing <token>"}},
		{"no project", `{}`, mapSettings{"yapi.server": "https://yapi.example.com"},
			[]string{"apilot set yapi.token <token>"}},
		{"a project whose name has spaces", `{"projectName":"My Proj (v2)"}`, mapSettings{"yapi.server": "https://yapi.example.com"},
			[]string{`apilot set "yapi.token.My Proj (v2)" <token>`}},
		{"the server given with --params", `{"server":"https://yapi.example.com","projectName":"billing"}`, mapSettings{},
			[]string{"apilot set yapi.token.billing <token>"}},
		{"the project's own server", `{"projectName":"billing"}`, mapSettings{"yapi.server": "https://yapi.example.com", "yapi.server.billing": "https://yapi-b.example.com"},
			[]string{"saved to https://yapi-b.example.com;", "apilot set yapi.token.billing <token>"}},
		{"only the project's own server", `{"projectName":"billing"}`, mapSettings{"yapi.server.billing": "https://yapi-b.example.com"},
			[]string{"saved to https://yapi-b.example.com;", "apilot set yapi.token.billing <token>"}},
		{"the project's own server and only yapi.token", `{"projectName":"billing"}`,
			mapSettings{"yapi.server": "https://yapi.example.com", "yapi.server.billing": "https://yapi-b.example.com", "yapi.token": "global-token"},
			[]string{"saved to https://yapi-b.example.com;", "apilot set yapi.token.billing <token>"}},
		{"no server", `{"projectName":"billing"}`, mapSettings{"yapi.token.billing": "billing-token"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var warnings strings.Builder
			f := &YapiFormatter{client: http.DefaultClient, warnings: &warnings}
			out, err := f.Format(ping, formatter.FormatOptions{Params: json.RawMessage(tc.params), Settings: tc.settings})
			if err != nil {
				t.Fatal(err)
			}
			var doc []map[string]any
			if err := json.Unmarshal(out, &doc); err != nil || len(doc) != 1 {
				t.Fatalf("not an import document: %v\n%s", err, out)
			}
			if tc.warning == nil {
				if warnings.Len() != 0 {
					t.Errorf("unexpected warning: %s", warnings.String())
				}
				return
			}
			for _, want := range tc.warning {
				if !strings.Contains(warnings.String(), want) {
					t.Errorf("warning %q lacks %q", warnings.String(), want)
				}
			}
		})
	}
}
