// Package yapi implements a Formatter that exports endpoints to YApi.
//
// With a YApi server and a project token, the endpoints are saved to that
// project through YApi's open API and the formatter prints the project's id
// and name and what it created, updated or failed to save. Without a server
// or without a token it prints the interfaces in the JSON shape YApi's "data
// import" accepts, so the export can be checked or imported by hand, and a
// warning names the settings that are missing to save it.
package yapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	formatter "github.com/tangcent/apilot/api-formatter"
	model "github.com/tangcent/apilot/api-model"
)

// Params are the formatter's options, given with --params.
type Params struct {
	// Server is the YApi base URL. Without it, the yapi.server.<project>
	// setting of the exported project is the default, then the yapi.server
	// setting.
	Server string `json:"server"`
	// Token is the YApi project token. Without it, the yapi.token.<project>
	// setting of the exported project is the default, then the yapi.token
	// setting, which is not sent to the project's own yapi.server.<project>.
	Token string `json:"token"`
	// Rules names extra EasyYapi rules files (paths or URLs), read after the
	// .easy.api.config files found in the project.
	Rules []string `json:"rules"`
	// SourceDir is where the project's sources are; the engine fills it in.
	SourceDir string `json:"sourceDir"`
	// ProjectName is the name of the exported project, the name of its root
	// directory; the engine fills it in.
	ProjectName string `json:"projectName"`
}

// YapiFormatter exports endpoints to YApi.
type YapiFormatter struct {
	client *http.Client
	// warnings receives what the export cannot do as asked, such as saving
	// without a server or a token to save with.
	warnings io.Writer
}

// New returns a YApi formatter.
func New() formatter.Formatter {
	return &YapiFormatter{client: &http.Client{Timeout: 30 * time.Second}, warnings: os.Stderr}
}

func (f *YapiFormatter) Name() string { return "yapi" }

func (f *YapiFormatter) RequiredSettings() []formatter.SettingDef {
	return []formatter.SettingDef{
		{
			Key:         "yapi.server",
			Description: "YApi server URL, e.g. https://yapi.example.com, used for every project without a server of its own; with a token for the exported project, the export is saved to YApi",
		},
		{
			Key:         "yapi.server.<project>",
			Description: "YApi server URL for one project, named after its root directory; overrides yapi.server",
		},
		{
			Key:         "yapi.token",
			Description: "YApi project token, used for every project without a token of its own, except on a project's own yapi.server.<project>",
		},
		{
			Key:         "yapi.token.<project>",
			Description: "YApi project token for one project, named after its root directory; overrides yapi.token",
		},
	}
}

func (f *YapiFormatter) Format(endpoints []model.ApiEndpoint, opts formatter.FormatOptions) ([]byte, error) {
	var p Params
	if err := opts.DecodeParams(&p); err != nil {
		return nil, err
	}
	// yapi.token belongs to a project on another server than a project's own
	// yapi.server.<project>, so it is not sent there: such a project needs a
	// token of its own.
	server, ownServer := serverURL(p.Server), false
	if server == "" && p.ProjectName != "" {
		server = serverURL(setting(opts, projectKey("yapi.server", p.ProjectName)))
		ownServer = server != ""
	}
	if server == "" {
		server = serverURL(setting(opts, "yapi.server"))
	}
	// A token is trimmed like a server, so one of only spaces counts as unset.
	token := firstNonEmpty(strings.TrimSpace(p.Token), strings.TrimSpace(setting(opts, projectKey("yapi.token", p.ProjectName))))
	if token == "" && !ownServer {
		token = strings.TrimSpace(setting(opts, "yapi.token"))
	}

	rules, err := LoadRules(p.SourceDir, p.Rules, HTTPFetcher(f.client))
	if err != nil {
		return nil, err
	}
	builder := &schemaBuilder{rules: rules}
	interfaces := make([]Interface, 0, len(endpoints))
	for _, ep := range endpoints {
		interfaces = append(interfaces, buildInterface(ep, builder))
	}

	if server == "" || token == "" {
		if f.warnings != nil {
			fmt.Fprintln(f.warnings, missingSettingWarning(server, token, p.ProjectName))
		}
		return json.MarshalIndent(importDocument(interfaces), "", "  ")
	}

	result, err := upload(&client{server: server, token: token, http: f.client}, interfaces)
	if err != nil {
		return nil, fmt.Errorf("saving to YApi at %s: %w", server, err)
	}
	result.Rules = rules.Sources
	result.Warnings = rules.Warnings
	if result.Failed > 0 {
		var msg strings.Builder
		fmt.Fprintf(&msg, "%d of %d endpoints were not saved to YApi project %s (created: %d, updated: %d, failed: %d)",
			result.Failed, len(interfaces), result.projectLabel(), result.Created, result.Updated, result.Failed)
		for _, item := range result.Items {
			if item.Status == "failed" {
				fmt.Fprintf(&msg, "\n  failed: %s %s: %s", item.Method, item.Path, item.Reason)
			}
		}
		return nil, errors.New(msg.String())
	}
	return json.MarshalIndent(result, "", "  ")
}

// missingSettingWarning says why an export printed the import document instead
// of saving it: the server or the project's token is not set, or neither is.
// It names the apilot set command of each missing setting, so the next export
// can save.
func missingSettingWarning(server, token, project string) string {
	setToken := "copy the token of its YApi project (project settings, token) and run: apilot set " +
		commandArg(projectKey("yapi.token", project)) + " <token>"
	const notSaved = "so the endpoints are printed as YApi import JSON instead of saved to "
	switch {
	case server != "":
		return "warning: no YApi token for this project, " + notSaved + server + "; " + setToken
	case token != "":
		return "warning: no YApi server is set, " + notSaved + "YApi; to save them, run: apilot set yapi.server <url>"
	default:
		return "warning: neither a YApi server nor a token for this project is set, " + notSaved +
			"YApi; to save them, run: apilot set yapi.server <url>, then " + setToken
	}
}

// category is one entry of YApi's import format: a category and its
// interfaces.
type category struct {
	Name string      `json:"name"`
	Desc string      `json:"desc"`
	List []Interface `json:"list"`
}

// importDocument groups the interfaces by category, in first-seen order.
func importDocument(interfaces []Interface) []category {
	out := []category{}
	index := map[string]int{}
	for _, it := range interfaces {
		i, ok := index[it.category]
		if !ok {
			i = len(out)
			index[it.category] = i
			out = append(out, category{Name: it.category, List: []Interface{}})
		}
		out[i].List = append(out[i].List, it)
	}
	return out
}

func setting(opts formatter.FormatOptions, key string) string {
	if opts.Settings == nil {
		return ""
	}
	return opts.Settings.Get(key)
}

// projectKey is the setting that holds a value of the project, such as its
// yapi.token.<project> for the base yapi.token, or the base itself when the
// export names no project.
func projectKey(base, project string) string {
	if project == "" {
		return base
	}
	return base + "." + project
}

// serverURL is a server setting without surrounding spaces and trailing
// slashes, so a value of only those counts as unset.
func serverURL(s string) string {
	return strings.TrimRight(strings.TrimSpace(s), "/")
}

// commandArg writes s as one argument of a command to copy into a shell:
// quoted when it holds anything but letters, digits, dots, dashes and
// underscores, such as the spaces of a directory name.
func commandArg(s string) string {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_') {
			return `"` + s + `"`
		}
	}
	return s
}
