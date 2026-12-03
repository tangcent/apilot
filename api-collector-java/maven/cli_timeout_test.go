package maven

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// These tests run a fake maven-indexer-cli found on PATH: a .cmd file on
// Windows, as the real one is, a shell script elsewhere. The fake is this test
// binary run again; TestHelperCLI does nothing in a normal run, and in a child
// started through the shim it plays the mode named by helperModeEnv:
//
//	hang              never prints and never exits
//	answer-then-hang  prints an answer and keeps running
//	answer            prints an answer, writes progress to stderr, exits 0
//	fail              writes progress and an error to stderr, exits 1
//	tree              starts a grandchild that holds its output, then hangs
//	leave-grandchild  prints an answer, starts a grandchild that holds its
//	                  output, and exits 0
//	fail-leave-grandchild
//	                  starts a grandchild that holds its output, writes progress
//	                  and an error to stderr, and exits 1
//
// The pids of the processes it starts, and its own once it runs, are written to
// files in helperDirEnv; the modes that leave a grandchild write exited.pid as
// they exit.
const (
	helperModeEnv = "APILOT_FAKE_CLI_MODE"
	helperDirEnv  = "APILOT_FAKE_CLI_DIR"
	helperAnswer  = `{"answer":42}`
)

func TestHelperCLI(t *testing.T) {
	mode := os.Getenv(helperModeEnv)
	if mode == "" {
		return
	}
	runHelperCLI(mode)
	os.Exit(0)
}

func runHelperCLI(mode string) {
	dir := os.Getenv(helperDirEnv)
	writePid := func(name string, pid int) {
		os.WriteFile(filepath.Join(dir, name), []byte(strconv.Itoa(pid)), 0o644)
	}
	// startGrandchild runs the test binary once more, with the output of this
	// process, as a build tool started by the indexer would.
	startGrandchild := func() {
		child := exec.Command(os.Args[0], "-test.run=TestHelperCLI")
		child.Env = append(os.Environ(), helperModeEnv+"=hang")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			fmt.Fprintln(os.Stderr, "grandchild:", err)
			os.Exit(2)
		}
		writePid("grandchild.pid", child.Process.Pid)
	}

	writePid("started.pid", os.Getpid())
	switch mode {
	case "hang":
		time.Sleep(time.Hour)
	case "answer-then-hang":
		fmt.Println(helperAnswer)
		time.Sleep(time.Hour)
	case "answer":
		fmt.Fprintln(os.Stderr, "progress: reading the index")
		fmt.Println(helperAnswer)
		fmt.Fprintln(os.Stderr, "progress: done")
	case "fail":
		fmt.Fprintln(os.Stderr, "progress: reading the index")
		fmt.Fprintln(os.Stderr, "error: the index is locked")
		os.Exit(1)
	case "tree":
		writePid("child.pid", os.Getpid())
		startGrandchild()
		time.Sleep(time.Hour)
	case "leave-grandchild":
		fmt.Println(helperAnswer)
		startGrandchild()
		writePid("exited.pid", os.Getpid())
	case "fail-leave-grandchild":
		startGrandchild()
		fmt.Fprintln(os.Stderr, "progress: reading the index")
		fmt.Fprintln(os.Stderr, "error: the index is locked")
		writePid("exited.pid", os.Getpid())
		os.Exit(1)
	}
}

// installFakeCLI puts a fake maven-indexer-cli first on PATH, playing mode, and
// returns the directory its pid files go to.
func installFakeCLI(t *testing.T, mode string) string {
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
		script := fmt.Sprintf("@\"%s\" -test.run=TestHelperCLI -- %%*\r\n", exe)
		err = os.WriteFile(filepath.Join(bin, cliName+".cmd"), []byte(script), 0o644)
	} else {
		script := fmt.Sprintf("#!/bin/sh\nexec '%s' -test.run=TestHelperCLI -- \"$@\"\n", exe)
		err = os.WriteFile(filepath.Join(bin, cliName), []byte(script), 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(helperModeEnv, mode)
	t.Setenv(helperDirEnv, state)
	return state
}

func setTimeouts(t *testing.T, call, projectContext time.Duration) {
	t.Helper()
	origCall, origProjectContext := CallTimeout, ProjectContextTimeout
	CallTimeout, ProjectContextTimeout = call, projectContext
	t.Cleanup(func() { CallTimeout, ProjectContextTimeout = origCall, origProjectContext })
}

// readPid waits for a pid file of the fake and returns the pid in it.
func readPid(t *testing.T, state, name string) int {
	t.Helper()
	for i := 0; i < 1200; i++ {
		if data, err := os.ReadFile(filepath.Join(state, name)); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
				return pid
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the fake CLI never wrote %s", name)
	return 0
}

// running reports whether the process with this pid, which this test did not
// start itself, is still running; a process that is is ended.
func running(pid int) bool {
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

// killLater ends a process the test may leave behind.
func killLater(t *testing.T, state, name string) {
	t.Cleanup(func() {
		data, err := os.ReadFile(filepath.Join(state, name))
		if err != nil {
			return
		}
		if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
			if p, err := os.FindProcess(pid); err == nil {
				p.Kill()
			}
		}
	})
}

func TestTimeoutFor(t *testing.T) {
	setTimeouts(t, 2*time.Minute, 5*time.Minute)
	tests := []struct {
		args []string
		want time.Duration
	}{
		{[]string{"--json", "project-context", "/work/app"}, 5 * time.Minute},
		{[]string{"project-context", "/work/app"}, 5 * time.Minute},
		{[]string{"--json", "explore", "com.example.Foo", "--include", "source", "--max-lines", "100000", "--project-path", "/work/app"}, 2 * time.Minute},
		{[]string{"get-class", "com.example.Foo", "--json", "--type", "source"}, 2 * time.Minute},
		{[]string{"--version"}, 2 * time.Minute},
		// Only the command makes a call slow, not a name that reads like one.
		{[]string{"--json", "explore", "project-context"}, 2 * time.Minute},
		{nil, 2 * time.Minute},
	}
	for _, tt := range tests {
		if got := timeoutFor(tt.args); got != tt.want {
			t.Errorf("timeoutFor(%q) = %v, want %v", tt.args, got, tt.want)
		}
	}

	setTimeouts(t, time.Second, 3*time.Second)
	if got := timeoutFor([]string{"--json", "project-context", "/p"}); got != 3*time.Second {
		t.Errorf("the project-context timeout does not follow ProjectContextTimeout: %v", got)
	}
	if got := timeoutFor([]string{"--version"}); got != time.Second {
		t.Errorf("the timeout of other calls does not follow CallTimeout: %v", got)
	}
}

func TestRunCLI_AHungCLIIsEndedAtItsDeadline(t *testing.T) {
	installFakeCLI(t, "hang")
	setTimeouts(t, time.Second, time.Hour)

	start := time.Now()
	_, err := runCLI("--json", "explore", "com.example.Foo", "--include", "source")
	took := time.Since(start)

	if !isTimeout(err) {
		t.Fatalf("err = %v, want a timeout", err)
	}
	if want := "maven-indexer-cli explore did not finish within 1s"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
	// The call ends at its deadline, not when the CLI would have.
	if took < time.Second || took > 30*time.Second {
		t.Errorf("the call took %v, want it to end at its deadline of 1s", took)
	}
}

// A CLI that has printed its answer but does not exit is as stuck as one that
// printed nothing: runCLI cannot tell the answer is complete, and what a stuck
// call printed is not an answer the callers use. The output is returned with
// the error, as it is for a CLI that fails.
func TestRunCLI_ACLIThatPrintedItsAnswerAndKeepsRunningIsATimeout(t *testing.T) {
	state := installFakeCLI(t, "answer-then-hang")
	// Long enough for the fake to start on a slow machine and print.
	setTimeouts(t, 8*time.Second, time.Hour)

	out, err := runCLI("--json", "explore", "com.example.Foo")
	if !isTimeout(err) {
		t.Fatalf("err = %v, want a timeout: the answer is not a reason to wait for the exit", err)
	}
	if _, statErr := os.Stat(filepath.Join(state, "started.pid")); statErr != nil {
		t.Skip("the fake CLI had not started when the deadline passed: a machine too busy for this test")
	}
	if strings.TrimSpace(string(out)) != helperAnswer {
		t.Errorf("output = %q, want what the CLI printed before it was ended", out)
	}
}

func TestRunCLI_ProjectContextGetsTheLongerTimeout(t *testing.T) {
	installFakeCLI(t, "hang")
	setTimeouts(t, time.Second, 4*time.Second)

	start := time.Now()
	_, err := runCLI("--json", "explore", "com.example.Foo")
	explore := time.Since(start)
	if !isTimeout(err) || !strings.Contains(err.Error(), "within 1s") {
		t.Fatalf("explore: err = %v, want a timeout of 1s", err)
	}

	start = time.Now()
	_, err = runCLI("--json", "project-context", "/work/app")
	projectContext := time.Since(start)
	if !isTimeout(err) || err.Error() != "maven-indexer-cli project-context did not finish within 4s" {
		t.Fatalf("project-context: err = %v, want a timeout of 4s", err)
	}
	if projectContext < 4*time.Second || projectContext <= explore {
		t.Errorf("project-context took %v and explore %v: project-context must be given longer", projectContext, explore)
	}
}

func TestRunCLI_AFinishedCallIsReturnedAsItIs(t *testing.T) {
	installFakeCLI(t, "answer")

	out, err := runCLI("--json", "explore", "com.example.Foo")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(out)) != helperAnswer {
		t.Errorf("output = %q, want only what the CLI printed to its output", out)
	}
}

func TestRunCLI_AFailedCallCarriesTheLastLineOfStderr(t *testing.T) {
	installFakeCLI(t, "fail")

	_, err := runCLI("--json", "explore", "com.example.Foo")
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
		t.Fatalf("err = %v, want the CLI's exit status", err)
	}
	if isTimeout(err) {
		t.Error("a CLI that failed is not a timeout")
	}
	if !strings.HasSuffix(err.Error(), ": error: the index is locked") || strings.Contains(err.Error(), "progress") {
		t.Errorf("err = %q, want it to end with the last line of stderr", err)
	}
}

// A grandchild that holds the CLI's output, as a build tool the CLI started
// does, must not keep the call from returning once the CLI is ended. Where
// only the CLI is ended, as it is outside Windows, this is what the wait delay
// is for.
func TestRunCLI_AGrandchildHoldingTheOutputDoesNotHoldAHungCall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the whole tree is ended on Windows; see TestRunCLI_TheWholeTreeOfAHungCLIIsEnded")
	}
	state := installFakeCLI(t, "tree")
	killLater(t, state, "grandchild.pid")
	setTimeouts(t, time.Second, time.Hour)

	done := make(chan error, 1)
	go func() {
		_, err := runCLI("--json", "explore", "com.example.Foo")
		done <- err
	}()
	select {
	case err := <-done:
		if !isTimeout(err) {
			t.Errorf("err = %v, want a timeout", err)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("the call is still waiting for a grandchild that holds the output")
	}
}

// A CLI that exits normally and leaves a grandchild holding its output has
// finished: the call returns what it printed, without waiting for the
// grandchild.
func TestRunCLI_AFinishedCallIsNotHeldByAGrandchildThatKeepsTheOutput(t *testing.T) {
	state := installFakeCLI(t, "leave-grandchild")
	killLater(t, state, "grandchild.pid")
	origDelay := cliWaitDelay
	cliWaitDelay = 500 * time.Millisecond
	t.Cleanup(func() { cliWaitDelay = origDelay })

	type result struct {
		out []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := runCLI("--json", "explore", "com.example.Foo")
		done <- result{out, err}
	}()
	select {
	case res := <-done:
		if res.err != nil {
			t.Errorf("err = %v, want the finished call's answer", res.err)
		}
		if strings.TrimSpace(string(res.out)) != helperAnswer {
			t.Errorf("output = %q", res.out)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("the call is still waiting for a grandchild that holds the output")
	}
}

// passableDeadline is a context whose deadline passes when pass is called, so
// that a test can let it pass at a given point of a call instead of guessing
// how long the fake CLI takes to start.
type passableDeadline struct {
	context.Context
	done chan struct{}
}

func newPassableDeadline() *passableDeadline {
	return &passableDeadline{Context: context.Background(), done: make(chan struct{})}
}

func (c *passableDeadline) pass()                 { close(c.done) }
func (c *passableDeadline) Done() <-chan struct{} { return c.done }

func (c *passableDeadline) Err() error {
	select {
	case <-c.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

// A CLI that exits before its deadline has finished, even when a grandchild
// holds its output past the deadline: the call is answered by how the CLI
// exited. A CLI that failed keeps its exit status and the last line of stderr,
// so that the caller falls back as it does for any failed call, instead of
// taking the indexer for stuck.
func TestRunCLI_ACLIThatExitedBeforeItsDeadlineIsNotATimeout(t *testing.T) {
	for _, tt := range []struct {
		mode  string
		check func(t *testing.T, out []byte, err error)
	}{
		{"leave-grandchild", func(t *testing.T, out []byte, err error) {
			if err != nil || strings.TrimSpace(string(out)) != helperAnswer {
				t.Errorf("output %q, err %v; want the answer of the CLI that exited", out, err)
			}
		}},
		{"fail-leave-grandchild", func(t *testing.T, out []byte, err error) {
			var exitErr *exec.ExitError
			if isTimeout(err) || !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
				t.Fatalf("err = %v, want the CLI's exit status", err)
			}
			if !strings.HasSuffix(err.Error(), ": error: the index is locked") {
				t.Errorf("err = %q, want it to end with the last line of stderr", err)
			}
		}},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			state := installFakeCLI(t, tt.mode)
			killLater(t, state, "grandchild.pid")
			// Longer than the test waits before it lets the deadline pass, so the
			// call still waits for the output then.
			origDelay := cliWaitDelay
			cliWaitDelay = 5 * time.Second
			t.Cleanup(func() { cliWaitDelay = origDelay })

			deadline := newPassableDeadline()
			type result struct {
				out []byte
				err error
			}
			done := make(chan result, 1)
			go func() {
				out, err := runCLIContext(deadline, time.Hour, "--json", "explore", "com.example.Foo")
				done <- result{out, err}
			}()

			// The CLI has exited, its grandchild holds the output, and the call has
			// seen the exit by the time the deadline passes.
			readPid(t, state, "exited.pid")
			time.Sleep(time.Second)
			select {
			case res := <-done:
				t.Fatalf("the call returned before its deadline (output %q, err %v): nothing held the output", res.out, res.err)
			default:
			}
			deadline.pass()

			select {
			case res := <-done:
				tt.check(t, res.out, res.err)
			case <-time.After(60 * time.Second):
				t.Fatal("the call is still waiting for a grandchild that holds the output")
			}
		})
	}
}

// A CLI that exits on its own at the very instant of its deadline is still
// cancelled, and ending it then finds nothing to end. It finished, so its exit
// status is the answer, not a timeout. That instant cannot be timed from a
// test: the CLI hangs, and ending it reports what it reports for a CLI that
// has already exited.
func TestRunCLI_ACLIThatTheDeadlineFindsExitedIsNotATimeout(t *testing.T) {
	installFakeCLI(t, "hang")
	setTimeouts(t, time.Second, time.Hour)
	origEnd := endCLI
	endCLI = func(p *os.Process) error {
		endProcessTree(p)
		return os.ErrProcessDone
	}
	t.Cleanup(func() { endCLI = origEnd })

	_, err := runCLI("--json", "explore", "com.example.Foo")
	var exitErr *exec.ExitError
	if isTimeout(err) || !errors.As(err, &exitErr) {
		t.Errorf("err = %v, want the CLI's exit status: the deadline did not end it", err)
	}
}

// On Windows maven-indexer-cli is a .cmd file that cmd.exe runs, node is below
// it, and a build tool below node. Ending cmd.exe alone leaves the rest
// running, so a call that is ended takes the whole tree with it.
func TestRunCLI_TheWholeTreeOfAHungCLIIsEnded(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("outside Windows only the CLI itself is ended")
	}
	state := installFakeCLI(t, "tree")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := runCLIContext(ctx, time.Hour, "--json", "explore", "com.example.Foo")
		done <- err
	}()

	// Once both the process behind the shim and its child exist, end the call.
	child, grandchild := readPid(t, state, "child.pid"), readPid(t, state, "grandchild.pid")
	killLater(t, state, "grandchild.pid")
	killLater(t, state, "child.pid")
	cancel()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("the call did not return after it was ended")
	}
	for name, pid := range map[string]int{"the CLI": child, "its grandchild": grandchild} {
		if running(pid) {
			t.Errorf("%s (process %d) is still running after the call was ended", name, pid)
		}
	}
}

// The wait delay of a call starts only once Cancel has returned, so a taskkill
// that never returns would hold the call for ever. A taskkill that does not end
// the tree in its time is ended itself, and the process is ended alone, as it
// is when taskkill fails.
func TestEndProcessTree_ATaskkillThatDoesNotEndTheTreeFallsBackToTheProcess(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("taskkill is used on Windows only")
	}
	for _, tt := range []struct {
		name     string
		taskkill func(ctx context.Context, state string) *exec.Cmd
		// atLeast is how long ending the process takes at least.
		atLeast time.Duration
	}{
		{"a taskkill that never returns", func(ctx context.Context, state string) *exec.Cmd {
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=TestHelperCLI")
			cmd.Env = append(os.Environ(), helperModeEnv+"=hang", helperDirEnv+"="+state)
			return cmd
		}, time.Second},
		{"a taskkill that fails", func(ctx context.Context, state string) *exec.Cmd {
			return exec.CommandContext(ctx, "cmd", "/c", "exit 1")
		}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var taskkills []*exec.Cmd
			state := t.TempDir()
			origCommand, origTimeout := taskkillCommand, taskkillTimeout
			taskkillCommand = func(ctx context.Context, pid int) *exec.Cmd {
				cmd := tt.taskkill(ctx, state)
				taskkills = append(taskkills, cmd)
				return cmd
			}
			taskkillTimeout = time.Second
			t.Cleanup(func() { taskkillCommand, taskkillTimeout = origCommand, origTimeout })

			// The process to end: the test binary, playing a CLI that hangs.
			cli := exec.Command(os.Args[0], "-test.run=TestHelperCLI")
			cli.Env = append(os.Environ(), helperModeEnv+"=hang", helperDirEnv+"="+t.TempDir())
			if err := cli.Start(); err != nil {
				t.Fatal(err)
			}
			exited := make(chan struct{})
			go func() {
				cli.Wait()
				close(exited)
			}()
			t.Cleanup(func() {
				cli.Process.Kill()
				<-exited
			})

			start := time.Now()
			ended := make(chan error, 1)
			go func() { ended <- endProcessTree(cli.Process) }()
			select {
			case err := <-ended:
				if err != nil {
					t.Errorf("endProcessTree: %v", err)
				}
			case <-time.After(60 * time.Second):
				t.Fatal("endProcessTree is still waiting for taskkill")
			}
			if took := time.Since(start); took < tt.atLeast {
				t.Errorf("endProcessTree returned after %v, before taskkill was given its %v", took, tt.atLeast)
			}

			select {
			case <-exited:
			case <-time.After(30 * time.Second):
				t.Error("the process is still running")
			}
			if len(taskkills) != 1 || taskkills[0].ProcessState == nil {
				t.Errorf("taskkill was run %d times, or is still running", len(taskkills))
			}
		})
	}
}

func TestQueryProjectContext_ATimeoutIsReportedAsItIs(t *testing.T) {
	timeout := &timeoutError{command: "project-context", timeout: 5 * time.Minute}
	calls := 0
	run := func(args ...string) ([]byte, error) {
		calls++
		return nil, timeout
	}

	_, err := loadProjectContext(run, "/work/app")
	if err == nil || err.Error() != "maven-indexer-cli project-context did not finish within 5m0s" {
		t.Fatalf("err = %v, want the timeout alone: it already names the CLI and the command", err)
	}
	if !isTimeout(err) {
		t.Error("the error is no longer a timeout")
	}
	if calls != 1 {
		t.Errorf("the CLI was asked %d times, want once: a stuck call is not asked again", calls)
	}
}

func TestIsTimeout(t *testing.T) {
	timeout := &timeoutError{command: "explore", timeout: time.Minute}
	if !isTimeout(timeout) || !isTimeout(fmt.Errorf("explore failed: %w", timeout)) {
		t.Error("a timeout is not recognized, wrapped or not")
	}
	if isTimeout(nil) || isTimeout(errors.New("exit status 1")) || isTimeout(context.Canceled) {
		t.Error("an error that is no timeout is taken for one")
	}
}
