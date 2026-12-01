package javacollector

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	collector "github.com/tangcent/apilot/api-collector"
	"github.com/tangcent/apilot/api-collector-java/maven"
)

// The tests below set Dependencies up over a fake indexer session, which
// answers as maven-indexer-cli serve does and counts what it was asked. The
// process behind a real session is tested in the maven package.

const sessionPageSource = `package com.example.lib;

public class Page {
    private int page;
}
`

// fakeSession is an indexerSession that answers from a function.
type fakeSession struct {
	answer func(args ...string) ([]byte, error)
	asked  [][]string
	closed int
}

func (f *fakeSession) Run(args ...string) ([]byte, error) {
	f.asked = append(f.asked, args)
	return f.answer(args...)
}

func (f *fakeSession) Close() { f.closed++ }

// calls returns the calls of one command: the argument after --json, or the
// first one.
func (f *fakeSession) calls(command string) [][]string {
	var out [][]string
	for _, args := range f.asked {
		if (len(args) > 1 && args[0] == "--json" && args[1] == command) || args[0] == command {
			out = append(out, args)
		}
	}
	return out
}

// contextJSON is what the indexer answers for project-context.
func contextJSON(tree string, declared, resolved int, resolveError string) []byte {
	answer := map[string]any{"kind": "maven", "tree": tree, "declared": make([]struct{}, declared)}
	if tree == "resolved" {
		answer["resolved"] = map[string]any{"coordinates": make([]struct{}, resolved)}
	}
	if resolveError != "" {
		answer["resolveError"] = resolveError
	}
	data, _ := json.Marshal(answer)
	return data
}

// indexer answers project-context from the contexts in turn, the last one
// again once they are used up, explore from sources and get-class with the
// source of a class too.
func indexer(contexts [][]byte, sources map[string]string) func(args ...string) ([]byte, error) {
	next := 0
	return func(args ...string) ([]byte, error) {
		switch {
		case len(args) > 2 && args[1] == "project-context":
			answer := contexts[min(next, len(contexts)-1)]
			next++
			return answer, nil
		case len(args) > 2 && args[1] == "explore":
			classes := []map[string]any{}
			if source, ok := sources[args[2]]; ok {
				classes = append(classes, map[string]any{
					"className": args[2], "artifact": "com.example:lib:1.0.0", "language": "java", "source": source,
				})
			}
			return json.Marshal(map[string]any{
				"classes": classes,
				"_meta":   map[string]any{"project": map[string]any{"resolution": "project-pinned"}},
			})
		case args[0] == "get-class":
			return json.Marshal("```java\n" + sources[args[1]] + "```\n")
		}
		return nil, fmt.Errorf("unexpected call %q", args)
	}
}

// useSession makes the CLI look installed as the given version, leaves the
// project's tree to the session, and returns how many sessions were made.
func useSession(t *testing.T, version string, f *fakeSession) *int {
	t.Helper()
	origAvailable, origVersion, origContext, origSession := mavenAvailable, mavenVersion, loadProjectContext, newIndexerSession
	created := 0
	mavenAvailable = func() bool { return true }
	mavenVersion = func() (string, error) { return version, nil }
	loadProjectContext = maven.LoadProjectContextVia
	newIndexerSession = func() indexerSession {
		created++
		return f
	}
	t.Cleanup(func() {
		mavenAvailable, mavenVersion, loadProjectContext, newIndexerSession = origAvailable, origVersion, origContext, origSession
	})
	return &created
}

func exploreCallOf(class, project string) []string {
	return []string{"--json", "explore", class, "--include", "source", "--max-lines", "100000", "--project-path", project}
}

func TestSetupDependencies_ACLIOlderThan120StartsNoSession(t *testing.T) {
	dir := t.TempDir()
	writePom(t, dir, pomWithDeps)
	f := &fakeSession{answer: func(args ...string) ([]byte, error) { return nil, errors.New("not expected") }}
	created := useSession(t, "1.1.0", f)

	deps := SetupDependencies(dir, false)
	if dr := deps.Resolution(); dr.State != collector.DependencyResolutionActive || deps.Resolver() == nil {
		t.Fatalf("state = %q: types are still resolved with get-class", dr.State)
	}
	deps.Close()
	if *created != 0 || len(f.asked) != 0 || f.closed != 0 {
		t.Errorf("a CLI without explore got a session: created %d, asked %q", *created, f.asked)
	}
}

func TestSetupDependencies_TheSessionAnswersTheTreeOnceAndEveryClass(t *testing.T) {
	dir := t.TempDir()
	writePom(t, dir, pomWithDeps)
	f := &fakeSession{answer: indexer([][]byte{contextJSON("resolved", 2, 14, "")}, map[string]string{"com.example.lib.Page": sessionPageSource})}
	created := useSession(t, "1.2.1", f)

	deps := SetupDependencies(dir, false)
	if dr := deps.Resolution(); dr.State != collector.DependencyResolutionActive || dr.Detail != "" {
		t.Fatalf("state = %q, detail %q; want active with nothing to explain", dr.State, dr.Detail)
	}
	if *created != 1 {
		t.Errorf("%d sessions were made, want one", *created)
	}
	if want := [][]string{{"--json", "project-context", dir}}; !reflect.DeepEqual(f.calls("project-context"), want) {
		t.Errorf("project-context was asked as %q, want once, settled, as %q", f.calls("project-context"), want)
	}

	class := deps.Resolver().ResolveClass("com.example.lib.Page")
	if class == nil || len(class.Fields) != 1 {
		t.Fatalf("class = %+v", class)
	}
	if want := [][]string{exploreCallOf("com.example.lib.Page", dir)}; !reflect.DeepEqual(f.calls("explore"), want) {
		t.Errorf("explore was asked as %q, want %q", f.calls("explore"), want)
	}
	if dr := deps.Resolution(); dr.ResolvedTypes != 1 || len(dr.Failed) != 0 {
		t.Errorf("resolution = %+v", dr)
	}

	if f.closed != 0 {
		t.Error("the session was closed while the dependencies are in use")
	}
	deps.Close()
	if f.closed != 1 {
		t.Errorf("the session was closed %d times by Close, want once", f.closed)
	}
}

// A declared tree that no resolution error explains is asked again, as it is
// of the one-shot CLI. A settled answer makes that a request that is not sent.
func TestSetupDependencies_AnUnsettledTreeIsAskedAgain(t *testing.T) {
	dir := t.TempDir()
	writePom(t, dir, pomWithDeps)
	f := &fakeSession{answer: indexer([][]byte{
		contextJSON("declared", 2, 0, ""),
		contextJSON("resolved", 2, 9, ""),
	}, nil)}
	useSession(t, "1.2.1", f)

	deps := SetupDependencies(dir, false)
	defer deps.Close()
	if n := len(f.calls("project-context")); n != 2 {
		t.Errorf("project-context asked %d times, want twice", n)
	}
	if dr := deps.Resolution(); dr.State != collector.DependencyResolutionActive || dr.Detail != "" {
		t.Errorf("state = %q, detail %q: the second answer is the resolved tree", dr.State, dr.Detail)
	}
}

func TestSetupDependencies_AMultiModuleRootIsAskedThroughTheSession(t *testing.T) {
	dir := t.TempDir()
	writePom(t, dir, pomAggregator)

	f := &fakeSession{answer: indexer([][]byte{contextJSON("resolved", 0, 344, "")}, nil)}
	useSession(t, "1.2.1", f)
	deps := SetupDependencies(dir, false)
	if dr := deps.Resolution(); dr.State != collector.DependencyResolutionActive || dr.Detail != "" || deps.Resolver() == nil {
		t.Errorf("state = %q, detail %q; want active: the modules' tree has dependencies", dr.State, dr.Detail)
	}
	if n := len(f.calls("project-context")); n != 1 {
		t.Errorf("project-context asked %d times, want once", n)
	}
	deps.Close()
	if f.closed != 1 {
		t.Errorf("the session was closed %d times, want once", f.closed)
	}

	// Nothing in the tree: no resolution runs, so nothing keeps the session.
	f = &fakeSession{answer: indexer([][]byte{contextJSON("resolved", 0, 0, "")}, nil)}
	useSession(t, "1.2.1", f)
	deps = SetupDependencies(dir, false)
	if dr := deps.Resolution(); dr.State != collector.DependencyResolutionNoDeps || deps.Resolver() != nil {
		t.Errorf("state = %q, want no-deps: nothing in the tree", dr.State)
	}
	if f.closed != 1 {
		t.Errorf("the session of a project without dependencies was closed %d times, want once", f.closed)
	}
	deps.Close()
	if f.closed != 1 {
		t.Errorf("closing dependencies that hold no session closed one: %d", f.closed)
	}
}

func TestSetupDependencies_AnUnresolvedTreeIsExplainedThroughTheSession(t *testing.T) {
	dir := t.TempDir()
	writePom(t, dir, pomWithDeps)
	f := &fakeSession{answer: indexer([][]byte{contextJSON("declared", 2, 0, "mvn exited with code 1\nat dependency:tree")}, nil)}
	useSession(t, "1.2.1", f)

	deps := SetupDependencies(dir, false)
	defer deps.Close()
	dr := deps.Resolution()
	if dr.State != collector.DependencyResolutionActive {
		t.Fatalf("state = %q, want active: the declared versions still pin", dr.State)
	}
	// The words of TestDependencyResolution_AnUnresolvedTreeIsExplained.
	want := "the project's full dependency tree is unavailable (mvn exited with code 1): only the 2 dependencies its build file declares are pinned to their versions, other types come from the version the index holds"
	if dr.Detail != want {
		t.Errorf("detail = %q\nwant     %q", dr.Detail, want)
	}
	if n := len(f.calls("project-context")); n != 1 {
		t.Errorf("project-context asked %d times, want once: the tree failed, there is nothing to wait for", n)
	}
}

func TestSetupDependencies_AFailedProjectContextIsReportedThroughTheSession(t *testing.T) {
	dir := t.TempDir()
	writePom(t, dir, pomWithDeps)
	answer := indexer(nil, map[string]string{"com.example.lib.Page": sessionPageSource})
	f := &fakeSession{answer: func(args ...string) ([]byte, error) {
		if len(args) > 1 && args[1] == "project-context" {
			return nil, errors.New("SqliteError: database is locked")
		}
		return answer(args...)
	}}
	useSession(t, "1.2.1", f)

	deps := SetupDependencies(dir, false)
	dr := deps.Resolution()
	if dr.State != collector.DependencyResolutionActive {
		t.Fatalf("state = %q, want active: classes can still be read", dr.State)
	}
	want := "maven-indexer-cli could not read the project's dependency tree (maven-indexer-cli project-context: SqliteError: database is locked): types may come from a version other than the one the project uses"
	if dr.Detail != want {
		t.Errorf("detail = %q\nwant     %q", dr.Detail, want)
	}

	// The session stays for the classes, pinned to the project as far as the indexer can.
	if class := deps.Resolver().ResolveClass("com.example.lib.Page"); class == nil {
		t.Error("the class was not read through the session")
	}
	if want := [][]string{exploreCallOf("com.example.lib.Page", dir)}; !reflect.DeepEqual(f.calls("explore"), want) {
		t.Errorf("explore was asked as %q, want %q", f.calls("explore"), want)
	}
	if f.closed != 0 {
		t.Error("the session was closed with the dependencies in use")
	}
	deps.Close()
	if f.closed != 1 {
		t.Errorf("the session was closed %d times, want once", f.closed)
	}
}

func TestSetupDependencies_AnExploreErrorIsReadWithGetClass(t *testing.T) {
	dir := t.TempDir()
	writePom(t, dir, pomWithDeps)
	answer := indexer([][]byte{contextJSON("resolved", 2, 5, "")}, map[string]string{"com.example.lib.Page": sessionPageSource})
	f := &fakeSession{answer: func(args ...string) ([]byte, error) {
		if len(args) > 1 && args[1] == "explore" {
			return nil, errors.New("index is locked")
		}
		return answer(args...)
	}}
	useSession(t, "1.2.1", f)

	deps := SetupDependencies(dir, false)
	defer deps.Close()
	class := deps.Resolver().ResolveClass("com.example.lib.Page")
	if class == nil || len(class.Fields) != 1 {
		t.Fatalf("class = %+v: it is read with get-class when explore fails", class)
	}
	failed := deps.Resolution().Failed
	want := "com.example.lib.Page: explore failed: index is locked; read with get-class instead, not pinned to the project's version"
	if len(failed) != 1 || failed[0] != want {
		t.Errorf("failed = %q, want %q", failed, want)
	}
	if want := [][]string{{"get-class", "com.example.lib.Page", "--json", "--type", "source"}}; !reflect.DeepEqual(f.calls("get-class"), want) {
		t.Errorf("get-class was asked as %q, want %q: it goes through the same runner", f.calls("get-class"), want)
	}
}

func TestSetupDependencies_AGradleProjectAsksTheSameThings(t *testing.T) {
	dir := t.TempDir()
	build := "dependencies {\n    implementation 'com.example:lib:1.0.0'\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "build.gradle"), []byte(build), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &fakeSession{answer: indexer([][]byte{contextJSON("resolved", 1, 8, "")}, map[string]string{"com.example.lib.Page": sessionPageSource})}
	created := useSession(t, "1.2.1", f)

	deps := SetupDependencies(dir, false)
	defer deps.Close()
	if dr := deps.Resolution(); dr.State != collector.DependencyResolutionActive || dr.Detail != "" {
		t.Fatalf("state = %q, detail %q", dr.State, dr.Detail)
	}
	if deps.Resolver().ResolveClass("com.example.lib.Page") == nil {
		t.Fatal("the class was not read")
	}
	if *created != 1 || !reflect.DeepEqual(f.calls("project-context"), [][]string{{"--json", "project-context", dir}}) ||
		!reflect.DeepEqual(f.calls("explore"), [][]string{exploreCallOf("com.example.lib.Page", dir)}) {
		t.Errorf("asked %q", f.asked)
	}
}

func TestSetupDependencies_APathWithSpacesIsOneArgument(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my app", "kpay admin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writePom(t, dir, pomWithDeps)
	f := &fakeSession{answer: indexer([][]byte{contextJSON("resolved", 2, 5, "")}, map[string]string{"com.example.lib.Page": sessionPageSource})}
	useSession(t, "1.2.1", f)

	deps := SetupDependencies(dir, false)
	defer deps.Close()
	if deps.Resolver().ResolveClass("com.example.lib.Page") == nil {
		t.Fatal("the class was not read")
	}
	for _, args := range f.asked {
		joined := strings.Join(args, "\x00")
		if !strings.Contains(joined, dir) {
			t.Errorf("%q does not carry the project path %q whole", args, dir)
		}
	}
	if len(f.asked) != 2 {
		t.Errorf("asked %q, want project-context and one explore", f.asked)
	}
}
