package maven

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

// A request that serve does not answer in time is a timeout, as a call of the
// one-shot CLI that does not finish is. The process that holds it is ended and
// the session is broken, so every later call is answered one process at a time,
// with deadlines of their own. The request that ran out of time is not asked
// again: the caller has to see the timeout, or its breaker would never trip.

func TestServeSession_ARequestThatIsNeverAnsweredIsEndedAtItsDeadline(t *testing.T) {
	ts := newTestSession(t, "echo")
	ts.within(t, 120*time.Second, func() {
		// A process that is up, so that the deadline is about the request.
		ts.ask(t, "com.example.A")
		proc := ts.proc
		setTimeouts(t, time.Second, time.Hour)

		start := time.Now()
		out, err := ts.Run(exploreCall("hang")...)
		took := time.Since(start)

		if !isTimeout(err) {
			t.Fatalf("out %q, err %v; want a timeout", truncate(out), err)
		}
		if want := "maven-indexer-cli explore did not finish within 1s"; err.Error() != want {
			t.Errorf("err = %q, want the one a one-shot call gives: %q", err, want)
		}
		if took < time.Second || took > 30*time.Second {
			t.Errorf("the request took %v, want it to end at its deadline of 1s", took)
		}
		if n := ts.fallbackCount(); n != 0 {
			t.Errorf("the request that ran out of time was asked again of the fallback (%d calls)", n)
		}
		select {
		case <-proc.exited:
		default:
			t.Error("the process that does not answer is still running")
		}
		if ts.proc != nil || !isTimeout(ts.broken) {
			t.Errorf("proc = %v, broken = %v; want the process gone and the session broken by the timeout", ts.proc, ts.broken)
		}

		// From now on one process per call, with their own deadlines.
		ts.askFallback(t, "com.example.B")
		ts.askFallback(t, "com.example.C")
	})
	if n := ts.startCount(); n != 1 {
		t.Errorf("serve started %d times, want once", n)
	}
}

func TestServeSession_ProjectContextIsGivenTheLongerDeadline(t *testing.T) {
	ts := newTestSession(t, "echo")
	ts.within(t, 120*time.Second, func() {
		ts.ask(t, "com.example.A")
		setTimeouts(t, time.Second, 4*time.Second)

		start := time.Now()
		_, err := ts.Run("--json", "project-context", "/hang")
		took := time.Since(start)

		if want := "maven-indexer-cli project-context did not finish within 4s"; !isTimeout(err) || err.Error() != want {
			t.Fatalf("err = %v, want the timeout %q", err, want)
		}
		if took < 4*time.Second {
			t.Errorf("project-context took %v, want it given its 4s, not the 1s of the other calls", took)
		}
		if n := ts.fallbackCount(); n != 0 {
			t.Errorf("the project-context that ran out of time was asked again of the fallback (%d calls)", n)
		}
	})
}

// A request that is answered in time is unaffected, and so is the next one.
func TestServeSession_AnAnswerInTimeIsNotATimeout(t *testing.T) {
	ts := newTestSession(t, "echo")
	setTimeouts(t, time.Minute, time.Minute)
	ts.within(t, 60*time.Second, func() {
		first := ts.ask(t, "com.example.A")
		second := ts.ask(t, "com.example.B")
		if first.Pid != second.Pid {
			t.Errorf("the requests went to processes %d and %d", first.Pid, second.Pid)
		}
	})
	if n := ts.fallbackCount(); n != 0 {
		t.Errorf("the fallback answered %d calls", n)
	}
}

// On Windows maven-indexer-cli is a .cmd file that cmd.exe runs, node is below
// it, and the build tool the indexer runs below node. A request that is never
// answered takes the whole tree with it.
func TestServeSession_AnUnansweredRequestEndsTheWholeTreeBehindACmdShim(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the shim of the indexer CLI is a .cmd file on Windows only")
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	shim := filepath.Join(dir, "shim.cmd")
	script := fmt.Sprintf("@\"%s\" -test.run=TestHelperServe\r\n", os.Args[0])
	if err := os.WriteFile(shim, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}

	ts := newTestSession(t, "echo", helperPidFileEnv+"="+pidFile)
	ts.shim = shim
	ts.within(t, 120*time.Second, func() {
		// A process that is up and has a child, so that the tree is there when the
		// request runs out of time, however slow the machine.
		ts.ask(t, "spawn-child")
		setTimeouts(t, 3*time.Second, time.Hour)

		_, err := ts.Run(exploreCall("hang")...)
		if !isTimeout(err) {
			t.Fatalf("err = %v, want a timeout", err)
		}
		killLater(t, filepath.Dir(pidFile), "pid")
		killLater(t, filepath.Dir(pidFile), "pid.child")
		for _, name := range []string{"pid", "pid.child"} {
			pid := readPid(t, filepath.Dir(pidFile), name)
			if running(pid) {
				t.Errorf("process %d (%s), part of the tree of the serve that did not answer, is still running", pid, name)
			}
		}
	})
}

// The resolver treats the timeout of a serve request as it does a one-shot
// call's: the class is a failed lookup, and no other class is looked up, by
// serve or by the fallback.
func TestServeSession_AnExploreThatIsNeverAnsweredStopsTheLookups(t *testing.T) {
	r, ts, asked := payloadResolver(t, map[string]helperPayload{
		"com.example.lib.Early": classAnswer(t, "com.example.lib.Early", "java", "package com.example.lib;\n\npublic class Early {\n    private int id;\n}\n"),
		"com.example.lib.Stuck": {Hang: true},
	})
	ts.within(t, 120*time.Second, func() {
		if r.ResolveClass("com.example.lib.Early") == nil {
			t.Fatal("the class before the timeout was not read")
		}
		setTimeouts(t, time.Second, time.Hour)
		if r.ResolveClass("com.example.lib.Stuck") != nil {
			t.Fatal("a class whose request was never answered was resolved")
		}
		calls := len(*asked)

		for _, class := range []string{"com.example.lib.Later", "com.example.lib.Latest", "com.example.lib.Stuck"} {
			if r.ResolveClass(class) != nil {
				t.Errorf("%s was resolved after the indexer ran out of time", class)
			}
		}
		if len(*asked) != calls {
			t.Errorf("later lookups made %d calls, want none: %q", len(*asked)-calls, (*asked)[calls:])
		}
		if r.ResolveClass("com.example.lib.Early") == nil {
			t.Error("a cached class no longer answers")
		}
	})
	want := []string{"com.example.lib.Stuck: explore failed: maven-indexer-cli explore did not finish within 1s; dependency types after it were not looked up"}
	if got := r.Failed(); !reflect.DeepEqual(got, want) {
		t.Errorf("Failed = %q, want %q", got, want)
	}
	// payloadResolver fails the test when the fallback is asked; serve started once.
	if n := ts.startCount(); n != 1 {
		t.Errorf("serve started %d times, want once", n)
	}
}
