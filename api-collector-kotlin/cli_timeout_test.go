package kotlincollector

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	collector "github.com/tangcent/apilot/api-collector"
	"github.com/tangcent/apilot/api-collector-java/maven"
)

// These tests export a whole project with a fake maven-indexer-cli on PATH
// that never answers one of its commands: a .cmd file on Windows, as the real
// one is, a shell script elsewhere. The fake is this test binary run again; it
// logs each call, so a test can tell how many calls were made.

const (
	hangingIndexerDirEnv  = "APILOT_FAKE_INDEXER_DIR"
	hangingIndexerHangEnv = "APILOT_FAKE_INDEXER_HANG"
)

// TestFakeIndexerForTimeouts does nothing in a normal run. Run again by the
// fake maven-indexer-cli, it plays the CLI, and exits.
func TestFakeIndexerForTimeouts(t *testing.T) {
	dir := os.Getenv(hangingIndexerDirEnv)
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
	os.Exit(runHangingIndexer(dir, args))
}

func runHangingIndexer(dir string, args []string) int {
	command, identifier := "", ""
	switch {
	case len(args) == 1 && args[0] == "--version":
		command = "version"
	case len(args) >= 3 && args[0] == "--json":
		command, identifier = args[1], args[2]
	case len(args) >= 2:
		command, identifier = args[0], args[1]
	}
	if f, err := os.OpenFile(filepath.Join(dir, "log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintf(f, "%d %s %s\n", os.Getpid(), command, identifier)
		f.Close()
	}
	if os.Getenv(hangingIndexerHangEnv) == command {
		time.Sleep(time.Hour)
	}

	switch command {
	case "version":
		fmt.Println("1.2.1")
	case "project-context":
		fmt.Println(`{"kind":"maven","tree":"resolved","declared":[{}],"resolved":{"coordinates":[{},{}]}}`)
	case "explore":
		var sources map[string]string
		if data, err := os.ReadFile(filepath.Join(dir, "sources.json")); err == nil {
			json.Unmarshal(data, &sources)
		}
		classes := []map[string]string{}
		if source, ok := sources[identifier]; ok {
			classes = append(classes, map[string]string{"className": identifier, "artifact": "com.example:lib:1.0.0", "source": source, "language": "kotlin"})
		}
		data, _ := json.Marshal(map[string]any{"classes": classes})
		fmt.Println(string(data))
	default:
		fmt.Fprintln(os.Stderr, "error: unexpected call", strings.Join(args, " "))
		return 1
	}
	return 0
}

// installHangingIndexer puts a fake maven-indexer-cli, which holds the sources
// of librarySources and never answers hang, first on PATH, and returns the
// directory of its log.
func installHangingIndexer(t *testing.T, hang string) string {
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
		script := fmt.Sprintf("@\"%s\" -test.run=TestFakeIndexerForTimeouts -- %%*\r\n", exe)
		err = os.WriteFile(filepath.Join(bin, "maven-indexer-cli.cmd"), []byte(script), 0o644)
	} else {
		script := fmt.Sprintf("#!/bin/sh\nexec '%s' -test.run=TestFakeIndexerForTimeouts -- \"$@\"\n", exe)
		err = os.WriteFile(filepath.Join(bin, "maven-indexer-cli"), []byte(script), 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(hangingIndexerDirEnv, state)
	t.Setenv(hangingIndexerHangEnv, hang)
	return state
}

func hangingIndexerCalls(t *testing.T, state, command string) (identifiers []string, pids []int) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(state, "log"))
	if err != nil {
		t.Fatalf("the fake maven-indexer-cli was never run: %v", err)
	}
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 || fields[1] != command {
			continue
		}
		pid, _ := strconv.Atoi(fields[0])
		pids = append(pids, pid)
		identifier := ""
		if len(fields) > 2 {
			identifier = fields[2]
		}
		identifiers = append(identifiers, identifier)
	}
	return identifiers, pids
}

func processRunning(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	if runtime.GOOS != "windows" {
		return p.Signal(syscall.Signal(0)) == nil
	}
	ended := make(chan struct{})
	go func() {
		p.Wait()
		close(ended)
	}()
	select {
	case <-ended:
		return false
	case <-time.After(2 * time.Second):
		p.Kill()
		return true
	}
}

func setIndexerTimeouts(t *testing.T, call, projectContext time.Duration) {
	t.Helper()
	origCall, origProjectContext := maven.CallTimeout, maven.ProjectContextTimeout
	maven.CallTimeout, maven.ProjectContextTimeout = call, projectContext
	t.Cleanup(func() { maven.CallTimeout, maven.ProjectContextTimeout = origCall, origProjectContext })
}

const timeoutLibraryPom = `<project><modelVersion>4.0.0</modelVersion>
<groupId>com.example</groupId><artifactId>app</artifactId><version>1.0.0</version>
<dependencies><dependency><groupId>com.example</groupId><artifactId>lib</artifactId><version>1.0.0</version></dependency></dependencies>
</project>`

func timeoutProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{"pom.xml": timeoutLibraryPom}
	for name, content := range selectedKotlinProject {
		files[name] = content
	}
	writeTree(t, root, files)
	return root
}

// An indexer whose explore never answers must not hold the export: the first
// lookup is ended at its deadline, the types stay unresolved, and the export
// goes on without asking again.
func TestExportWithAnIndexerThatNeverAnswersExploreFinishes(t *testing.T) {
	root := timeoutProject(t)
	state := installHangingIndexer(t, "explore")
	// The version is asked of the fake too, so a deadline needs room for a
	// process to start on a slow machine.
	setIndexerTimeouts(t, 10*time.Second, time.Minute)

	start := time.Now()
	c := New().(*KotlinCollector)
	endpoints, err := c.Collect(collector.CollectContext{SourceDir: root})
	took := time.Since(start)
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}

	if got, want := folderNames(endpoints), []string{"FilesAlphaController", "FilesBetaController", "FilesGammaController"}; !reflect.DeepEqual(got, want) {
		t.Errorf("endpoints of folders %v, want %v: the export keeps its endpoints", got, want)
	}
	// The three types of the library stay unresolved, as when no tree is read.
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
	if dr.State != collector.DependencyResolutionActive {
		t.Errorf("state = %q", dr.State)
	}
	if len(dr.Failed) != 1 || !strings.Contains(dr.Failed[0], "maven-indexer-cli explore did not finish within 10s") ||
		!strings.HasSuffix(dr.Failed[0], "; dependency types after it were not looked up") {
		t.Errorf("failed = %q, want one entry that says the lookup ran out of time and the types after it were not looked up", dr.Failed)
	}

	// One lookup ran out of time; the other types cost no call. Without the
	// stop each of the three would wait out its own deadline.
	// A machine so busy that the fake had not started when its deadline passed
	// logs nothing.
	explored, pids := hangingIndexerCalls(t, state, "explore")
	if len(explored) > 1 {
		t.Errorf("explore was asked for %q, want the first class only", explored)
	}
	if got, _ := hangingIndexerCalls(t, state, "get-class"); len(got) != 0 {
		t.Errorf("get-class was asked for %q after the timeout", got)
	}
	if took > 2*time.Minute {
		t.Errorf("the export took %v", took)
	}
	for _, pid := range pids {
		if processRunning(pid) {
			t.Errorf("the explore that timed out (process %d) is still running", pid)
		}
	}
}

// A project-context that never answers costs the pinning of versions, no more:
// the classes are read and the export is as it is with the tree known.
func TestExportWithAnIndexerThatNeverAnswersProjectContextFinishes(t *testing.T) {
	root := timeoutProject(t)
	want, _, _ := mustCollectSelected(t, root, collector.CollectContext{})

	state := installHangingIndexer(t, "project-context")
	// Long enough for the fake to start and log the call on a slow machine.
	setIndexerTimeouts(t, time.Minute, 8*time.Second)

	c := New().(*KotlinCollector)
	endpoints, err := c.Collect(collector.CollectContext{SourceDir: root})
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if !reflect.DeepEqual(endpoints, want) || len(want) != 3 {
		t.Errorf("endpoints %v, want the %v of an export that knows the tree", folderNames(endpoints), folderNames(want))
	}
	if unresolved := c.Unresolved(); len(unresolved) != 0 {
		t.Errorf("unresolved = %v: the classes are still read", unresolved)
	}

	dr := c.DependencyResolution()
	if dr.State != collector.DependencyResolutionActive || !strings.Contains(dr.Detail, "could not read the project's dependency tree (maven-indexer-cli project-context did not finish within 8s)") {
		t.Errorf("state = %q, detail %q", dr.State, dr.Detail)
	}
	if len(dr.Failed) != 0 {
		t.Errorf("failed = %q", dr.Failed)
	}
	asked, pids := hangingIndexerCalls(t, state, "project-context")
	if len(asked) > 1 {
		t.Errorf("project-context was asked %d times, want once", len(asked))
	}
	for _, pid := range pids {
		if processRunning(pid) {
			t.Errorf("the project-context that timed out (process %d) is still running", pid)
		}
	}
}
