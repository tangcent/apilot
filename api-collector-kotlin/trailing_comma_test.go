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

// The grammar rejects a trailing comma in a type argument or type parameter
// list. testdata/trailing-comma writes one in each place a controller and its
// models can (a parameter, a return type, a constructor property, a superclass,
// class and function type parameters, a type alias, nested lists, annotated type
// arguments, a comment before the ">"); testdata/trailing-comma-without is the
// same project without them. Both export the same endpoints.
func TestTrailingCommasInTypeListsExportAsWithout(t *testing.T) {
	without, cw := collectDir(t, "testdata/trailing-comma-without")
	for _, w := range cw.Warnings() {
		if strings.Contains(w, "grammar") {
			t.Fatalf("the project without trailing commas must parse as written: %s", w)
		}
	}
	with, c := collectDir(t, "testdata/trailing-comma")

	if len(without) != 7 {
		t.Fatalf("expected 7 endpoints, got %d: %v", len(without), endpointNames(without))
	}
	if !reflect.DeepEqual(with, without) {
		got, _ := json.MarshalIndent(with, "", "  ")
		want, _ := json.MarshalIndent(without, "", "  ")
		t.Fatalf("with trailing commas:\n%s\n\nwithout:\n%s", got, want)
	}

	warnings := strings.Join(c.Warnings(), "\n")
	for _, file := range []string{"TagController.kt:", "Models.kt:"} {
		if !strings.Contains(warnings, file) {
			t.Errorf("expected a warning naming %s, got:\n%s", file, warnings)
		}
	}
	if strings.Contains(warnings, "is skipped") {
		t.Errorf("no declaration should be skipped:\n%s", warnings)
	}

	// What the endpoints hold, so the comparison is not between two empty
	// readings.
	settings := endpointAt(t, with, "POST", "/tags/settings").RequestBody.Body
	if settings == nil || settings.Kind != model.KindMap || settings.ValueModel == nil {
		t.Fatalf("settings body = %#v, want a map", settings)
	}
	objectField(t, settings.ValueModel, "readers")
	objectField(t, endpointAt(t, with, "GET", "/tags").Response.Body, "items")
	objectField(t, endpointAt(t, with, "POST", "/tags/search").RequestBody.Body, "ranges")
	// The superclass binds T to Tag through its type argument list.
	objectField(t, endpointAt(t, with, "GET", "/tags/first").Response.Body, "labels")
	if body := endpointAt(t, with, "GET", "/tags/by-name").Response.Body; body == nil || body.Kind != model.KindMap {
		t.Fatalf("by-name response = %#v, want a map through the type alias", body)
	}
	objectField(t, endpointAt(t, with, "POST", "/tags/echo").RequestBody.Body, "value")
}

// Exporting only the controller file reads it with its trailing commas too.
func TestTrailingCommasInASelectedControllerFile(t *testing.T) {
	dir, err := filepath.Abs("testdata/trailing-comma")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "src", "main", "kotlin", "com", "example", "trailing", "TagController.kt")
	c := New().(*KotlinCollector)
	endpoints, err := c.Collect(collector.CollectContext{SourceDir: dir, SourceFiles: []string{file}, NoDeps: true})
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(endpoints) != 7 {
		t.Fatalf("expected 7 endpoints, got %d: %v", len(endpoints), endpointNames(endpoints))
	}
}

func endpointAt(t *testing.T, endpoints []collector.ApiEndpoint, method, path string) *collector.ApiEndpoint {
	t.Helper()
	for i := range endpoints {
		if endpoints[i].Method == method && endpoints[i].Path == path {
			return &endpoints[i]
		}
	}
	t.Fatalf("no endpoint %s %s; got %v", method, path, endpointNames(endpoints))
	return nil
}
