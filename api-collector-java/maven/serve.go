package maven

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// closeGrace is how long Close waits for the serve process to end once its
// input is closed, before it ends it. A variable so that a test can shorten it.
var closeGrace = 5 * time.Second

// exitWait bounds how long a failed request waits for a process that is
// already ending to finish, so that the last thing it printed is known.
const exitWait = 2 * time.Second

// lateAnswerWait bounds how long a request waits, once its process has ended,
// for an answer the process wrote before it ended: a process it started may
// hold the output open, so that the read does not end with it.
const lateAnswerWait = time.Second

// errEnded is why a request failed whose process ended without answering it.
var errEnded = errors.New("the process ended without answering")

// ServeSession reaches the indexer through one long-running
// `maven-indexer-cli serve` process instead of one process per call.
//
// serve reads one JSON request per line from its input and writes one JSON line
// per request to its output, in order, until its input ends:
//
//	{"id": 1, "command": "explore", "args": {"identifiers": ["a.B"], "include": ["source"], ...}}
//	{"id": 1, "result": {...}}
//	{"id": 2, "error": "message"}
//
// The result is the payload the one-shot command prints with --json, so the
// parsers of the one-shot output read it unchanged.
//
// Run is a runner that sends the calls serve answers (explore and
// project-context, as the resolver and queryProjectContext ask for them) to the
// process, started with the first of them, and every other call to the
// fallback. The fallback also answers when serve cannot be relied on: a CLI
// older than serve ends at once with `unknown command 'serve'`, and a process
// may die or answer in a way that is not a protocol answer. The session is then
// broken for good: the process is ended, serve is not started again, and the
// calls are answered one process at a time, as they were before serve.
//
// A request is given the time a one-shot call of its command is (timeoutFor),
// sending it included. A request that is not answered in time breaks the
// session too, but is not asked of the fallback: the caller gets the timeout
// error that a one-shot call that did not finish gets, so that it treats a stuck
// indexer as it does then.
//
// A ServeSession is safe for concurrent use; calls are answered one at a time.
type ServeSession struct {
	// command builds the serve process. Tests replace it.
	command func() *exec.Cmd
	// fallback answers the calls serve does not.
	fallback runner

	mu     sync.Mutex
	proc   *serveProcess
	nextID int
	// broken is why serve is no longer used; closed is set by Close. Either
	// sends every call to the fallback.
	broken error
	closed bool
}

// NewServeSession returns a session over `maven-indexer-cli serve`. Nothing is
// started until the first request that serve answers.
func NewServeSession() *ServeSession {
	return &ServeSession{
		command:  func() *exec.Cmd { return exec.Command(cliName, "serve") },
		fallback: runCLI,
	}
}

// serveProcess is one running serve.
type serveProcess struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *os.File
	// answers reads whole lines: an answer carries the sources of a class, and
	// bufio.Scanner would stop at 64 KB.
	answers *bufio.Reader
	stderr  *lastLineWriter
	// exited is closed once the process has ended and been waited for.
	exited chan struct{}
}

func (s *ServeSession) startProcess() (*serveProcess, error) {
	cmd := s.command()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	// The answers are read from a pipe of this session's own, not from
	// cmd.StdoutPipe: Wait closes that one when the process ends, even with an
	// answer unread.
	read, write, err := os.Pipe()
	if err != nil {
		stdin.Close()
		return nil, err
	}
	stderr := &lastLineWriter{}
	cmd.Stdout = write
	cmd.Stderr = stderr
	// A grandchild that keeps the output open must not hold Wait for ever.
	cmd.WaitDelay = exitWait
	err = cmd.Start()
	write.Close()
	if err != nil {
		stdin.Close()
		read.Close()
		return nil, err
	}
	p := &serveProcess{
		cmd:     cmd,
		stdin:   stdin,
		stdout:  read,
		answers: bufio.NewReader(read),
		stderr:  stderr,
		exited:  make(chan struct{}),
	}
	go func() {
		cmd.Wait()
		close(p.exited)
	}()
	return p, nil
}

// Run answers a call of the indexer CLI. It is a runner.
func (s *ServeSession) Run(args ...string) ([]byte, error) {
	cwd, _ := os.Getwd()
	request, served := serveRequestFor(args, cwd)
	if !served {
		return s.fallback(args...)
	}

	s.mu.Lock()
	if s.broken != nil || s.closed {
		s.mu.Unlock()
		return s.fallback(args...)
	}
	result, err := s.ask(request, timeoutFor(args))
	var failure *serveFailure
	switch {
	case isTimeout(err):
		s.broken = err
		s.abandonProcess()
		s.mu.Unlock()
		return nil, err
	case errors.As(err, &failure):
		s.broken = failure
		s.endProcess()
		s.mu.Unlock()
		return s.fallback(args...)
	}
	s.mu.Unlock()
	return result, err
}

// serveFailure is a request that went wrong in the transport: serve did not
// start, ended, or did not answer as the protocol says. An answer that is an
// error is not one.
type serveFailure struct{ err error }

func (f *serveFailure) Error() string { return f.err.Error() }
func (f *serveFailure) Unwrap() error { return f.err }

func failure(format string, args ...any) error {
	return &serveFailure{fmt.Errorf(format, args...)}
}

// serveAnswer is one line serve writes.
type serveAnswer struct {
	ID     json.RawMessage `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *string         `json:"error"`
}

// ask sends one request and reads its answer, which is a timeout error when it
// has not come after timeout. The caller holds s.mu.
func (s *ServeSession) ask(request serveRequest, timeout time.Duration) ([]byte, error) {
	if s.proc == nil {
		p, err := s.startProcess()
		if err != nil {
			return nil, failure("%s serve: %w", cliName, err)
		}
		s.proc = p
	}
	p := s.proc

	s.nextID++
	request.ID = s.nextID
	line, err := json.Marshal(request)
	if err != nil {
		return nil, failure("%s serve: encoding the request: %w", cliName, err)
	}

	// Neither a write to the input nor a read of the output can be given a
	// deadline on every platform, so both are made apart from the wait, which
	// starts before the request is sent: a process that stops reading holds a
	// request larger than the pipe takes as surely as one that does not answer
	// holds the reply. The goroutine ends when the line is read, or, for a
	// process that is ended, when its input or output closes; the reply is
	// buffered so that it never waits for a reader that has gone.
	type reply struct {
		raw []byte
		err error
		// sent is false when the request could not be sent.
		sent bool
	}
	replies := make(chan reply, 1)
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	go func() {
		if _, err := p.stdin.Write(append(line, '\n')); err != nil {
			replies <- reply{err: err}
			return
		}
		raw, err := p.answers.ReadBytes('\n')
		replies <- reply{raw: raw, err: err, sent: true}
	}()
	var received reply
	select {
	case received = <-replies:
	case <-p.exited:
		// The process ended, and the read may not end with it.
		select {
		case received = <-replies:
		case <-time.After(lateAnswerWait):
			return nil, p.failure("waiting for an answer", errEnded)
		}
	case <-timer.C:
		return nil, &timeoutError{command: request.Command, timeout: timeout}
	}
	if !received.sent {
		return nil, p.failure("sending a request", received.err)
	}
	raw, err := received.raw, received.err
	if err != nil {
		// An end of output with a partial line is the process dying mid-answer.
		return nil, p.failure("reading an answer", err)
	}
	var answer serveAnswer
	if err := json.Unmarshal(raw, &answer); err != nil {
		return nil, failure("%s serve: an answer that is not JSON: %w", cliName, err)
	}
	if string(bytes.TrimSpace(answer.ID)) != strconv.Itoa(s.nextID) {
		return nil, failure("%s serve: an answer for request %s, expected %d", cliName, answer.ID, s.nextID)
	}
	if answer.Error != nil {
		// The request failed; the process is fine.
		return nil, errors.New(*answer.Error)
	}
	if len(answer.Result) == 0 {
		return nil, failure("%s serve: an answer with neither a result nor an error", cliName)
	}
	return answer.Result, nil
}

// failure describes a transport error on a process that may have ended: once
// it has, the last line it printed is the reason.
func (p *serveProcess) failure(doing string, err error) error {
	select {
	case <-p.exited:
	case <-time.After(exitWait):
	}
	reason := fmt.Errorf("%s serve: %s: %w", cliName, doing, err)
	select {
	case <-p.exited:
		if last := p.stderr.Last(); last != "" {
			reason = fmt.Errorf("%s serve ended (%s): %w", cliName, last, err)
		}
	default:
	}
	return &serveFailure{reason}
}

// endProcess ends the process, if one is running: it closes its input, which
// ends serve, and ends it by force when it has not ended after closeGrace. The
// caller holds s.mu.
func (s *ServeSession) endProcess() {
	p := s.proc
	if p == nil {
		return
	}
	s.proc = nil
	p.stdin.Close()
	timer := time.NewTimer(closeGrace)
	defer timer.Stop()
	select {
	case <-p.exited:
	case <-timer.C:
		p.endTree()
		<-p.exited
	}
	p.stdout.Close()
}

// endTree ends the process with what it started, unless it has been waited for
// already: its pid may name another process by then, whose tree ending it by
// that pid would end.
func (p *serveProcess) endTree() {
	select {
	case <-p.exited:
	default:
		endProcessTree(p.cmd.Process)
	}
}

// abandonProcess ends a process that does not answer, at once: closing its
// input would not end it, so there is no grace period to wait out. The caller
// holds s.mu.
func (s *ServeSession) abandonProcess() {
	p := s.proc
	if p == nil {
		return
	}
	s.proc = nil
	// A read that waits for an answer ends with the process, or, where a pipe
	// can be given a deadline, now; where it cannot, this does nothing. A write
	// that waits for the process to read its input ends with the process too.
	p.stdout.SetReadDeadline(time.Now())
	p.endTree()
	p.stdin.Close()
	<-p.exited
	p.stdout.Close()
}

// Close ends the serve process, if one was started. Calls after it are
// answered by the fallback.
func (s *ServeSession) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.endProcess()
}

// lastLineWriter keeps the last line of text written to it, which is where the
// indexer says why it failed.
type lastLineWriter struct {
	mu      sync.Mutex
	last    string
	partial []byte
}

// maxPartialLine caps what is kept of a line that has not ended.
const maxPartialLine = 4096

func (w *lastLineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, b := range p {
		switch {
		case b == '\n':
			if line := strings.TrimSpace(string(w.partial)); line != "" {
				w.last = line
			}
			w.partial = w.partial[:0]
		case len(w.partial) < maxPartialLine:
			w.partial = append(w.partial, b)
		}
	}
	return len(p), nil
}

// Last returns the last line that has text, the unfinished one included.
func (w *lastLineWriter) Last() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if line := strings.TrimSpace(string(w.partial)); line != "" {
		return line
	}
	return w.last
}

// serveRequest is one line sent to serve.
type serveRequest struct {
	ID      int    `json:"id"`
	Command string `json:"command"`
	Args    any    `json:"args"`
}

type exploreArgs struct {
	Identifiers []string `json:"identifiers"`
	Include     []string `json:"include"`
	MaxLines    int      `json:"maxLines"`
	ProjectPath string   `json:"projectPath"`
}

type projectContextArgs struct {
	ProjectPath string `json:"projectPath"`
}

// serveRequestFor turns the arguments of a one-shot call into the request that
// asks serve the same thing, and reports false for a call serve does not
// answer, which goes to the fallback. Only the two shapes this package builds
// are recognized, and anything else, an unknown option included, is left to the
// CLI itself:
//
//	--json explore <class> --include source --max-lines <n> [--project-path <dir>]
//	--json project-context <dir>
//
// The one-shot explore asks about the project in the working directory when it
// is given no --project-path, where serve would read no project at all, so the
// request names cwd then. serve runs in the same working directory.
func serveRequestFor(args []string, cwd string) (serveRequest, bool) {
	if len(args) < 3 || args[0] != "--json" {
		return serveRequest{}, false
	}
	switch args[1] {
	case "project-context":
		if len(args) != 3 || args[2] == "" {
			return serveRequest{}, false
		}
		return serveRequest{Command: "project-context", Args: projectContextArgs{ProjectPath: args[2]}}, true
	case "explore":
		if len(args) != 7 && len(args) != 9 {
			return serveRequest{}, false
		}
		if args[2] == "" || args[3] != "--include" || args[4] != "source" || args[5] != "--max-lines" {
			return serveRequest{}, false
		}
		maxLines, err := strconv.Atoi(args[6])
		if err != nil || maxLines <= 0 {
			return serveRequest{}, false
		}
		projectPath := cwd
		if len(args) == 9 {
			if args[7] != "--project-path" {
				return serveRequest{}, false
			}
			projectPath = args[8]
		}
		if projectPath == "" {
			return serveRequest{}, false
		}
		return serveRequest{Command: "explore", Args: exploreArgs{
			Identifiers: []string{args[2]},
			Include:     []string{args[4]},
			MaxLines:    maxLines,
			ProjectPath: projectPath,
		}}, true
	}
	return serveRequest{}, false
}
