package maven

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The session tests run the test binary itself as a fake `maven-indexer-cli
// serve`. TestHelperServe does nothing in a normal run; in a child started by
// newTestSession it plays the mode named by serveModeEnv:
//
//	echo      answers each request with what it received and its own pid;
//	          the first identifier of an explore request can ask for a
//	          misbehaviour (see runHelperServe)
//	payloads  answers from a JSON file of canned results, as a real index would
//	no-serve  prints what a CLI without serve prints, and exits with status 1
//	deaf      neither reads its input nor ends; it writes its pid to the file
//	          named by helperPidFileEnv, when there is one
//
// A request for the identifier hang (or for the project /hang) is read and never
// answered; spawn-child starts a child process that keeps running.
const (
	serveModeEnv      = "APILOT_SERVE_HELPER_MODE"
	helperDieAfterEnv = "APILOT_SERVE_HELPER_DIE_AFTER"
	helperPayloadsEnv = "APILOT_SERVE_HELPER_PAYLOADS"
	helperPidFileEnv  = "APILOT_SERVE_HELPER_PID_FILE"
)

// echoed is the result the echo mode answers with.
type echoed struct {
	Command string          `json:"command"`
	Args    json.RawMessage `json:"args"`
	Pid     int             `json:"pid"`
	Seq     int             `json:"seq"`
	Blob    string          `json:"blob,omitempty"`
}

// helperPayload is one canned answer of the payloads mode.
type helperPayload struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
	// Hang makes the process read the request and never answer it.
	Hang bool `json:"hang,omitempty"`
}

func TestHelperServe(t *testing.T) {
	mode := os.Getenv(serveModeEnv)
	if mode == "" {
		return
	}
	runHelperServe(mode)
	os.Exit(0)
}

func runHelperServe(mode string) {
	switch mode {
	case "no-serve":
		fmt.Fprintln(os.Stderr, "error: unknown command 'serve'")
		os.Exit(1)
	case "deaf":
		if path := os.Getenv(helperPidFileEnv); path != "" {
			os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())), 0o644)
		}
		time.Sleep(time.Hour)
		return
	}

	var payloads map[string]helperPayload
	if path := os.Getenv(helperPayloadsEnv); path != "" {
		data, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(data, &payloads)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "payloads:", err)
			os.Exit(2)
		}
	}
	dieAfter := -1
	if n, err := strconv.Atoi(os.Getenv(helperDieAfterEnv)); err == nil {
		dieAfter = n
	}

	in := bufio.NewReader(os.Stdin)
	out := bufio.NewWriter(os.Stdout)
	write := func(line string) {
		out.WriteString(line)
		out.WriteByte('\n')
		out.Flush()
	}
	for seq := 0; ; seq++ {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return // stdin ended: serve ends
		}
		if dieAfter >= 0 && seq >= dieAfter {
			fmt.Fprintln(os.Stderr, "serve crashed")
			os.Exit(1)
		}
		var req struct {
			ID      json.RawMessage `json:"id"`
			Command string          `json:"command"`
			Args    json.RawMessage `json:"args"`
		}
		if err := json.Unmarshal(line, &req); err != nil {
			write(`{"id":null,"error":"bad request"}`)
			continue
		}
		var args struct {
			Identifiers []string `json:"identifiers"`
			ProjectPath string   `json:"projectPath"`
		}
		json.Unmarshal(req.Args, &args)
		key := req.Command
		if len(args.Identifiers) > 0 {
			key = args.Identifiers[0]
		}

		if payloads != nil {
			payload, ok := payloads[key]
			switch {
			case !ok:
				write(fmt.Sprintf(`{"id":%s,"error":"no payload for %s"}`, req.ID, key))
			case payload.Hang:
				time.Sleep(time.Hour)
			case payload.Error != "":
				write(fmt.Sprintf(`{"id":%s,"error":%q}`, req.ID, payload.Error))
			default:
				write(fmt.Sprintf(`{"id":%s,"result":%s}`, req.ID, payload.Result))
			}
			continue
		}

		result := echoed{Command: req.Command, Args: req.Args, Pid: os.Getpid(), Seq: seq}
		switch {
		case strings.HasPrefix(key, "error:"):
			write(fmt.Sprintf(`{"id":%s,"error":%q}`, req.ID, strings.TrimPrefix(key, "error:")))
			continue
		case key == "garbage":
			write("this is not json")
			continue
		case key == "wrong-id":
			write(`{"id":99999,"result":{}}`)
			continue
		case key == "null-id":
			write(`{"id":null,"error":"unreadable"}`)
			continue
		case key == "no-result":
			write(fmt.Sprintf(`{"id":%s}`, req.ID))
			continue
		case key == "hang" || (req.Command == "project-context" && args.ProjectPath == "/hang"):
			time.Sleep(time.Hour)
		case key == "spawn-child":
			// Starts a child that outlives the request, as the build tool the
			// indexer runs does, and answers.
			if path := os.Getenv(helperPidFileEnv); path != "" {
				os.WriteFile(path, []byte(strconv.Itoa(os.Getpid())), 0o644)
				child := exec.Command(os.Args[0], "-test.run=^TestHelperServe$")
				child.Env = append(os.Environ(), serveModeEnv+"=deaf", helperPidFileEnv+"="+path+".child")
				child.Stdout, child.Stderr = os.Stdout, os.Stderr
				if child.Start() == nil {
					os.WriteFile(path+".child", []byte(strconv.Itoa(child.Process.Pid)), 0o644)
				}
			}
		case key == "big":
			result.Blob = strings.Repeat("x", 3<<19) // 1.5 MB
		case key == "chatty":
			for i := 0; i < 300; i++ {
				fmt.Fprintln(os.Stderr, "progress", strings.Repeat("=", 900))
			}
		}
		data, _ := json.Marshal(result)
		write(fmt.Sprintf(`{"id":%s,"result":%s}`, req.ID, data))
	}
}

// testSession is a ServeSession that starts the helper, and counts what the
// session did with it.
type testSession struct {
	*ServeSession
	seen      sync.Mutex
	starts    int
	fallbacks [][]string
	cmds      []*exec.Cmd
	// shim, when set, is run instead of the test binary: a .cmd file that runs it.
	shim string
}

func newTestSession(t *testing.T, mode string, env ...string) *testSession {
	t.Helper()
	ts := &testSession{}
	ts.ServeSession = &ServeSession{
		command: func() *exec.Cmd {
			ts.seen.Lock()
			defer ts.seen.Unlock()
			ts.starts++
			cmd := exec.Command(os.Args[0], "-test.run=^TestHelperServe$")
			if ts.shim != "" {
				cmd = exec.Command(ts.shim)
			}
			cmd.Env = append(append(os.Environ(), serveModeEnv+"="+mode), env...)
			ts.cmds = append(ts.cmds, cmd)
			return cmd
		},
		fallback: func(args ...string) ([]byte, error) {
			ts.seen.Lock()
			defer ts.seen.Unlock()
			ts.fallbacks = append(ts.fallbacks, args)
			return []byte(`{"fallback":true}`), nil
		},
	}
	t.Cleanup(ts.Close)
	return ts
}

func (ts *testSession) startCount() int {
	ts.seen.Lock()
	defer ts.seen.Unlock()
	return ts.starts
}

func (ts *testSession) fallbackCount() int {
	ts.seen.Lock()
	defer ts.seen.Unlock()
	return len(ts.fallbacks)
}

// within runs f and fails the test, instead of hanging it, when f takes longer
// than d. After d the helper processes are killed, which ends whatever read f
// is stuck in.
func (ts *testSession) within(t *testing.T, d time.Duration, f func()) {
	t.Helper()
	var expired atomic.Bool
	watchdog := time.AfterFunc(d, func() {
		expired.Store(true)
		ts.seen.Lock()
		defer ts.seen.Unlock()
		for _, cmd := range ts.cmds {
			if cmd.Process != nil {
				cmd.Process.Kill()
			}
		}
	})
	defer watchdog.Stop()
	f()
	if expired.Load() {
		t.Fatalf("still running after %v: the session hangs", d)
	}
}

func exploreCall(class string) []string {
	return []string{"--json", "explore", class, "--include", "source", "--max-lines", maxSourceLines, "--project-path", "/work/app"}
}

// ask runs an explore call that the helper must answer itself, not the fallback.
func (ts *testSession) ask(t *testing.T, class string) echoed {
	t.Helper()
	out, err := ts.Run(exploreCall(class)...)
	if err != nil {
		t.Fatalf("explore %s: %v", class, err)
	}
	var e echoed
	if err := json.Unmarshal(out, &e); err != nil {
		t.Fatalf("explore %s answered %q: %v", class, truncate(out), err)
	}
	if e.Pid == 0 {
		t.Fatalf("explore %s was answered by the fallback: %s", class, truncate(out))
	}
	return e
}

// askFallback runs an explore call that the fallback must answer.
func (ts *testSession) askFallback(t *testing.T, class string) {
	t.Helper()
	out, err := ts.Run(exploreCall(class)...)
	if err != nil || string(out) != `{"fallback":true}` {
		t.Fatalf("explore %s = %q, %v; want the fallback's answer", class, truncate(out), err)
	}
}

func truncate(b []byte) string {
	if len(b) > 200 {
		return string(b[:200]) + "..."
	}
	return string(b)
}

func TestServeRequest_Translation(t *testing.T) {
	tests := []struct {
		name string
		args []string
		cwd  string
		want string // the request line without its id; empty when the call is not served
	}{
		{
			name: "explore with a project path",
			args: []string{"--json", "explore", "com.example.Foo", "--include", "source", "--max-lines", "100000", "--project-path", "/work/app"},
			want: `{"command":"explore","args":{"identifiers":["com.example.Foo"],"include":["source"],"maxLines":100000,"projectPath":"/work/app"}}`,
		},
		{
			name: "explore without a project path asks about the working directory, as the one-shot command does",
			args: []string{"--json", "explore", "com.example.Foo", "--include", "source", "--max-lines", "100000"},
			cwd:  "/work/cwd",
			want: `{"command":"explore","args":{"identifiers":["com.example.Foo"],"include":["source"],"maxLines":100000,"projectPath":"/work/cwd"}}`,
		},
		{
			name: "an explicit project path wins over the working directory",
			args: []string{"--json", "explore", "com.example.Foo", "--include", "source", "--max-lines", "100000", "--project-path", "/work/app"},
			cwd:  "/work/cwd",
			want: `{"command":"explore","args":{"identifiers":["com.example.Foo"],"include":["source"],"maxLines":100000,"projectPath":"/work/app"}}`,
		},
		{
			name: "the line budget is carried",
			args: []string{"--json", "explore", "com.example.Foo", "--include", "source", "--max-lines", "250", "--project-path", "/work/app"},
			want: `{"command":"explore","args":{"identifiers":["com.example.Foo"],"include":["source"],"maxLines":250,"projectPath":"/work/app"}}`,
		},
		{
			name: "a Windows path and a class named with a dollar sign",
			args: []string{"--json", "explore", "com.example.Price$Value", "--include", "source", "--max-lines", "100000", "--project-path", `C:\work\app`},
			want: `{"command":"explore","args":{"identifiers":["com.example.Price$Value"],"include":["source"],"maxLines":100000,"projectPath":"C:\\work\\app"}}`,
		},
		{
			name: "a project path with spaces is one value",
			args: []string{"--json", "explore", "com.example.Foo", "--include", "source", "--max-lines", "100000", "--project-path", "/work/my app/kpay admin"},
			want: `{"command":"explore","args":{"identifiers":["com.example.Foo"],"include":["source"],"maxLines":100000,"projectPath":"/work/my app/kpay admin"}}`,
		},
		{
			name: "project-context",
			args: []string{"--json", "project-context", "/work/app"},
			want: `{"command":"project-context","args":{"projectPath":"/work/app"}}`,
		},
		{
			name: "project-context of a path with spaces",
			args: []string{"--json", "project-context", "/work/my app"},
			want: `{"command":"project-context","args":{"projectPath":"/work/my app"}}`,
		},
		{name: "version", args: []string{"--version"}},
		{name: "get-class", args: []string{"get-class", "com.example.Foo", "--json", "--type", "source"}},
		{name: "search-artifacts", args: []string{"search-artifacts", "foo", "--json", "--limit", "10"}},
		{name: "no arguments", args: nil},
		{name: "explore without --json", args: []string{"explore", "com.example.Foo", "--include", "source", "--max-lines", "100000", "--project-path", "/work/app"}},
		{name: "explore of other sections", args: []string{"--json", "explore", "com.example.Foo", "--include", "signatures", "--max-lines", "100000", "--project-path", "/work/app"}},
		{name: "explore of more sections", args: []string{"--json", "explore", "com.example.Foo", "--include", "source,callers", "--max-lines", "100000", "--project-path", "/work/app"}},
		{name: "explore with a line budget that is not a number", args: []string{"--json", "explore", "com.example.Foo", "--include", "source", "--max-lines", "many", "--project-path", "/work/app"}},
		{name: "explore with another option", args: []string{"--json", "explore", "com.example.Foo", "--include", "source", "--max-lines", "100000", "--coordinate", "g:a:1"}},
		{name: "explore of two identifiers", args: []string{"--json", "explore", "com.example.Foo", "com.example.Bar", "--include", "source", "--max-lines", "100000"}},
		{name: "explore with a project path flag and no value", args: []string{"--json", "explore", "com.example.Foo", "--include", "source", "--max-lines", "100000", "--project-path"}},
		{name: "explore without a project path or a working directory", args: []string{"--json", "explore", "com.example.Foo", "--include", "source", "--max-lines", "100000"}},
		{name: "project-context without a path", args: []string{"--json", "project-context"}},
		{name: "project-context of two paths", args: []string{"--json", "project-context", "/a", "/b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, ok := serveRequestFor(tt.args, tt.cwd)
			if ok != (tt.want != "") {
				t.Fatalf("served = %v for %q, want %v", ok, tt.args, tt.want != "")
			}
			if !ok {
				return
			}
			req.ID = 7
			got, err := json.Marshal(req)
			if err != nil {
				t.Fatal(err)
			}
			want := strings.Replace(tt.want, `{"command"`, `{"id":7,"command"`, 1)
			if string(got) != want {
				t.Errorf("request\n got %s\nwant %s", got, want)
			}
		})
	}
}

// The translation matches the arguments the resolver builds; if either side
// changes alone, the resolver silently falls back to one process per class.
func TestServeRequest_CoversWhatTheResolverAsks(t *testing.T) {
	var asked [][]string
	run := func(args ...string) ([]byte, error) {
		asked = append(asked, args)
		return []byte(`{"classes":[]}`), nil
	}

	for _, projectPath := range []string{"", "/work/app"} {
		asked = nil
		r := &MavenDependencyResolver{run: run, projectPath: projectPath}
		if _, err := r.explore("com.example.Foo"); err != nil {
			t.Fatal(err)
		}
		if len(asked) != 1 {
			t.Fatalf("explore ran the CLI %d times", len(asked))
		}
		req, ok := serveRequestFor(asked[0], "/work/cwd")
		if !ok || req.Command != "explore" {
			t.Fatalf("explore with project path %q asks %q, which is not served", projectPath, asked[0])
		}
		want := projectPath
		if want == "" {
			want = "/work/cwd"
		}
		got := req.Args.(exploreArgs)
		if !reflect.DeepEqual(got, exploreArgs{Identifiers: []string{"com.example.Foo"}, Include: []string{"source"}, MaxLines: 100000, ProjectPath: want}) {
			t.Errorf("explore with project path %q is asked as %+v", projectPath, got)
		}
	}

	asked = nil
	if _, err := queryProjectContext(run, "/work/app"); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 {
		t.Fatalf("project-context ran the CLI %d times", len(asked))
	}
	req, ok := serveRequestFor(asked[0], "")
	if !ok || req.Command != "project-context" || req.Args.(projectContextArgs).ProjectPath != "/work/app" {
		t.Errorf("project-context asks %q, which is not served as one: %+v", asked[0], req)
	}
}

func TestServeSession_ManyCallsGoThroughOneProcess(t *testing.T) {
	ts := newTestSession(t, "echo")
	var pid int
	ts.within(t, 30*time.Second, func() {
		for i, class := range []string{"com.example.A", "com.example.B", "com.example.C"} {
			e := ts.ask(t, class)
			if i == 0 {
				pid = e.Pid
			}
			if e.Pid != pid || e.Seq != i {
				t.Errorf("explore %s answered by process %d as its request %d; want process %d, request %d", class, e.Pid, e.Seq, pid, i)
			}
		}
		out, err := ts.Run("--json", "project-context", "/work/app")
		if err != nil {
			t.Fatal(err)
		}
		var e echoed
		if err := json.Unmarshal(out, &e); err != nil {
			t.Fatal(err)
		}
		if e.Command != "project-context" || e.Pid != pid || e.Seq != 3 {
			t.Errorf("project-context answered %+v, want the same process's request 3", e)
		}
		ts.ask(t, "com.example.D")
	})
	if n := ts.startCount(); n != 1 {
		t.Errorf("serve started %d times, want once", n)
	}
	if n := ts.fallbackCount(); n != 0 {
		t.Errorf("the fallback answered %d calls, want none", n)
	}
}

func TestServeSession_StartsOnTheFirstRequest(t *testing.T) {
	ts := newTestSession(t, "echo")
	if n := ts.startCount(); n != 0 {
		t.Fatalf("serve started %d times before any request", n)
	}
	ts.Close()
	if n := ts.startCount(); n != 0 {
		t.Errorf("closing a session that was never used started serve %d times", n)
	}
}

func TestServeSession_SendsTheRequestsTheCLIWouldHaveBeenGiven(t *testing.T) {
	ts := newTestSession(t, "echo")
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "explore with a project path",
			args: []string{"--json", "explore", "com.example.Foo", "--include", "source", "--max-lines", "100000", "--project-path", "/work/app"},
			want: `{"identifiers":["com.example.Foo"],"include":["source"],"maxLines":100000,"projectPath":"/work/app"}`,
		},
		{
			name: "explore without one",
			args: []string{"--json", "explore", "com.example.Foo", "--include", "source", "--max-lines", "100000"},
			want: mustJSON(t, map[string]any{"identifiers": []string{"com.example.Foo"}, "include": []string{"source"}, "maxLines": 100000, "projectPath": cwd}),
		},
		{
			name: "a smaller line budget",
			args: []string{"--json", "explore", "com.example.Foo", "--include", "source", "--max-lines", "250", "--project-path", "/work/app"},
			want: `{"identifiers":["com.example.Foo"],"include":["source"],"maxLines":250,"projectPath":"/work/app"}`,
		},
		{
			name: "project-context",
			args: []string{"--json", "project-context", "/work/app"},
			want: `{"projectPath":"/work/app"}`,
		},
	}
	ts.within(t, 30*time.Second, func() {
		for _, tt := range tests {
			out, err := ts.Run(tt.args...)
			if err != nil {
				t.Fatalf("%s: %v", tt.name, err)
			}
			var e echoed
			if err := json.Unmarshal(out, &e); err != nil || e.Pid == 0 {
				t.Fatalf("%s: answered %q, %v", tt.name, truncate(out), err)
			}
			var got, want any
			if err := json.Unmarshal(e.Args, &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tt.want), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: serve received %s, want %s", tt.name, e.Args, tt.want)
			}
		}
	})
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestServeSession_OtherCommandsGoToTheFallback(t *testing.T) {
	ts := newTestSession(t, "echo")
	calls := [][]string{
		{"--version"},
		{"get-class", "com.example.Foo", "--json", "--type", "source"},
		{"--json", "explore", "com.example.Foo", "--include", "signatures", "--max-lines", "100000", "--project-path", "/work/app"},
	}
	ts.within(t, 30*time.Second, func() {
		for _, args := range calls {
			out, err := ts.Run(args...)
			if err != nil || string(out) != `{"fallback":true}` {
				t.Errorf("%q = %q, %v; want the fallback's answer", args, truncate(out), err)
			}
		}
	})
	if !reflect.DeepEqual(ts.fallbacks, calls) {
		t.Errorf("fallback was given %q, want %q", ts.fallbacks, calls)
	}
	if n := ts.startCount(); n != 0 {
		t.Errorf("serve started %d times for calls it does not answer", n)
	}
}

// What the session returns parses to what the one-shot runner's answers do.
func TestServeSession_ParsedResultsEqualTheOneShotRunners(t *testing.T) {
	const (
		pageSource = `package com.example.lib;

import java.util.List;

public class Page<T> {
    private int page;
    private List<T> rows;
    public int getPage() { return page; }
}
`
		driftedSource = `package com.example.lib;

public class Drifted {
    private String name;
}
`
		fetchedSource = `package com.example.lib;

public class Fetched {
    private long id;
}
`
	)
	explorePayload := func(class, source string, unpinned bool) json.RawMessage {
		policy := "project-tree"
		if unpinned {
			policy = "cache-wide"
		}
		return json.RawMessage(mustJSON(t, map[string]any{
			"classes": []map[string]any{{"className": class, "artifact": "com.example:lib:1.0.0", "source": source, "language": "java"}},
			"_meta": map[string]any{
				"project":  map[string]any{"resolution": "project-pinned"},
				"resolved": map[string]any{class: map[string]any{"artifact": "com.example:lib:1.0.0", "policy": policy}},
			},
		}))
	}
	payloads := map[string]helperPayload{
		"com.example.lib.Page":    {Result: explorePayload("com.example.lib.Page", pageSource, false)},
		"com.example.lib.Drifted": {Result: explorePayload("com.example.lib.Drifted", driftedSource, true)},
		"com.example.lib.Missing": {Result: json.RawMessage(`{"classes":[]}`)},
		"com.example.lib.Fetched": {Error: "boom"},
		"project-context": {Result: json.RawMessage(
			`{"kind":"maven","tree":"resolved","declared":[{},{}],"resolved":{"coordinates":[{},{},{}]}}`)},
	}
	// The one-shot CLI prints indented JSON; get-class answers a Markdown fence.
	getClass := map[string]string{"com.example.lib.Fetched": "```java\n" + fetchedSource + "```\n"}
	oneShot := func(args ...string) ([]byte, error) {
		switch {
		case len(args) > 2 && args[1] == "explore":
			p, ok := payloads[args[2]]
			if !ok || p.Error != "" {
				return nil, fmt.Errorf("exit status 1: %s", p.Error)
			}
			var indented strings.Builder
			var v any
			json.Unmarshal(p.Result, &v)
			data, _ := json.MarshalIndent(v, "", "  ")
			indented.Write(data)
			return []byte(indented.String() + "\n"), nil
		case len(args) > 2 && args[1] == "project-context":
			data, _ := json.MarshalIndent(json.RawMessage(payloads["project-context"].Result), "", "  ")
			return data, nil
		case args[0] == "get-class":
			return json.Marshal(getClass[args[1]])
		}
		return nil, fmt.Errorf("unexpected call %q", args)
	}

	dir := t.TempDir()
	file := dir + string(os.PathSeparator) + "payloads.json"
	if err := os.WriteFile(file, []byte(mustJSON(t, payloads)), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := newTestSession(t, "payloads", helperPayloadsEnv+"="+file)
	ts.fallback = func(args ...string) ([]byte, error) {
		ts.seen.Lock()
		ts.fallbacks = append(ts.fallbacks, args)
		ts.seen.Unlock()
		return oneShot(args...)
	}

	viaOneShot, err := NewMavenDependencyResolver()
	if err != nil {
		t.Fatal(err)
	}
	defer viaOneShot.Close()
	viaOneShot.SetRunner(oneShot)
	viaOneShot.SetProjectPath("/work/app")
	viaSession, err := NewMavenDependencyResolver()
	if err != nil {
		t.Fatal(err)
	}
	defer viaSession.Close()
	viaSession.SetRunner(ts.Run)
	viaSession.SetProjectPath("/work/app")

	ts.within(t, 30*time.Second, func() {
		for _, class := range []string{"com.example.lib.Page", "com.example.lib.Drifted", "com.example.lib.Missing", "com.example.lib.Fetched", "com.example.lib.Page"} {
			want, got := viaOneShot.ResolveClass(class), viaSession.ResolveClass(class)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: through the session %+v, one-shot %+v", class, got, want)
			}
			if class != "com.example.lib.Missing" && got == nil {
				t.Errorf("%s was not resolved", class)
			}
		}
		if got, want := viaSession.ResolvedCount(), viaOneShot.ResolvedCount(); got != want {
			t.Errorf("resolved %d classes through the session, %d one-shot", got, want)
		}
		if got, want := viaSession.Unpinned(), viaOneShot.Unpinned(); !reflect.DeepEqual(got, want) || len(got) != 1 {
			t.Errorf("unpinned through the session %q, one-shot %q; want the same single class", got, want)
		}
		// The class the indexer failed on is read with get-class, and said so.
		failed := viaSession.Failed()
		if len(failed) != 1 || !strings.Contains(failed[0], "boom") || !strings.Contains(failed[0], "read with get-class instead") {
			t.Errorf("failed through the session: %q", failed)
		}

		wantCtx, err := loadProjectContext(oneShot, "/work/app")
		if err != nil {
			t.Fatal(err)
		}
		gotCtx, err := loadProjectContext(ts.Run, "/work/app")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(gotCtx, wantCtx) || gotCtx.Tree != "resolved" || gotCtx.Resolved != 3 {
			t.Errorf("project context through the session %+v, one-shot %+v", gotCtx, wantCtx)
		}
	})

	if n := ts.startCount(); n != 1 {
		t.Errorf("serve started %d times, want once", n)
	}
	// Only the get-class read of the failed class is not served.
	if len(ts.fallbacks) != 1 || ts.fallbacks[0][0] != "get-class" {
		t.Errorf("the fallback answered %q, want the one get-class call", ts.fallbacks)
	}
}

func TestServeSession_AnErrorAnswerIsAnErrorAndTheSessionGoesOn(t *testing.T) {
	ts := newTestSession(t, "echo")
	ts.within(t, 30*time.Second, func() {
		first := ts.ask(t, "com.example.A")

		_, err := ts.Run(exploreCall("error:index is locked")...)
		if err == nil || !strings.Contains(err.Error(), "index is locked") {
			t.Fatalf("error answer returned %v, want an error that says why", err)
		}

		second := ts.ask(t, "com.example.B")
		if second.Pid != first.Pid || second.Seq != first.Seq+2 {
			t.Errorf("after the error answer: process %d request %d; want process %d request %d", second.Pid, second.Seq, first.Pid, first.Seq+2)
		}
	})
	if n, f := ts.startCount(), ts.fallbackCount(); n != 1 || f != 0 {
		t.Errorf("serve started %d times, fallback answered %d calls; want 1 and 0", n, f)
	}
}

// An answer the session cannot trust ends it: the process is ended, this call
// and every later one is answered by the fallback, and serve is not started
// again.
func TestServeSession_AnAnswerItCannotTrustBreaksTheSession(t *testing.T) {
	for _, class := range []string{"garbage", "wrong-id", "null-id", "no-result"} {
		t.Run(class, func(t *testing.T) {
			ts := newTestSession(t, "echo")
			ts.within(t, 30*time.Second, func() {
				ts.ask(t, "com.example.A")
				proc := ts.proc

				ts.askFallback(t, class)
				ts.askFallback(t, "com.example.B")
				ts.askFallback(t, "com.example.C")

				select {
				case <-proc.exited:
				default:
					t.Error("the process was not ended")
				}
				if ts.broken == nil {
					t.Error("the session does not know it is broken")
				}
			})
			if n := ts.startCount(); n != 1 {
				t.Errorf("serve started %d times, want once", n)
			}
		})
	}
}

func TestServeSession_AProcessThatDiesIsReplacedByTheFallback(t *testing.T) {
	ts := newTestSession(t, "echo", helperDieAfterEnv+"=2")
	ts.within(t, 30*time.Second, func() {
		ts.ask(t, "com.example.A")
		ts.ask(t, "com.example.B")
		// The third request finds the process gone.
		ts.askFallback(t, "com.example.C")
		ts.askFallback(t, "com.example.D")
		ts.askFallback(t, "com.example.E")
	})
	if n := ts.startCount(); n != 1 {
		t.Errorf("serve started %d times, want once", n)
	}
	if n := ts.fallbackCount(); n != 3 {
		t.Errorf("the fallback answered %d calls, want 3", n)
	}
	if ts.broken == nil || !strings.Contains(ts.broken.Error(), "serve crashed") {
		t.Errorf("broken = %v, want the last line the process printed", ts.broken)
	}
}

func TestServeSession_ACLIWithoutServeIsAnsweredByTheFallback(t *testing.T) {
	ts := newTestSession(t, "no-serve")
	ts.within(t, 30*time.Second, func() {
		for _, class := range []string{"com.example.A", "com.example.B", "com.example.C", "com.example.D"} {
			ts.askFallback(t, class)
		}
		out, err := ts.Run("--json", "project-context", "/work/app")
		if err != nil || string(out) != `{"fallback":true}` {
			t.Errorf("project-context = %q, %v; want the fallback's answer", truncate(out), err)
		}
	})
	if n := ts.startCount(); n != 1 {
		t.Errorf("serve was started %d times, want one failed start", n)
	}
	if n := ts.fallbackCount(); n != 5 {
		t.Errorf("the fallback answered %d calls, want all 5", n)
	}
	if ts.broken == nil || !strings.Contains(ts.broken.Error(), "unknown command 'serve'") {
		t.Errorf("broken = %v, want what the CLI said", ts.broken)
	}
}

func TestServeSession_ACLIThatCannotBeStartedIsAnsweredByTheFallback(t *testing.T) {
	ts := newTestSession(t, "echo")
	ts.command = func() *exec.Cmd {
		ts.seen.Lock()
		ts.starts++
		ts.seen.Unlock()
		return exec.Command("apilot-no-such-indexer-cli")
	}
	ts.within(t, 30*time.Second, func() {
		ts.askFallback(t, "com.example.A")
		ts.askFallback(t, "com.example.B")
	})
	if n := ts.startCount(); n != 1 {
		t.Errorf("serve was started %d times, want one failed start", n)
	}
}

func TestServeSession_ReadsAnAnswerOfMoreThanAMegabyte(t *testing.T) {
	ts := newTestSession(t, "echo")
	ts.within(t, 30*time.Second, func() {
		first := ts.ask(t, "com.example.A")

		out, err := ts.Run(exploreCall("big")...)
		if err != nil {
			t.Fatal(err)
		}
		var big echoed
		if err := json.Unmarshal(out, &big); err != nil {
			t.Fatalf("an answer of %d bytes was cut: %v", len(out), err)
		}
		if len(big.Blob) != 3<<19 || len(out) <= 1<<20 {
			t.Errorf("answer of %d bytes holds %d of the %d bytes sent", len(out), len(big.Blob), 3<<19)
		}

		if after := ts.ask(t, "com.example.B"); after.Pid != first.Pid {
			t.Errorf("the next call went to process %d, want %d", after.Pid, first.Pid)
		}
	})
	if n := ts.fallbackCount(); n != 0 {
		t.Errorf("the fallback answered %d calls, want none", n)
	}
}

// A process that is chatty on stderr, as the indexer is while it works, must
// not stop answering because nobody reads its error output.
func TestServeSession_DoesNotStallOnStderr(t *testing.T) {
	ts := newTestSession(t, "echo")
	ts.within(t, 30*time.Second, func() {
		for i := 0; i < 3; i++ {
			ts.ask(t, "chatty")
		}
	})
	if n, f := ts.startCount(), ts.fallbackCount(); n != 1 || f != 0 {
		t.Errorf("serve started %d times, fallback answered %d calls; want 1 and 0", n, f)
	}
}

func TestServeSession_ConcurrentCallsGetTheirOwnAnswers(t *testing.T) {
	ts := newTestSession(t, "echo")
	const workers, calls = 8, 6
	ts.within(t, 60*time.Second, func() {
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < calls; i++ {
					class := fmt.Sprintf("com.example.W%dC%d", w, i)
					out, err := ts.Run(exploreCall(class)...)
					if err != nil {
						t.Errorf("%s: %v", class, err)
						return
					}
					var e echoed
					if err := json.Unmarshal(out, &e); err != nil || e.Pid == 0 || !strings.Contains(string(e.Args), `"`+class+`"`) {
						t.Errorf("%s was answered with %s", class, truncate(out))
					}
				}
			}()
		}
		wg.Wait()
	})
	if n, f := ts.startCount(), ts.fallbackCount(); n != 1 || f != 0 {
		t.Errorf("serve started %d times, fallback answered %d calls; want 1 and 0", n, f)
	}
}

func TestServeSession_CloseEndsAProcessByEndingItsInput(t *testing.T) {
	// With this long a grace period, Close returns early only because the
	// process ends when its input does.
	setCloseGrace(t, time.Minute)
	ts := newTestSession(t, "echo")
	ts.within(t, 30*time.Second, func() {
		ts.ask(t, "com.example.A")
		proc := ts.proc

		start := time.Now()
		ts.Close()
		if took := time.Since(start); took > 20*time.Second {
			t.Errorf("Close took %v", took)
		}
		select {
		case <-proc.exited:
		default:
			t.Error("the process is still running after Close")
		}
	})
}

func TestServeSession_CloseEndsAProcessThatIgnoresItsInput(t *testing.T) {
	setCloseGrace(t, 300*time.Millisecond)
	ts := newTestSession(t, "deaf")
	ts.within(t, 30*time.Second, func() {
		// A process that never answers cannot be asked; start it as a request would.
		proc, err := ts.startProcess()
		if err != nil {
			t.Fatal(err)
		}
		ts.proc = proc

		start := time.Now()
		ts.Close()
		if took := time.Since(start); took < 300*time.Millisecond {
			t.Errorf("Close took %v: the process was ended before its grace period", took)
		}
		select {
		case <-proc.exited:
		default:
			t.Error("the process is still running after Close")
		}
	})
}

func TestServeSession_AfterCloseTheFallbackAnswers(t *testing.T) {
	ts := newTestSession(t, "echo")
	ts.within(t, 30*time.Second, func() {
		ts.ask(t, "com.example.A")
		ts.Close()
		ts.Close() // closing twice is harmless
		ts.askFallback(t, "com.example.B")
	})
	if n := ts.startCount(); n != 1 {
		t.Errorf("serve started %d times, want once", n)
	}
}

func setCloseGrace(t *testing.T, d time.Duration) {
	t.Helper()
	orig := closeGrace
	closeGrace = d
	t.Cleanup(func() { closeGrace = orig })
}

func TestLastLineWriter(t *testing.T) {
	var w lastLineWriter
	w.Write([]byte("progress 1\nprogress 2\r\n\n  \nerror: unknown comm"))
	if got := w.Last(); got != "error: unknown comm" {
		t.Errorf("Last = %q, want the unfinished last line", got)
	}
	w.Write([]byte("and 'serve'\n\n"))
	if got := w.Last(); got != "error: unknown command 'serve'" {
		t.Errorf("Last = %q, want the last line that has text", got)
	}
	w.Write([]byte(strings.Repeat("x", 100000)))
	if got := w.Last(); len(got) > 10000 {
		t.Errorf("Last holds %d bytes of one line", len(got))
	}
}
