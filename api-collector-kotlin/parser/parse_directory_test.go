package parser

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func newTestParser(t *testing.T) *Parser {
	t.Helper()
	p, err := NewParser()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// parseOneByOne parses dir as ParseDirectory did before it parsed in
// parallel: every file in turn, with one parser, up to the first that fails.
func parseOneByOne(t *testing.T, dir string) ([]ParseResult, error) {
	t.Helper()
	p := newTestParser(t)
	files, err := findKotlinFiles(dir)
	if err != nil {
		t.Fatalf("walking %s: %v", dir, err)
	}
	results := make([]ParseResult, 0, len(files))
	for _, file := range files {
		result, err := p.ParseFile(file)
		if err != nil {
			return nil, err
		}
		results = append(results, *result)
	}
	return results, nil
}

// assertSameResults fails when got differs from want, naming the first file
// where they part.
func assertSameResults(t *testing.T, got, want []ParseResult) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d results, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].FilePath != want[i].FilePath {
			t.Fatalf("result %d is %s, want %s", i, got[i].FilePath, want[i].FilePath)
		}
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Fatalf("result %d (%s) differs:\n got  %+v\n want %+v", i, want[i].FilePath, got[i], want[i])
		}
	}
}

// writeKotlinFiles writes n files to dir and returns their paths in the order
// ParseDirectory reads them. The first is much larger than the rest, so the
// worker that takes it finishes after the others. Some files hold a member the
// grammar cannot read: a model is then read declaration by declaration, and a
// controller fails on its own.
func writeKotlinFiles(t *testing.T, dir string, n int) []string {
	t.Helper()
	for i := 0; i < n; i++ {
		var b strings.Builder
		b.WriteString("package gen\n\n")
		switch {
		case i%7 == 6:
			fmt.Fprintf(&b, "@RestController\nclass File%03d {\n    @GetMapping(\"/f%d\")\n    fun get(): String = )\n}\n", i, i)
		case i%5 == 4:
			fmt.Fprintf(&b, "class File%03d {\n    var kept: String? = null\n    var broken: String? = )\n}\n\nclass After%03d {\n    var c: String? = null\n}\n", i, i)
		default:
			functions := 2
			if i == 0 {
				functions = 3000
			}
			fmt.Fprintf(&b, "@RestController\nclass File%03d {\n", i)
			for m := 0; m < functions; m++ {
				fmt.Fprintf(&b, "    @GetMapping(\"/f%d/m%d\")\n    fun m%d(@RequestParam q: String): String = q\n\n", i, m, m)
			}
			b.WriteString("}\n")
		}
		path := filepath.Join(dir, fmt.Sprintf("File%03d.kt", i))
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files, err := findKotlinFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// Parsing in parallel returns what parsing one file after another returns, in
// the same order, whatever the number of workers. The fixtures include mixed
// Java and Kotlin trees and files the grammar cannot read as written. Each case
// runs more than once because the order in which workers finish changes
// between runs.
func TestParseDirectory_ParallelMatchesOneByOne(t *testing.T) {
	dir := "../testdata"
	want, wantErr := parseOneByOne(t, dir)
	if wantErr != nil {
		t.Fatalf("parsing %s one file at a time: %v", dir, wantErr)
	}
	p := newTestParser(t)
	for _, workers := range []int{2, 4, 8} {
		for run := 0; run < 3; run++ {
			got, err := p.parseDirectory(dir, workers)
			if err != nil {
				t.Fatalf("parseDirectory(%d): %v", workers, err)
			}
			assertSameResults(t, got, want)
		}
	}
	got, err := p.ParseDirectory(dir)
	if err != nil {
		t.Fatalf("ParseDirectory: %v", err)
	}
	assertSameResults(t, got, want)
}

// A file the grammar reports a syntax error for is parsed again, blanked or
// declaration by declaration, by the worker that took it, and reads as it does
// when the files are parsed one after another.
func TestParseDirectory_ParallelReadsDamagedFilesAlike(t *testing.T) {
	var warnings, failures int
	for _, dir := range []string{
		"../testdata/syntax-controller",
		"../testdata/syntax-controller-qualified",
		"../testdata/syntax-partial",
		"../testdata/syntax-recovery",
		"../testdata/syntax-string-mention",
	} {
		want, wantErr := parseOneByOne(t, dir)
		if wantErr != nil {
			t.Fatalf("parsing %s one file at a time: %v", dir, wantErr)
		}
		p := newTestParser(t)
		for _, workers := range []int{2, 8} {
			for run := 0; run < 3; run++ {
				got, err := p.parseDirectory(dir, workers)
				if err != nil {
					t.Fatalf("%s: parseDirectory(%d): %v", dir, workers, err)
				}
				assertSameResults(t, got, want)
			}
		}
		for _, r := range want {
			warnings += len(r.Warnings)
			if r.Error != nil {
				failures++
			}
		}
	}
	// The fixtures go through recovery: some files are read with a warning
	// and some controllers fail.
	if warnings == 0 || failures == 0 {
		t.Fatalf("got %d warnings and %d failed files, want both", warnings, failures)
	}
}

// A large file that keeps one worker busy while the others parse the rest
// still comes back where the sorted walk puts it, and damaged files read alike.
func TestParseDirectory_ParallelKeepsTheFileOrder(t *testing.T) {
	dir := t.TempDir()
	writeKotlinFiles(t, dir, 200)
	want, wantErr := parseOneByOne(t, dir)
	if wantErr != nil {
		t.Fatalf("parsing one file at a time: %v", wantErr)
	}

	p := newTestParser(t)
	for run := 0; run < 3; run++ {
		got, err := p.parseDirectory(dir, 4)
		if err != nil {
			t.Fatalf("parseDirectory(4): %v", err)
		}
		assertSameResults(t, got, want)
	}
	one, err := p.parseDirectory(dir, 1)
	if err != nil {
		t.Fatalf("parseDirectory(1): %v", err)
	}
	assertSameResults(t, one, want)
	got, err := p.ParseDirectory(dir)
	if err != nil {
		t.Fatalf("ParseDirectory: %v", err)
	}
	assertSameResults(t, got, want)
}

// When files fail to read, the error is the one of the first of them in file
// order, as when the files are parsed one after another, even when a later
// file fails first.
func TestParseDirectory_ParallelReturnsTheFirstErrorInFileOrder(t *testing.T) {
	dir := t.TempDir()
	files := writeKotlinFiles(t, dir, 30)
	first, later := files[4], files[20]
	unreadable := errors.New("unreadable")
	read := readFile
	readFile = func(path string) ([]byte, error) {
		switch path {
		case first:
			// Fails after the later file has.
			time.Sleep(50 * time.Millisecond)
			return nil, unreadable
		case later:
			return nil, unreadable
		}
		return read(path)
	}
	t.Cleanup(func() { readFile = read })

	_, want := parseOneByOne(t, dir)
	if want == nil || !strings.Contains(want.Error(), first) {
		t.Fatalf("parsing one file at a time: got error %v, want the one of %s", want, first)
	}
	p := newTestParser(t)
	for _, workers := range []int{2, 4, 8} {
		got, err := p.parseDirectory(dir, workers)
		if got != nil {
			t.Errorf("parseDirectory(%d) returned %d results with its error", workers, len(got))
		}
		if err == nil || err.Error() != want.Error() || !errors.Is(err, unreadable) {
			t.Errorf("parseDirectory(%d): got error %v, want %v", workers, err, want)
		}
	}
}

func TestParseDirectory_ParallelEdgeCases(t *testing.T) {
	t.Run("one file", func(t *testing.T) {
		dir := t.TempDir()
		writeKotlinFiles(t, dir, 1)
		want, _ := parseOneByOne(t, dir)
		got, err := newTestParser(t).parseDirectory(dir, 8)
		if err != nil {
			t.Fatal(err)
		}
		assertSameResults(t, got, want)
	})
	t.Run("more workers than files", func(t *testing.T) {
		dir := t.TempDir()
		writeKotlinFiles(t, dir, 3)
		want, _ := parseOneByOne(t, dir)
		got, err := newTestParser(t).parseDirectory(dir, 16)
		if err != nil {
			t.Fatal(err)
		}
		assertSameResults(t, got, want)
	})
	t.Run("empty directory", func(t *testing.T) {
		dir := t.TempDir()
		got, err := newTestParser(t).parseDirectory(dir, 4)
		var none *NoKotlinSourcesError
		if got != nil || !errors.As(err, &none) || none.Dir != dir {
			t.Fatalf("got %d results and error %v, want a NoKotlinSourcesError for %s", len(got), err, dir)
		}
	})
	t.Run("build directories stay skipped", func(t *testing.T) {
		dir := t.TempDir()
		for _, sub := range []string{"src", "build", "out", ".gradle"} {
			if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
				t.Fatal(err)
			}
			writeKotlinFiles(t, filepath.Join(dir, sub), 3)
		}
		got, err := newTestParser(t).parseDirectory(dir, 4)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 3 {
			t.Fatalf("got %d results, want the 3 files under src", len(got))
		}
		for _, r := range got {
			if filepath.Base(filepath.Dir(r.FilePath)) != "src" {
				t.Errorf("%s was parsed, want only the files under src", r.FilePath)
			}
		}
	})
}

// A barrier in readFile proves two files are parsed at once: each read waits
// until the other has started. A serial parse deadlocks, so the test fails it
// with a timeout instead of hanging the suite.
func TestParseDirectory_OverlapsFiles(t *testing.T) {
	dir := t.TempDir()
	writeKotlinFiles(t, dir, 2)

	read := readFile
	var arrived sync.WaitGroup
	arrived.Add(2)
	release := make(chan struct{})
	readFile = func(path string) ([]byte, error) {
		arrived.Done()
		select {
		case <-release:
		case <-time.After(30 * time.Second):
			return nil, errors.New("the second file was not read at the same time")
		}
		return read(path)
	}
	t.Cleanup(func() { readFile = read })

	p := newTestParser(t)
	type outcome struct {
		results []ParseResult
		err     error
	}
	done := make(chan outcome, 1)
	go func() {
		results, err := p.parseDirectory(dir, 2)
		done <- outcome{results, err}
	}()

	wait := make(chan struct{})
	go func() {
		arrived.Wait()
		close(wait)
	}()
	overlapped := true
	select {
	case <-wait:
		close(release)
	case <-time.After(3 * time.Second):
		overlapped = false
		close(release)
	}

	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("parseDirectory: %v", got.err)
		}
		if len(got.results) != 2 {
			t.Fatalf("got %d results, want 2", len(got.results))
		}
	case <-time.After(30 * time.Second):
		t.Fatal("parseDirectory did not finish")
	}
	if !overlapped {
		t.Fatal("parseDirectory did not read two files at once")
	}
}
