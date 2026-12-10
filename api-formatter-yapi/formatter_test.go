package yapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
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
	name       string // the project's name; none is given when empty
	noProject  bool   // answer /api/project/get with no project in it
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
		if f.noProject {
			reply(map[string]any{})
			return
		}
		project := map[string]any{"_id": 7}
		if f.name != "" {
			project["name"] = f.name
		}
		reply(project)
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

// The result names the project by its id and by the name YApi gives it, and so
// does the error of an export that saved only some endpoints; without a name
// from YApi, the id alone names it.
func TestFormatNamesTheProject(t *testing.T) {
	for _, tc := range []struct {
		name    string
		project string
		label   string
	}{
		{"a name", "Order service", `YApi project 7 "Order service" (`},
		{"a name in Chinese", "订单服务", `YApi project 7 "订单服务" (`},
		{"a name with quotes", `Orders "v2"`, `YApi project 7 "Orders \"v2\"" (`},
		{"no name", "", "YApi project 7 ("},
	} {
		t.Run(tc.name, func(t *testing.T) {
			yapi := &fakeYapi{token: "secret", name: tc.project, categories: map[string]int64{}, existing: map[string]int64{}}
			server := httptest.NewServer(yapi)
			defer server.Close()
			f := &YapiFormatter{client: server.Client()}
			opts := formatter.FormatOptions{Params: json.RawMessage(`{"server":"` + server.URL + `","token":"secret"}`)}

			out, err := f.Format([]model.ApiEndpoint{{Name: "ping", Path: "/ping", Method: "GET"}}, opts)
			if err != nil {
				t.Fatalf("Format: %v", err)
			}
			var res map[string]any
			if err := json.Unmarshal(out, &res); err != nil {
				t.Fatalf("result is not JSON: %v\n%s", err, out)
			}
			if res["project"] != float64(7) {
				t.Errorf("project = %v, want 7", res["project"])
			}
			name, ok := res["projectName"]
			if tc.project == "" && ok {
				t.Errorf("a project YApi gives no name for has projectName %v", name)
			}
			if tc.project != "" && name != tc.project {
				t.Errorf("projectName = %v, want %q", name, tc.project)
			}

			yapi.failPath = "/ping"
			_, err = f.Format([]model.ApiEndpoint{
				{Name: "ping", Path: "/ping", Method: "GET"},
				{Name: "pong", Path: "/pong", Method: "GET"},
			}, opts)
			if err == nil || !strings.Contains(err.Error(), tc.label) {
				t.Errorf("partial-failure error %v does not name the project as %s", err, tc.label)
			}
		})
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

// A YApi that accepts the token but answers with no project saves nothing.
func TestFormatRejectsAnAnswerWithoutAProject(t *testing.T) {
	yapi := &fakeYapi{token: "secret", noProject: true, categories: map[string]int64{}, existing: map[string]int64{}}
	server := httptest.NewServer(yapi)
	defer server.Close()
	f := &YapiFormatter{client: server.Client()}
	_, err := f.Format([]model.ApiEndpoint{{Name: "ping", Path: "/ping", Method: "GET"}},
		formatter.FormatOptions{Params: json.RawMessage(`{"server":"` + server.URL + `","token":"secret"}`)})
	if err == nil || !strings.Contains(err.Error(), "the token does not name a project") {
		t.Fatalf("expected the project check to fail, got %v", err)
	}
	if len(yapi.saved) != 0 {
		t.Errorf("saved %v without a project", yapi.saved)
	}
}

func TestFormatWithoutServerPrintsImportDocument(t *testing.T) {
	f := New().(*YapiFormatter)
	if f.warnings != os.Stderr {
		t.Errorf("New must warn on stderr, warns on %v", f.warnings)
	}
	var warnings strings.Builder
	f.warnings = &warnings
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
	if !strings.Contains(warnings.String(), "apilot set yapi.server <url>") {
		t.Errorf("an export without settings does not say how to save it: %q", warnings.String())
	}

	empty, err := f.Format(nil, formatter.FormatOptions{})
	if err != nil || strings.TrimSpace(string(empty)) != "[]" {
		t.Fatalf("an empty export is an empty document, got %q, %v", empty, err)
	}
}

// The token is the one given with --params, else the yapi.token.<project>
// setting of the exported project, else the yapi.token setting. Each is
// trimmed, so a token of only spaces counts as unset.
func TestFormatUsesTheTokenOfTheProject(t *testing.T) {
	settings := mapSettings{
		"yapi.token":        "global-token",
		"yapi.token.orders": "orders-token",
		"yapi.token.blank":  "   ",
		"yapi.token.padded": " padded-token\n",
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
		{"a token of spaces in --params", `{"projectName":"orders","token":"  "}`, "orders-token"},
		{"a token with spaces around it in --params", `{"projectName":"orders","token":" param-token "}`, "param-token"},
		{"a project whose token is only spaces", `{"projectName":"blank"}`, "global-token"},
		{"a project whose token has spaces around it", `{"projectName":"padded"}`, "padded-token"},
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

// Without a server or without a token for the exported project, the export
// prints the import document and one warning that names the command of each
// missing setting, and of no setting that is there.
func TestFormatWithoutServerOrTokenSaysWhichSettingToSet(t *testing.T) {
	ping := []model.ApiEndpoint{{Name: "ping", Path: "/ping", Method: "GET"}}
	setServer, setToken := "apilot set yapi.server", "apilot set yapi.token"
	noServer := []string{"no YApi server is set, so", "instead of saved to YApi;", "run: apilot set yapi.server <url>"}
	for _, tc := range []struct {
		name     string
		params   string
		settings mapSettings
		warning  []string
		absent   []string
	}{
		// A server and no token.
		{"a project", `{"projectName":"billing"}`, mapSettings{"yapi.server": "https://yapi.example.com", "yapi.token.orders": "orders-token"},
			[]string{"https://yapi.example.com", "apilot set yapi.token.billing <token>"}, []string{setServer}},
		{"no project", `{}`, mapSettings{"yapi.server": "https://yapi.example.com"},
			[]string{"apilot set yapi.token <token>"}, []string{setServer}},
		{"a project whose name has spaces", `{"projectName":"My Proj (v2)"}`, mapSettings{"yapi.server": "https://yapi.example.com"},
			[]string{`apilot set "yapi.token.My Proj (v2)" <token>`}, []string{setServer}},
		{"the server given with --params", `{"server":"https://yapi.example.com","projectName":"billing"}`, mapSettings{},
			[]string{"apilot set yapi.token.billing <token>"}, []string{setServer}},
		{"the project's own server", `{"projectName":"billing"}`, mapSettings{"yapi.server": "https://yapi.example.com", "yapi.server.billing": "https://yapi-b.example.com"},
			[]string{"saved to https://yapi-b.example.com;", "apilot set yapi.token.billing <token>"}, []string{setServer}},
		{"only the project's own server", `{"projectName":"billing"}`, mapSettings{"yapi.server.billing": "https://yapi-b.example.com"},
			[]string{"saved to https://yapi-b.example.com;", "apilot set yapi.token.billing <token>"}, []string{setServer}},
		{"the project's own server and only yapi.token", `{"projectName":"billing"}`,
			mapSettings{"yapi.server": "https://yapi.example.com", "yapi.server.billing": "https://yapi-b.example.com", "yapi.token": "global-token"},
			[]string{"saved to https://yapi-b.example.com;", "apilot set yapi.token.billing <token>"}, []string{setServer}},
		{"a server and a token of spaces in --params", `{"projectName":"billing","token":"  "}`, mapSettings{"yapi.server": "https://yapi.example.com"},
			[]string{"no YApi token for this project", "apilot set yapi.token.billing <token>"}, []string{setServer}},
		{"a server and a project token of only spaces", `{"projectName":"billing"}`, mapSettings{"yapi.server": "https://yapi.example.com", "yapi.token.billing": " "},
			[]string{"no YApi token for this project", "apilot set yapi.token.billing <token>"}, []string{setServer}},

		// A token and no server.
		{"no server, the project's own token", `{"projectName":"billing"}`, mapSettings{"yapi.token.billing": "billing-token"},
			noServer, []string{setToken, "neither"}},
		{"no server, only yapi.token", `{"projectName":"billing"}`, mapSettings{"yapi.token": "global-token"},
			noServer, []string{setToken, "neither"}},
		{"no server, a token given with --params", `{"projectName":"billing","token":"param-token"}`, mapSettings{},
			noServer, []string{setToken, "neither"}},
		{"a server of only a slash", `{"projectName":"billing"}`, mapSettings{"yapi.server": "/", "yapi.token.billing": "billing-token"},
			noServer, []string{setToken, "neither"}},
		{"a server of spaces in --params and none set", `{"server":"  ","projectName":"billing"}`, mapSettings{"yapi.token.billing": "billing-token"},
			noServer, []string{setToken, "neither"}},
		{"only another project's server", `{"projectName":"billing"}`, mapSettings{"yapi.server.orders": "https://yapi-b.example.com", "yapi.token.billing": "billing-token"},
			noServer, []string{setToken, "neither", "yapi-b.example.com"}},

		// Neither.
		{"neither", `{"projectName":"billing"}`, mapSettings{},
			[]string{"neither a YApi server nor a token for this project is set,", "run: apilot set yapi.server <url>, then copy the token", "apilot set yapi.token.billing <token>"}, nil},
		{"neither, only a yapi.token of spaces", `{"projectName":"billing"}`, mapSettings{"yapi.token": "  "},
			[]string{"neither a YApi server nor a token", "apilot set yapi.server <url>, then", "apilot set yapi.token.billing <token>"}, nil},
		{"neither, a token of spaces in --params", `{"projectName":"billing","token":"  "}`, mapSettings{},
			[]string{"neither a YApi server nor a token", "apilot set yapi.server <url>, then", "apilot set yapi.token.billing <token>"}, nil},
		{"neither, no project", `{}`, mapSettings{},
			[]string{"apilot set yapi.server <url>, then", "apilot set yapi.token <token>"}, nil},
		{"neither, a project whose name has spaces", `{"projectName":"My Proj (v2)"}`, mapSettings{},
			[]string{"apilot set yapi.server <url>, then", `apilot set "yapi.token.My Proj (v2)" <token>`}, nil},
		{"neither, only another project's token", `{"projectName":"billing"}`, mapSettings{"yapi.token.orders": "orders-token"},
			[]string{"apilot set yapi.server <url>, then", "apilot set yapi.token.billing <token>"}, []string{"yapi.token.orders"}},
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
			got := warnings.String()
			if !strings.HasPrefix(got, "warning: ") || strings.Count(got, "\n") != 1 || !strings.HasSuffix(got, "\n") {
				t.Errorf("want one warning line, got %q", got)
			}
			for _, want := range tc.warning {
				if !strings.Contains(got, want) {
					t.Errorf("warning %q lacks %q", got, want)
				}
			}
			for _, unwanted := range tc.absent {
				if strings.Contains(got, unwanted) {
					t.Errorf("warning %q names %q", got, unwanted)
				}
			}
		})
	}
}
