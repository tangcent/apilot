package javacollector

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	collector "github.com/tangcent/apilot/api-collector"
)

// read is how the fake indexer answers explore for one class: the artifact it
// read the class from, and whether that is the project's version.
type read struct {
	artifact string
	pinned   bool
}

// treeIndexer answers project-context with a tree of the given kind and view
// listing coordinates (groupId:artifactId:version, or with a classifier), and
// explore with a class of each name in reads.
func treeIndexer(kind, tree string, coordinates []string, reads map[string]read) func(args ...string) ([]byte, error) {
	return func(args ...string) ([]byte, error) {
		switch {
		case len(args) > 2 && args[1] == "project-context":
			var deps []map[string]string
			for _, c := range coordinates {
				parts := strings.Split(c, ":")
				dep := map[string]string{"groupId": parts[0], "artifactId": parts[1], "version": parts[2], "scope": "compile"}
				if len(parts) == 4 {
					dep["version"], dep["classifier"] = parts[3], parts[2]
				}
				deps = append(deps, dep)
			}
			answer := map[string]any{"kind": kind, "tree": tree, "declared": []any{map[string]string{"groupId": "x", "artifactId": "y"}}}
			if tree == "resolved" {
				answer["resolved"] = map[string]any{"coordinates": deps}
			}
			return json.Marshal(answer)
		case len(args) > 2 && args[1] == "explore":
			class := args[2]
			r, ok := reads[class]
			if !ok {
				return json.Marshal(map[string]any{"classes": []any{}, "_meta": map[string]any{"project": map[string]any{"resolution": "project-pinned"}}})
			}
			pkg, name := class[:strings.LastIndex(class, ".")], class[strings.LastIndex(class, ".")+1:]
			policy := "cache-wide"
			if r.pinned {
				policy = "project-pinned"
			}
			return json.Marshal(map[string]any{
				"classes": []map[string]any{{
					"className": class, "artifact": r.artifact, "language": "java",
					"source": fmt.Sprintf("package %s;\n\npublic class %s {\n    private int value;\n}\n", pkg, name),
				}},
				"_meta": map[string]any{
					"resolved": map[string]any{class: map[string]any{"artifact": r.artifact, "policy": policy}},
					"project":  map[string]any{"resolution": "project-pinned"},
				},
			})
		}
		return nil, fmt.Errorf("unexpected call %q", args)
	}
}

// The classes the indexer reads from another version of a dependency the
// project's tree names are reported by dependency, from 1.3.0, which reads the
// tree's jars from disk: the jar of the version the tree names is not there.
// A class of an artifact the tree does not name, or one read at the project's
// version, is not.
func TestDependencies_StandInsForJarsNotOnDisk(t *testing.T) {
	tree := []string{"com.example:lib:2.0.0", "com.example:other:1.0", "com.example:tools:jdk11:4.1", "com.example:tools:4.2"}
	reads := map[string]read{
		"com.example.lib.Page":    {artifact: "com.example:lib:1.0.0"},
		"com.example.lib.Sort":    {artifact: "com.example:lib:1.0.0"},
		"com.example.lib.Older":   {artifact: "com.example:lib:0.9.0"},
		"com.example.lib.Pinned":  {artifact: "com.example:lib:2.0.0", pinned: true},
		"com.example.other.Thing": {artifact: "com.example:other:0.5"},
		"com.example.tools.Kit":   {artifact: "com.example:tools:4.2"},
		"com.elsewhere.Loose":     {artifact: "com.elsewhere:loose:3.0"},
	}
	resolve := func(t *testing.T, version, kind, view string) (collector.DependencyResolution, string) {
		t.Helper()
		dir := t.TempDir()
		writePom(t, dir, pomWithDeps)
		useSession(t, version, &fakeSession{answer: treeIndexer(kind, view, tree, reads)})
		deps := SetupDependencies(dir, false)
		defer deps.Close()
		for class := range reads {
			if deps.Resolver().ResolveClass(class) == nil {
				t.Fatalf("%s was not resolved", class)
			}
		}
		return deps.Resolution(), dir
	}

	t.Run("1.3.0", func(t *testing.T) {
		dr, dir := resolve(t, "1.3.0", "maven", "resolved")
		want := []collector.DependencyStandIn{
			{Artifact: "com.example:lib", Version: "2.0.0", ReadFrom: "1.0.0", Types: []string{"com.example.lib.Page", "com.example.lib.Sort"}},
			{Artifact: "com.example:lib", Version: "2.0.0", ReadFrom: "0.9.0", Types: []string{"com.example.lib.Older"}},
			{Artifact: "com.example:other", Version: "1.0", ReadFrom: "0.5", Types: []string{"com.example.other.Thing"}},
		}
		if !reflect.DeepEqual(dr.StandIns, want) {
			t.Errorf("stand-ins:\n got  %+v\n want %+v", dr.StandIns, want)
		}
		// A version the tree names, with a classifier or not, is no stand-in.
		wantUnpinned := []string{"com.elsewhere.Loose (com.elsewhere:loose:3.0)", "com.example.tools.Kit (com.example:tools:4.2)"}
		if !reflect.DeepEqual(dr.Unpinned, wantUnpinned) {
			t.Errorf("unpinned = %q, want %q", dr.Unpinned, wantUnpinned)
		}
		if want := "reload the project in the IDE, or run `mvn -DskipTests compile` in " + dir; dr.Download != want {
			t.Errorf("download = %q, want %q", dr.Download, want)
		}
		if dr.ResolvedTypes != len(reads) {
			t.Errorf("resolved %d types, want %d", dr.ResolvedTypes, len(reads))
		}
	})

	t.Run("a Gradle build", func(t *testing.T) {
		dr, dir := resolve(t, "1.4.2", "gradle", "resolved")
		if len(dr.StandIns) != 3 {
			t.Errorf("stand-ins = %+v", dr.StandIns)
		}
		if want := "reload the project in the IDE, or run `gradle classes` in " + dir; dr.Download != want {
			t.Errorf("download = %q, want %q", dr.Download, want)
		}
	})

	// The wrapper of a Gradle build runs it, as the indexer runs it.
	for _, wrapper := range []string{"gradlew", "gradlew.bat"} {
		if got := downloadGuidance("gradle", writeFile(t, wrapper)); !strings.Contains(got, "`./gradlew classes`") {
			t.Errorf("with %s: download = %q", wrapper, got)
		}
	}
	if got := downloadGuidance("none", t.TempDir()); got != "" {
		t.Errorf("without a known build: download = %q, want none", got)
	}

	// A CLI that reads from its index, or one whose version is unknown, and a
	// tree that was not resolved, say nothing about jars: every class not read
	// from the project's version is listed as before.
	for _, tt := range []struct{ name, version, view string }{
		{"1.2.1", "1.2.1", "resolved"},
		{"an unknown version", "dev", "resolved"},
		{"a tree not resolved", "1.3.0", "declared"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dr, _ := resolve(t, tt.version, "maven", tt.view)
			if dr.StandIns != nil || dr.Download != "" {
				t.Errorf("stand-ins %+v, download %q; want none", dr.StandIns, dr.Download)
			}
			if len(dr.Unpinned) != 6 {
				t.Errorf("unpinned = %q, want the 6 classes not read at the project's version", dr.Unpinned)
			}
		})
	}
}

// writeFile makes a directory holding an empty file of the given name.
func writeFile(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Stand-ins are ordered by how many types each holds, then by name.
func TestDependencies_StandInsOrder(t *testing.T) {
	d := &Dependencies{treeVersions: map[string][]string{"g:b": {"2"}, "g:a": {"2"}, "g:c": {"2"}}}
	rest, standIns := d.standIns(map[string]string{
		"b.One": "g:b:1",
		"a.One": "g:a:1",
		"c.One": "g:c:1", "c.Two": "g:c:1",
	})
	if len(rest) != 0 {
		t.Errorf("rest = %q", rest)
	}
	var order []string
	for _, s := range standIns {
		order = append(order, s.Artifact)
	}
	if want := []string{"g:c", "g:a", "g:b"}; !reflect.DeepEqual(order, want) {
		t.Errorf("order = %q, want %q", order, want)
	}
}
