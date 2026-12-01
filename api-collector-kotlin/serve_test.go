package kotlincollector

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	collector "github.com/tangcent/apilot/api-collector"
)

// These tests export a whole project through the real dependency setup, with a
// fake maven-indexer-cli on PATH: a .cmd file on Windows, as the real one is, a
// shell script elsewhere. The fake is this test binary run again; it logs each
// start and each request, so a test can tell one `serve` process from one
// process per class.

const fakeIndexerEnv = "APILOT_FAKE_SERVE_INDEXER_DIR"
const fakeIndexerNoServeEnv = "APILOT_FAKE_SERVE_INDEXER_NO_SERVE"

// The command that the fake serve reads and never answers.
const fakeIndexerServeHangEnv = "APILOT_FAKE_SERVE_INDEXER_HANG"

// TestFakeServeIndexer does nothing in a normal run. Run again by the fake
// maven-indexer-cli, it plays the CLI, and exits. Its name is no prefix of
// another test's, as -test.run matches names by substring.
func TestFakeServeIndexer(t *testing.T) {
	dir := os.Getenv(fakeIndexerEnv)
	if dir == "" {
		return
	}
	var args []string
	for i, arg := range os.Args {
		if arg == "--" {
			args = os.Args[i+1:]
			break
		}
	}
	os.Exit(runFakeIndexer(dir, args))
}

func fakeLog(dir, format string, a ...any) {
	f, err := os.OpenFile(filepath.Join(dir, "log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%d %s\n", os.Getpid(), fmt.Sprintf(format, a...))
}

func runFakeIndexer(dir string, args []string) int {
	var sources map[string]string
	if data, err := os.ReadFile(filepath.Join(dir, "sources.json")); err == nil {
		json.Unmarshal(data, &sources)
	}
	// answer is what the CLI prints with --json for a request.
	answer := func(command string, identifier string) any {
		switch command {
		case "explore":
			classes := []map[string]string{}
			if source, ok := sources[identifier]; ok {
				classes = append(classes, map[string]string{
					"className": identifier, "artifact": "com.example:lib:1.0.0", "source": source, "language": "kotlin",
				})
			}
			return map[string]any{"classes": classes}
		default:
			return map[string]any{"kind": "maven", "tree": "resolved", "declared": []any{map[string]any{}}, "resolved": map[string]any{"coordinates": []any{map[string]any{}, map[string]any{}}}}
		}
	}

	switch {
	case len(args) == 1 && args[0] == "--version":
		fakeLog(dir, "version")
		fmt.Println("1.2.1")
		return 0
	case len(args) == 1 && args[0] == "serve":
		if os.Getenv(fakeIndexerNoServeEnv) != "" {
			fakeLog(dir, "no-serve")
			fmt.Fprintln(os.Stderr, "error: unknown command 'serve'")
			return 1
		}
		fakeLog(dir, "serve")
		in := bufio.NewReader(os.Stdin)
		out := bufio.NewWriter(os.Stdout)
		for {
			line, err := in.ReadBytes('\n')
			if err != nil {
				return 0
			}
			var req struct {
				ID      json.RawMessage `json:"id"`
				Command string          `json:"command"`
				Args    struct {
					Identifiers []string `json:"identifiers"`
					ProjectPath string   `json:"projectPath"`
				} `json:"args"`
			}
			if err := json.Unmarshal(line, &req); err != nil {
				return 2
			}
			identifier := ""
			if len(req.Args.Identifiers) > 0 {
				identifier = req.Args.Identifiers[0]
			}
			fakeLog(dir, "request %s %s | %s", req.Command, identifier, req.Args.ProjectPath)
			if hang := os.Getenv(fakeIndexerServeHangEnv); hang != "" && hang == req.Command {
				time.Sleep(time.Hour)
			}
			result, _ := json.Marshal(answer(req.Command, identifier))
			fmt.Fprintf(out, "{\"id\":%s,\"result\":%s}\n", req.ID, result)
			out.Flush()
		}
	case len(args) >= 3 && args[0] == "--json" && (args[1] == "explore" || args[1] == "project-context"):
		fakeLog(dir, "oneshot %s %s", args[1], args[2])
		data, _ := json.MarshalIndent(answer(args[1], args[2]), "", "  ")
		fmt.Println(string(data))
		return 0
	}
	fmt.Fprintln(os.Stderr, "error: unexpected call", strings.Join(args, " "))
	return 1
}

// installFakeIndexer puts a fake maven-indexer-cli, which holds the sources of
// librarySources, first on PATH, and returns the directory of its log.
func installFakeIndexer(t *testing.T, noServe bool) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	bin, state := filepath.Join(root, "bin"), filepath.Join(root, "state")
	for _, dir := range []string{bin, state} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sources, err := json.Marshal(librarySources)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "sources.json"), sources, 0o644); err != nil {
		t.Fatal(err)
	}

	if runtime.GOOS == "windows" {
		script := fmt.Sprintf("@\"%s\" -test.run=TestFakeServeIndexer -- %%*\r\n", exe)
		err = os.WriteFile(filepath.Join(bin, "maven-indexer-cli.cmd"), []byte(script), 0o644)
	} else {
		script := fmt.Sprintf("#!/bin/sh\nexec '%s' -test.run=TestFakeServeIndexer -- \"$@\"\n", exe)
		err = os.WriteFile(filepath.Join(bin, "maven-indexer-cli"), []byte(script), 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(fakeIndexerEnv, state)
	if noServe {
		t.Setenv(fakeIndexerNoServeEnv, "1")
	}
	return state
}

// fakeLogLine is one line of the fake CLI's log: who logged it, and what.
type fakeLogLine struct {
	pid  int
	text string
}

func readFakeLog(t *testing.T, state string) []fakeLogLine {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(state, "log"))
	if err != nil {
		t.Fatalf("the fake maven-indexer-cli was never run: %v", err)
	}
	var lines []fakeLogLine
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var l fakeLogLine
		pid, text, _ := strings.Cut(strings.TrimSpace(line), " ")
		if _, err := fmt.Sscan(pid, &l.pid); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		l.text = text
		lines = append(lines, l)
	}
	return lines
}

// with returns what the lines that start with prefix say after it.
func with(lines []fakeLogLine, prefix string) []fakeLogLine {
	var out []fakeLogLine
	for _, l := range lines {
		if l.text == prefix || strings.HasPrefix(l.text, prefix+" ") {
			out = append(out, fakeLogLine{l.pid, strings.TrimSpace(strings.TrimPrefix(l.text, prefix))})
		}
	}
	return out
}

const libraryPom = `<project><modelVersion>4.0.0</modelVersion>
<groupId>com.example</groupId><artifactId>app</artifactId><version>1.0.0</version>
<dependencies><dependency><groupId>com.example</groupId><artifactId>lib</artifactId><version>1.0.0</version></dependency></dependencies>
</project>`

func projectWithPom(project map[string]string) map[string]string {
	files := map[string]string{"pom.xml": libraryPom}
	for name, content := range project {
		files[name] = content
	}
	return files
}

// exportThroughTheCLI exports the project in root as apilot does: the
// collector sets the dependency resolution up itself.
func exportThroughTheCLI(t *testing.T, root string) ([]collector.ApiEndpoint, *KotlinCollector) {
	t.Helper()
	c := New().(*KotlinCollector)
	endpoints, err := c.Collect(collector.CollectContext{SourceDir: root})
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	return endpoints, c
}

// requestedClasses returns the classes the CLI was asked for, sorted: as
// requests to serve, and as one-shot calls.
func requestedClasses(lines []fakeLogLine) (served, oneShot []string) {
	for _, l := range with(lines, "request explore") {
		class, _, _ := strings.Cut(l.text, " | ")
		served = append(served, class)
	}
	for _, l := range with(lines, "oneshot explore") {
		oneShot = append(oneShot, l.text)
	}
	sort.Strings(served)
	sort.Strings(oneShot)
	return
}

// One export reads the project's tree and the classes of both halves of a
// mixed tree from a single serve process, and the endpoints are those the
// one-shot calls give.
func TestMixedExportUsesOneServeProcess(t *testing.T) {
	for _, tc := range []struct{ name, dir string }{
		{"a project directory", "app"},
		{"a project directory with spaces", "my app"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), tc.dir)
			writeTree(t, root, projectWithPom(selectedMixedProject))
			// What the export is without a serve process: each class read by its own call.
			want, wantCollector, _ := mustCollectSelected(t, root, collector.CollectContext{})

			state := installFakeIndexer(t, false)
			got, c := exportThroughTheCLI(t, root)

			if !reflect.DeepEqual(got, want) || len(want) != 4 {
				t.Errorf("endpoints through serve %v, one process per call %v; want the same four", folderNames(got), folderNames(want))
			}
			if !reflect.DeepEqual(c.Unresolved(), wantCollector.Unresolved()) || len(c.Unresolved()) != 0 {
				t.Errorf("unresolved through serve %v, one process per call %v", c.Unresolved(), wantCollector.Unresolved())
			}
			if dr := c.DependencyResolution(); dr.State != collector.DependencyResolutionActive || dr.Detail != "" || dr.ResolvedTypes != 2 || len(dr.Failed) != 0 {
				t.Errorf("resolution = %+v", dr)
			}

			lines := readFakeLog(t, state)
			serves := with(lines, "serve")
			if len(serves) != 1 {
				t.Fatalf("serve was started %d times, want once: %v", len(serves), lines)
			}
			for _, l := range lines {
				if strings.HasPrefix(l.text, "request ") && l.pid != serves[0].pid {
					t.Errorf("%q was answered by process %d, not the serve process %d", l.text, l.pid, serves[0].pid)
				}
			}
			served, oneShot := requestedClasses(lines)
			if want := []string{"com.example.lib.PageData", "com.example.lib.Wrapper"}; !reflect.DeepEqual(served, want) {
				t.Errorf("serve was asked for %v, want one request for each class of both halves: %v", served, want)
			}
			if len(oneShot) != 0 || len(with(lines, "oneshot project-context")) != 0 {
				t.Errorf("calls were made one process at a time: %v", lines)
			}
			contexts := with(lines, "request project-context")
			if len(contexts) != 1 || !strings.HasSuffix(contexts[0].text, "| "+root) {
				t.Errorf("project-context was asked %v, want once, for %s", contexts, root)
			}
			if n := len(with(lines, "version")); n != 1 {
				t.Errorf("the version was asked %d times, want once", n)
			}
			if processRunning(serves[0].pid) {
				t.Errorf("the serve process %d is still running after the export", serves[0].pid)
			}
		})
	}
}

func TestKotlinExportUsesOneServeProcess(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, projectWithPom(selectedKotlinProject))
	want, _, _ := mustCollectSelected(t, root, collector.CollectContext{})

	state := installFakeIndexer(t, false)
	got, c := exportThroughTheCLI(t, root)
	if !reflect.DeepEqual(got, want) || len(want) != 3 {
		t.Errorf("endpoints through serve %v, one process per call %v; want the same three", folderNames(got), folderNames(want))
	}
	if unresolved := c.Unresolved(); len(unresolved) != 0 {
		t.Errorf("unresolved = %v", unresolved)
	}

	lines := readFakeLog(t, state)
	if n := len(with(lines, "serve")); n != 1 {
		t.Fatalf("serve was started %d times, want once: %v", n, lines)
	}
	served, oneShot := requestedClasses(lines)
	if want := []string{"com.example.lib.PageData", "com.example.lib.PageQuery", "com.example.lib.Wrapper"}; !reflect.DeepEqual(served, want) || len(oneShot) != 0 {
		t.Errorf("serve was asked for %v, one-shot calls for %v; want %v and none", served, oneShot, want)
	}
}

// A CLI without serve costs one start that fails, and then answers as before.
func TestExportWithACLIWithoutServe(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, projectWithPom(selectedMixedProject))
	want, _, _ := mustCollectSelected(t, root, collector.CollectContext{})

	state := installFakeIndexer(t, true)
	got, c := exportThroughTheCLI(t, root)
	if !reflect.DeepEqual(got, want) || len(want) != 4 {
		t.Errorf("endpoints without serve %v, one process per call %v; want the same four", folderNames(got), folderNames(want))
	}
	if dr := c.DependencyResolution(); dr.State != collector.DependencyResolutionActive || dr.Detail != "" || dr.ResolvedTypes != 2 || len(dr.Failed) != 0 {
		t.Errorf("resolution = %+v", dr)
	}

	lines := readFakeLog(t, state)
	if n := len(with(lines, "no-serve")); n != 1 {
		t.Errorf("serve was tried %d times, want once: %v", n, lines)
	}
	if n := len(with(lines, "serve")) + len(with(lines, "request")); n != 0 {
		t.Errorf("a serve process answered: %v", lines)
	}
	_, oneShot := requestedClasses(lines)
	if want := []string{"com.example.lib.PageData", "com.example.lib.Wrapper"}; !reflect.DeepEqual(oneShot, want) {
		t.Errorf("one-shot explore calls for %v, want %v", oneShot, want)
	}
	if n := len(with(lines, "oneshot project-context")); n != 1 {
		t.Errorf("project-context was asked %d times, want once", n)
	}
}

// A serve that reads an explore and never answers must not hold the export: the
// request is ended at its deadline, the types stay unresolved, and nothing is
// asked again, of serve or of one-shot calls.
func TestExportWithAServeThatNeverAnswersExploreFinishes(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, projectWithPom(selectedKotlinProject))

	state := installFakeIndexer(t, false)
	t.Setenv(fakeIndexerServeHangEnv, "explore")
	// The version is asked of a process of its own, so a deadline needs room for
	// a process to start on a slow machine.
	setIndexerTimeouts(t, 10*time.Second, time.Minute)

	start := time.Now()
	got, c := exportThroughTheCLI(t, root)
	took := time.Since(start)

	if got, want := folderNames(got), []string{"FilesAlphaController", "FilesBetaController", "FilesGammaController"}; !reflect.DeepEqual(got, want) {
		t.Errorf("endpoints of folders %v, want %v: the export keeps its endpoints", got, want)
	}
	unresolved := c.Unresolved()
	for _, prefix := range []string{"Wrapper", "PageData", "PageQuery"} {
		found := false
		for name := range unresolved {
			found = found || strings.HasPrefix(name, prefix)
		}
		if !found {
			t.Errorf("%s is not among the unresolved types %v", prefix, unresolved)
		}
	}
	dr := c.DependencyResolution()
	if len(dr.Failed) != 1 || !strings.Contains(dr.Failed[0], "maven-indexer-cli explore did not finish within 10s") ||
		!strings.HasSuffix(dr.Failed[0], "; dependency types after it were not looked up") {
		t.Errorf("failed = %q, want one entry that says the lookup ran out of time and the types after it were not looked up", dr.Failed)
	}

	lines := readFakeLog(t, state)
	serves := with(lines, "serve")
	if len(serves) != 1 {
		t.Fatalf("serve was started %d times, want once: %v", len(serves), lines)
	}
	served, oneShot := requestedClasses(lines)
	if len(served) != 1 || len(oneShot) != 0 || len(with(lines, "oneshot get-class")) != 0 {
		t.Errorf("serve was asked for %v and one-shot calls for %v, want the first class asked of serve and nothing else", served, oneShot)
	}
	if processRunning(serves[0].pid) {
		t.Errorf("the serve process %d, which did not answer, is still running after the export", serves[0].pid)
	}
	if took > 2*time.Minute {
		t.Errorf("the export took %v", took)
	}
}
