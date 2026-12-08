package kotlincollector

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	collector "github.com/tangcent/apilot/api-collector"
	model "github.com/tangcent/apilot/api-model"
)

// testdata/folded-class holds three controllers the grammar reads as annotated
// expressions (TestCollectorFixturesFold in the parser package checks that it
// does): DemoController.kt does not end with a line break,
// FileSystemController.kt (after gotson/komga's) is followed by its models, and
// OpenController.kt, declared `public open class`, by a data class.
// testdata/folded-class-reference is the same project with a line break at the
// end of DemoController.kt and the other declarations in files of their own,
// which the grammar reads as declarations. Both export the same endpoints.
func TestFoldedControllersExportAsTheReference(t *testing.T) {
	want, cw := collectDir(t, "testdata/folded-class-reference")
	got, c := collectDir(t, "testdata/folded-class")

	paths := endpointPaths(want)
	if !reflect.DeepEqual(paths, []string{"GET /demo/hello", "POST /demo/echo", "POST /api/v1/filesystem", "GET /open/hello"}) {
		t.Fatalf("reference endpoints = %v", paths)
	}
	if !reflect.DeepEqual(got, want) {
		g, _ := json.MarshalIndent(got, "", "  ")
		w, _ := json.MarshalIndent(want, "", "  ")
		t.Fatalf("folded:\n%s\n\nreference:\n%s", g, w)
	}
	for _, warnings := range [][]string{c.Warnings(), cw.Warnings()} {
		if len(warnings) != 0 {
			t.Errorf("warnings = %q", warnings)
		}
	}
	if !reflect.DeepEqual(c.Unresolved(), cw.Unresolved()) {
		t.Errorf("unresolved: %v, reference %v", c.Unresolved(), cw.Unresolved())
	}

	// What the endpoints hold, so the comparison is not between two empty
	// readings.
	listing := endpointByRoute(t, got, "POST", "/api/v1/filesystem")
	body := listing.RequestBody.Body
	if body == nil || body.Kind != model.KindObject {
		t.Fatalf("listing body = %#v", body)
	}
	objectField(t, body, "path")
	objectField(t, body, "showFiles")
	objectField(t, listing.Response.Body, "directories")
	hello := endpointByRoute(t, got, "GET", "/demo/hello")
	if !strings.Contains(hello.Name+" "+hello.Description, "Greets someone") {
		t.Errorf("hello lost its KDoc: name %q, description %q", hello.Name, hello.Description)
	}
	findParameter(t, hello, "name", "query")
	objectField(t, endpointByRoute(t, got, "POST", "/demo/echo").RequestBody.Body, "text")
}

// Exporting a folded controller's file alone reads it as well.
func TestFoldedControllerInASelectedFile(t *testing.T) {
	dir, err := filepath.Abs("testdata/folded-class")
	if err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string][]string{
		"DemoController.kt":       {"GET /demo/hello", "POST /demo/echo"},
		"FileSystemController.kt": {"POST /api/v1/filesystem"},
		"OpenController.kt":       {"GET /open/hello"},
	} {
		path := filepath.Join(dir, "src", "main", "kotlin", "com", "example", "folded", file)
		c := New().(*KotlinCollector)
		endpoints, err := c.Collect(collector.CollectContext{SourceDir: dir, SourceFiles: []string{path}, NoDeps: true})
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if got := endpointPaths(endpoints); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: endpoints = %v, want %v", file, got, want)
		}
	}
}

// A folded controller that does not read as a declaration fails the run, as a
// controller file the recovery cannot read does: skipping it would drop its
// endpoints silently.
func TestFoldedControllerThatDoesNotReadFails(t *testing.T) {
	abs, err := filepath.Abs("testdata/folded-controller-unreadable")
	if err != nil {
		t.Fatal(err)
	}
	_, err = New().(*KotlinCollector).Collect(collector.CollectContext{SourceDir: abs, NoDeps: true})
	if err == nil || !strings.Contains(err.Error(), "BrokenController.kt:6:") || !strings.Contains(err.Error(), "BrokenController") {
		t.Fatalf("error = %v, want one naming BrokenController.kt:6", err)
	}
}

func endpointPaths(endpoints []collector.ApiEndpoint) []string {
	var out []string
	for _, ep := range endpoints {
		out = append(out, ep.Method+" "+ep.Path)
	}
	return out
}

func endpointByRoute(t *testing.T, endpoints []collector.ApiEndpoint, method, path string) *collector.ApiEndpoint {
	t.Helper()
	for i := range endpoints {
		if endpoints[i].Method == method && endpoints[i].Path == path {
			return &endpoints[i]
		}
	}
	t.Fatalf("no endpoint %s %s; got %v", method, path, strings.Join(endpointPaths(endpoints), ", "))
	return nil
}
