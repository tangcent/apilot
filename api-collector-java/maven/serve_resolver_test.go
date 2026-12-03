package maven

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tangcent/apilot/api-collector-java/parser"
)

// These tests resolve classes through a session whose serve process answers
// from canned results, to show that what the resolver builds from an answer
// does not depend on how the answer travelled.

// payloadResolver returns a resolver that reads classes through a session
// serving payloads, and the calls the session was given. A call serve does not
// answer fails the test.
func payloadResolver(t *testing.T, payloads map[string]helperPayload) (*MavenDependencyResolver, *testSession, *[][]string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "payloads.json")
	data, err := json.Marshal(payloads)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	ts := newTestSession(t, "payloads", helperPayloadsEnv+"="+file)
	ts.fallback = func(args ...string) ([]byte, error) {
		t.Errorf("the fallback was asked %q", args)
		return nil, fmt.Errorf("unexpected call")
	}
	var asked [][]string
	run := func(args ...string) ([]byte, error) {
		asked = append(asked, args)
		return ts.Run(args...)
	}

	r, err := NewMavenDependencyResolver()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	r.SetRunner(run)
	r.SetProjectPath("/work/app")
	return r, ts, &asked
}

func classAnswer(t *testing.T, class, language, source string) helperPayload {
	t.Helper()
	return helperPayload{Result: json.RawMessage(mustJSON(t, map[string]any{
		"classes": []map[string]any{{"className": class, "artifact": "com.example:lib:1.0.0", "source": source, "language": language}},
		"_meta":   map[string]any{"project": map[string]any{"resolution": "project-pinned"}},
	}))}
}

func TestServeSession_ANestedClassNeedsNoSecondRequest(t *testing.T) {
	const source = `package com.example.lib;

public class Outer {
    private String id;

    public static class Inner {
        private int count;
    }
}
`
	r, ts, asked := payloadResolver(t, map[string]helperPayload{
		"com.example.lib.Outer": classAnswer(t, "com.example.lib.Outer", "java", source),
	})
	ts.within(t, 30*time.Second, func() {
		if outer := r.ResolveClass("com.example.lib.Outer"); outer == nil || len(outer.Fields) != 1 {
			t.Fatalf("outer = %+v", outer)
		}
		inner := r.ResolveClass("com.example.lib.Outer.Inner")
		if inner == nil || len(inner.Fields) != 1 || inner.Fields[0].Name != "count" {
			t.Fatalf("inner = %+v", inner)
		}
	})
	if len(*asked) != 1 {
		t.Errorf("the session was asked %d times (%q), want the one request for Outer", len(*asked), *asked)
	}
}

func TestServeSession_ADecompiledSourceIsStillMarked(t *testing.T) {
	const decompiled = `/*
 * Decompiled with CFR 0.152.
 */
package com.example.lib;

public class Legacy {
    private String name;
}
`
	const sourced = `package com.example.lib;

public class Written {
    private String name;
}
`
	r, ts, _ := payloadResolver(t, map[string]helperPayload{
		"com.example.lib.Legacy":  classAnswer(t, "com.example.lib.Legacy", "java", decompiled),
		"com.example.lib.Written": classAnswer(t, "com.example.lib.Written", "java", sourced),
	})
	ts.within(t, 30*time.Second, func() {
		if legacy := r.ResolveClass("com.example.lib.Legacy"); legacy == nil || !legacy.Decompiled {
			t.Errorf("a decompiled source is not marked: %+v", legacy)
		}
		if written := r.ResolveClass("com.example.lib.Written"); written == nil || written.Decompiled {
			t.Errorf("a source that was written is marked decompiled: %+v", written)
		}
	})
}

func TestServeSession_AKotlinAnswerGoesToTheKotlinParser(t *testing.T) {
	var gotName, gotSource string
	RegisterSourceParser("kotlin", func(name string, source []byte) ([]parser.Class, error) {
		gotName, gotSource = name, string(source)
		return []parser.Class{{Name: "Wrapper", Package: "com.example.lib"}}, nil
	})
	t.Cleanup(func() { RegisterSourceParser("kotlin", nil) })

	kotlin := "package com.example.lib\n\n/** Response envelope. */\nclass Wrapper<T>(var data: T? = null)\n"
	r, ts, _ := payloadResolver(t, map[string]helperPayload{
		"com.example.lib.Wrapper": classAnswer(t, "com.example.lib.Wrapper", "kotlin", kotlin),
	})
	ts.within(t, 30*time.Second, func() {
		class := r.ResolveClass("com.example.lib.Wrapper")
		if class == nil || class.Name != "Wrapper" {
			t.Fatalf("class = %+v", class)
		}
	})
	// The source arrives as the indexer wrote it, line breaks and all.
	if gotName != "com.example.lib.Wrapper" || gotSource != kotlin {
		t.Errorf("the Kotlin parser got (%q, %q)", gotName, gotSource)
	}
}

// A project directory with spaces in it is one argument all the way to serve.
func TestServeSession_AProjectPathWithSpacesReachesServeWhole(t *testing.T) {
	ts := newTestSession(t, "echo")
	path := filepath.Join(t.TempDir(), "my app", "kpay admin")
	ts.within(t, 30*time.Second, func() {
		for _, args := range [][]string{
			{"--json", "explore", "com.example.Foo", "--include", "source", "--max-lines", maxSourceLines, "--project-path", path},
			{"--json", "project-context", path},
		} {
			out, err := ts.Run(args...)
			if err != nil {
				t.Fatal(err)
			}
			var e echoed
			if err := json.Unmarshal(out, &e); err != nil || e.Pid == 0 {
				t.Fatalf("%q answered %q, %v", args, truncate(out), err)
			}
			var got struct {
				ProjectPath string `json:"projectPath"`
			}
			if err := json.Unmarshal(e.Args, &got); err != nil || got.ProjectPath != path {
				t.Errorf("serve was given %s, want the project path %q", e.Args, path)
			}
		}
	})
}

// On Windows maven-indexer-cli is a .cmd file that cmd.exe runs, and the
// process that reads the requests is node, a child of cmd.exe. Ending cmd.exe
// alone leaves it running, so Close has to end the tree.
func TestServeSession_CloseEndsTheWholeTreeBehindACmdShim(t *testing.T) {
	if os.PathSeparator != '\\' {
		t.Skip("the shim of the indexer CLI is a .cmd file on Windows only")
	}
	setCloseGrace(t, 300*time.Millisecond)

	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	shim := filepath.Join(dir, "shim.cmd")
	script := fmt.Sprintf("@\"%s\" -test.run=TestHelperServe\r\n", os.Args[0])
	if err := os.WriteFile(shim, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}

	ts := newTestSession(t, "deaf", helperPidFileEnv+"="+pidFile)
	ts.shim = shim
	ts.within(t, 30*time.Second, func() {
		proc, err := ts.startProcess()
		if err != nil {
			t.Fatal(err)
		}
		ts.proc = proc

		// The grandchild writes its pid once it runs.
		var pid int
		for i := 0; i < 200 && pid == 0; i++ {
			if data, err := os.ReadFile(pidFile); err == nil {
				fmt.Sscan(strings.TrimSpace(string(data)), &pid)
			}
			if pid == 0 {
				time.Sleep(50 * time.Millisecond)
			}
		}
		if pid == 0 || pid == proc.cmd.Process.Pid {
			t.Fatalf("the process behind the shim did not report its own pid (%d, shim %d)", pid, proc.cmd.Process.Pid)
		}

		ts.Close()
		if running(pid) {
			t.Errorf("process %d, started by the shim, is still running after Close", pid)
		}
	})
}
