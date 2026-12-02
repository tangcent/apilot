package javacollector

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	collector "github.com/tangcent/apilot/api-collector"
	"github.com/tangcent/apilot/api-collector-java/maven"
)

// These tests set the dependencies of a project up with a fake
// maven-indexer-cli on PATH that never answers one of its commands: a .cmd file
// on Windows, as the real one is, a shell script elsewhere. The fake is this
// test binary run again; it logs each call, so a test can tell how many calls
// were made and which of them were ended.

const (
	hangingIndexerDirEnv  = "APILOT_FAKE_INDEXER_DIR"
	hangingIndexerHangEnv = "APILOT_FAKE_INDEXER_HANG"
)

// coldTree is the declared view the indexer answers a root that declares no
// dependency itself with, before it has resolved the tree.
const coldTree = `{"kind":"maven","tree":"declared","declared":[]}`

// setHangingIndexerTrees makes the fake answer its first project-context calls
// with trees, in turn, as the indexer answers a project whose tree is not
// resolved yet, or could not be. The calls after them go as the others do, and
// hang if project-context does.
func setHangingIndexerTrees(t *testing.T, state string, trees ...string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(state, "trees"), []byte(strings.Join(trees, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
}

// hangingIndexerTree returns the answer setHangingIndexerTrees gave the nth
// project-context call, if it gave one.
func hangingIndexerTree(dir string, n int) (string, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "trees"))
	if err != nil {
		return "", false
	}
	trees := strings.Split(string(data), "\n")
	if n < 1 || n > len(trees) {
		return "", false
	}
	return trees[n-1], true
}

const timeoutPageSource = `package com.example.lib;

public class Page {
    private int page;
}
`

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

func hangingIndexerLog(dir, command, identifier string) {
	f, err := os.OpenFile(filepath.Join(dir, "log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%d %s %s\n", os.Getpid(), command, identifier)
}

// hangingIndexerLogged returns how many calls of command the fake has logged.
func hangingIndexerLogged(dir, command string) int {
	data, _ := os.ReadFile(filepath.Join(dir, "log"))
	n := 0
	for _, line := range strings.Split(string(data), "\n") {
		if fields := strings.Fields(line); len(fields) > 1 && fields[1] == command {
			n++
		}
	}
	return n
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
	hangingIndexerLog(dir, command, identifier)
	if command == "project-context" {
		if tree, ok := hangingIndexerTree(dir, hangingIndexerLogged(dir, command)); ok {
			fmt.Println(tree)
			return 0
		}
	}
	if os.Getenv(hangingIndexerHangEnv) == command {
		time.Sleep(time.Hour)
	}

	switch command {
	case "version":
		fmt.Println("1.2.1")
	case "project-context":
		fmt.Println(`{"kind":"maven","tree":"resolved","declared":[{},{}],"resolved":{"coordinates":[{},{},{}]}}`)
	case "explore":
		classes := []map[string]string{}
		if identifier == "com.example.lib.Page" {
			classes = append(classes, map[string]string{"className": identifier, "artifact": "com.example:lib:1.0.0", "source": timeoutPageSource, "language": "java"})
		}
		data, _ := json.Marshal(map[string]any{"classes": classes})
		fmt.Println(string(data))
	default:
		fmt.Fprintln(os.Stderr, "error: unexpected call", strings.Join(args, " "))
		return 1
	}
	return 0
}

// installHangingIndexer puts a fake maven-indexer-cli first on PATH that never
// answers hang, and returns the directory of its log.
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

// hangingIndexerCalls returns the identifiers of the calls of one command the
// fake logged, and the pids that made them.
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

// processRunning reports whether a process that this test did not start is
// still running.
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

// useRealIndexerWithTimeouts leaves the CLI to the fake on PATH, except for the
// version, which is not what these tests are about, and shortens the timeouts.
func useRealIndexerWithTimeouts(t *testing.T, call, projectContext time.Duration) {
	t.Helper()
	origVersion, origCall, origProjectContext := mavenVersion, maven.CallTimeout, maven.ProjectContextTimeout
	mavenVersion = func() (string, error) { return "1.2.1", nil }
	maven.CallTimeout, maven.ProjectContextTimeout = call, projectContext
	t.Cleanup(func() {
		mavenVersion, maven.CallTimeout, maven.ProjectContextTimeout = origVersion, origCall, origProjectContext
	})
}

// A project-context that never answers is no reason to give the project up:
// it is reported as the tree being unreadable, as any failure of it is, and the
// classes are still looked up.
func TestSetupDependencies_AProjectContextThatNeverAnswersIsReportedAndClassesAreStillRead(t *testing.T) {
	dir := t.TempDir()
	writePom(t, dir, pomWithDeps)
	state := installHangingIndexer(t, "project-context")
	// Long enough for the fake to start and log the call on a slow machine.
	useRealIndexerWithTimeouts(t, time.Minute, 8*time.Second)

	deps := SetupDependencies(dir, false)
	defer deps.Close()

	dr := deps.Resolution()
	if dr.State != collector.DependencyResolutionActive {
		t.Fatalf("state = %q, want active: classes can still be read", dr.State)
	}
	want := "maven-indexer-cli could not read the project's dependency tree (maven-indexer-cli project-context did not finish within 8s): types may come from a version other than the one the project uses"
	if dr.Detail != want {
		t.Errorf("detail = %q\nwant     %q", dr.Detail, want)
	}

	if class := deps.Resolver().ResolveClass("com.example.lib.Page"); class == nil {
		t.Error("a class was not read after the project-context timed out")
	}
	if len(deps.Resolution().Failed) != 0 {
		t.Errorf("failed = %q: a slow project-context is not a failed lookup", deps.Resolution().Failed)
	}

	// Once: it is not asked again after it timed out. A machine so busy that
	// the fake had not started when its deadline passed logs nothing.
	asked, pids := hangingIndexerCalls(t, state, "project-context")
	if len(asked) > 1 {
		t.Errorf("project-context was asked %d times, want once", len(asked))
	}
	if explored, _ := hangingIndexerCalls(t, state, "explore"); len(explored) != 1 {
		t.Errorf("explore was asked %d times, want the one class", len(explored))
	}
	for _, pid := range pids {
		if processRunning(pid) {
			t.Errorf("the project-context that timed out (process %d) is still running", pid)
		}
	}
}

// A root that aggregates modules declares no dependency itself, so the first
// answer for it, given before the tree is resolved, lists none. When the call
// that reads the tree never answers, the root is not taken for a project
// without dependencies: the tree is reported as unreadable, and the classes of
// its modules are still looked up.
func TestSetupDependencies_AnAggregatorWhoseTreeIsNeverReadStillResolvesClasses(t *testing.T) {
	dir := t.TempDir()
	writePom(t, dir, pomAggregator)
	state := installHangingIndexer(t, "project-context")
	setHangingIndexerTrees(t, state, coldTree)
	// Long enough for the fake to start and answer the first call on a slow
	// machine.
	useRealIndexerWithTimeouts(t, time.Minute, 10*time.Second)

	deps := SetupDependencies(dir, false)
	defer deps.Close()

	// The cold answer, then the call that was ended. A machine so busy that the
	// first call ran out of time too never got to the second.
	asked, pids := hangingIndexerCalls(t, state, "project-context")
	if len(asked) < 2 {
		t.Skip("the first project-context did not answer in time: a machine too busy for this test")
	}
	if len(asked) > 2 {
		t.Errorf("project-context was asked %d times, want twice", len(asked))
	}

	dr := deps.Resolution()
	if dr.State != collector.DependencyResolutionActive {
		t.Fatalf("state = %q, want active: the modules have dependencies, only their tree is unknown", dr.State)
	}
	want := "maven-indexer-cli could not read the project's dependency tree (maven-indexer-cli project-context did not finish within 10s): types may come from a version other than the one the project uses"
	if dr.Detail != want {
		t.Errorf("detail = %q\nwant     %q", dr.Detail, want)
	}

	if class := deps.Resolver().ResolveClass("com.example.lib.Page"); class == nil {
		t.Error("a class was not read after the tree could not be read")
	}
	if len(deps.Resolution().Failed) != 0 {
		t.Errorf("failed = %q: a slow project-context is not a failed lookup", deps.Resolution().Failed)
	}
	if explored, _ := hangingIndexerCalls(t, state, "explore"); len(explored) != 1 {
		t.Errorf("explore was asked %d times, want the one class", len(explored))
	}
	// The first call exited with its answer; the second was ended.
	for _, pid := range pids[1:] {
		if processRunning(pid) {
			t.Errorf("the project-context that timed out (process %d) is still running", pid)
		}
	}
}

// An explore that never answers stops the lookups: the class is reported as
// failed, with the reason, and no other class is looked up.
func TestSetupDependencies_AnExploreThatNeverAnswersStopsTheLookups(t *testing.T) {
	dir := t.TempDir()
	writePom(t, dir, pomWithDeps)
	state := installHangingIndexer(t, "explore")
	// Long enough for the fake to start and log the call on a slow machine.
	useRealIndexerWithTimeouts(t, 8*time.Second, time.Minute)

	deps := SetupDependencies(dir, false)
	defer deps.Close()
	if dr := deps.Resolution(); dr.State != collector.DependencyResolutionActive || dr.Detail != "" {
		t.Fatalf("state = %q, detail %q: the tree was read", dr.State, dr.Detail)
	}

	for _, class := range []string{"com.example.lib.Page", "com.example.lib.Other", "com.example.lib.Third"} {
		if deps.Resolver().ResolveClass(class) != nil {
			t.Errorf("%s was resolved by an indexer that never answers", class)
		}
	}

	failed := deps.Resolution().Failed
	want := "com.example.lib.Page: explore failed: maven-indexer-cli explore did not finish within 8s; dependency types after it were not looked up"
	if len(failed) != 1 || failed[0] != want {
		t.Errorf("failed = %q, want one entry %q", failed, want)
	}
	// The first class only; a machine so busy that the fake had not started
	// when its deadline passed logs nothing.
	explored, pids := hangingIndexerCalls(t, state, "explore")
	if len(explored) > 1 {
		t.Errorf("explore was asked for %q, want the first class only", explored)
	}
	if got, _ := hangingIndexerCalls(t, state, "get-class"); len(got) != 0 {
		t.Errorf("get-class was asked for %q after the timeout", got)
	}
	for _, pid := range pids {
		if processRunning(pid) {
			t.Errorf("the explore that timed out (process %d) is still running", pid)
		}
	}
}
