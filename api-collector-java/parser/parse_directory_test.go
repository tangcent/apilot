package parser

import (
	"bytes"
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

// newQuietParser returns a parser without a cache that logs errors only.
func newQuietParser(t *testing.T) *Parser {
	t.Helper()
	p, err := NewParser(ParserOptions{LogLevel: LogLevelError})
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}
	t.Cleanup(p.Close)
	return p
}

// parseOneByOne parses dir as ParseDirectory did before it parsed in
// parallel: every file of the walk in turn, with one parser.
func parseOneByOne(t *testing.T, dir string) []ParseResult {
	t.Helper()
	p := newQuietParser(t)
	files, err := findJavaFiles(dir)
	if err != nil {
		t.Fatalf("Failed to walk %s: %v", dir, err)
	}
	results := make([]ParseResult, 0, len(files))
	for _, file := range files {
		result, _ := p.ParseFile(file)
		results = append(results, *result)
	}
	return results
}

// assertSameResults fails when got differs from want, naming the first file
// where they part.
func assertSameResults(t *testing.T, got, want []ParseResult) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("Got %d results, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].FilePath != want[i].FilePath {
			t.Fatalf("Result %d is %s, want %s", i, got[i].FilePath, want[i].FilePath)
		}
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Fatalf("Result %d (%s) differs:\n got  %+v\n want %+v", i, want[i].FilePath, got[i], want[i])
		}
	}
}

// writeJavaFiles writes n controllers to dir and returns their paths in walk
// order. The first is much larger than the rest, so the worker that takes it
// finishes after the others: results gathered as workers finish put it last.
// Every ninth file holds a syntax error, which the grammar recovers from.
func writeJavaFiles(t *testing.T, dir string, n int) []string {
	t.Helper()
	for i := 0; i < n; i++ {
		var b strings.Builder
		fmt.Fprintf(&b, "package gen;\n\n@RestController\npublic class File%03d {\n", i)
		methods := 2
		if i == 0 {
			methods = 3000
		}
		for m := 0; m < methods; m++ {
			fmt.Fprintf(&b, "    @GetMapping(\"/f%d/m%d\")\n    public String m%d(@RequestParam String q) { return q; }\n", i, m, m)
		}
		if i%9 == 8 {
			b.WriteString("    public void broken( {\n")
		}
		b.WriteString("}\n")
		path := filepath.Join(dir, fmt.Sprintf("File%03d.java", i))
		if err := os.WriteFile(path, []byte(b.String()), 0644); err != nil {
			t.Fatalf("Failed to write %s: %v", path, err)
		}
	}
	files, err := findJavaFiles(dir)
	if err != nil {
		t.Fatalf("Failed to walk %s: %v", dir, err)
	}
	return files
}

// Parsing in parallel returns what parsing one file after another returns, in
// the order of the walk, whatever the number of workers. Each case runs more
// than once because the order in which workers finish changes between runs.
func TestParser_ParseDirectoryParallel_MatchesOneByOne(t *testing.T) {
	dir := "../testdata"
	want := parseOneByOne(t, dir)
	if len(want) == 0 {
		t.Fatalf("No Java files under %s", dir)
	}
	p := newQuietParser(t)
	for _, workers := range []int{2, 4, 8} {
		for run := 0; run < 3; run++ {
			got, err := p.ParseDirectoryParallel(dir, workers)
			if err != nil {
				t.Fatalf("ParseDirectoryParallel(%d): %v", workers, err)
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

// A large file that keeps one worker busy while the others parse the rest
// still comes back where the walk puts it, not when its worker finishes.
func TestParser_ParseDirectoryParallel_KeepsTheWalkOrder(t *testing.T) {
	dir := t.TempDir()
	writeJavaFiles(t, dir, 200)
	want := parseOneByOne(t, dir)

	p := newQuietParser(t)
	for run := 0; run < 3; run++ {
		got, err := p.ParseDirectoryParallel(dir, 4)
		if err != nil {
			t.Fatalf("ParseDirectoryParallel: %v", err)
		}
		assertSameResults(t, got, want)
	}
	one, err := p.ParseDirectoryParallel(dir, 1)
	if err != nil {
		t.Fatalf("ParseDirectoryParallel(1): %v", err)
	}
	assertSameResults(t, one, want)
	got, err := p.ParseDirectory(dir)
	if err != nil {
		t.Fatalf("ParseDirectory: %v", err)
	}
	assertSameResults(t, got, want)
}

// A file that cannot be read keeps its error at its own index, and the files
// around it are parsed as usual.
func TestParser_ParseDirectoryParallel_ReadErrorStaysAtItsFile(t *testing.T) {
	dir := t.TempDir()
	files := writeJavaFiles(t, dir, 40)
	unreadable := errors.New("unreadable")
	failing := map[string]bool{files[3]: true, files[17]: true}
	read := readFile
	readFile = func(path string) ([]byte, error) {
		if failing[path] {
			if path == files[3] {
				// Fails late, so that files after it finish first.
				time.Sleep(50 * time.Millisecond)
			}
			return nil, unreadable
		}
		return read(path)
	}
	t.Cleanup(func() { readFile = read })

	want := parseOneByOne(t, dir)
	p := newQuietParser(t)
	for _, workers := range []int{2, 4, 8} {
		got, err := p.ParseDirectoryParallel(dir, workers)
		if err != nil {
			t.Fatalf("ParseDirectoryParallel(%d): %v", workers, err)
		}
		assertSameResults(t, got, want)
		for i, r := range got {
			if failing[files[i]] {
				if !errors.Is(r.Error, unreadable) {
					t.Errorf("Result %d (%s): error %v, want the read error", i, r.FilePath, r.Error)
				}
				continue
			}
			if r.Error != nil || len(r.Classes) != 1 {
				t.Errorf("Result %d (%s): error %v and %d classes, want no error and 1 class",
					i, r.FilePath, r.Error, len(r.Classes))
			}
		}
	}
}

// The workers share the parser's cache and logger: a parallel parse caches
// every file once, and the next parse reads every file from the cache.
func TestParser_ParseDirectoryParallel_SharesTheCache(t *testing.T) {
	cacheDir := filepath.Join(t.TempDir(), "cache")
	p, err := NewParser(ParserOptions{CacheDir: cacheDir, LogLevel: LogLevelDebug})
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}
	defer p.Close()
	var logs bytes.Buffer
	p.logger.logger.SetOutput(&logs)

	dir := t.TempDir()
	files := writeJavaFiles(t, dir, 20)
	first, err := p.ParseDirectoryParallel(dir, 4)
	if err != nil {
		t.Fatalf("ParseDirectoryParallel: %v", err)
	}
	var entries int
	if walkErr := filepath.Walk(cacheDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && filepath.Ext(path) == ".json" {
			entries++
		}
		return err
	}); walkErr != nil {
		t.Fatalf("Failed to walk the cache: %v", walkErr)
	}
	if entries != len(files) {
		t.Errorf("Cache holds %d entries, want %d", entries, len(files))
	}

	logs.Reset()
	second, err := p.ParseDirectoryParallel(dir, 4)
	if err != nil {
		t.Fatalf("ParseDirectoryParallel: %v", err)
	}
	if hits := strings.Count(logs.String(), "Cache hit for:"); hits != len(files) {
		t.Errorf("Second parse hit the cache %d times, want %d", hits, len(files))
	}
	if len(second) != len(first) {
		t.Fatalf("Second parse returned %d results, want %d", len(second), len(first))
	}
	for i := range first {
		if second[i].FilePath != first[i].FilePath || len(second[i].Classes) != len(first[i].Classes) {
			t.Errorf("Result %d: second parse has %s with %d classes, first %s with %d",
				i, second[i].FilePath, len(second[i].Classes), first[i].FilePath, len(first[i].Classes))
		}
	}
}

func TestParser_ParseDirectoryParallel_EdgeCases(t *testing.T) {
	t.Run("one file", func(t *testing.T) {
		dir := t.TempDir()
		writeJavaFiles(t, dir, 1)
		got, err := newQuietParser(t).ParseDirectoryParallel(dir, 8)
		if err != nil {
			t.Fatalf("ParseDirectoryParallel: %v", err)
		}
		assertSameResults(t, got, parseOneByOne(t, dir))
	})
	t.Run("more workers than files", func(t *testing.T) {
		dir := t.TempDir()
		writeJavaFiles(t, dir, 3)
		got, err := newQuietParser(t).ParseDirectoryParallel(dir, 16)
		if err != nil {
			t.Fatalf("ParseDirectoryParallel: %v", err)
		}
		assertSameResults(t, got, parseOneByOne(t, dir))
	})
	t.Run("no workers asked for parses with one", func(t *testing.T) {
		dir := t.TempDir()
		writeJavaFiles(t, dir, 3)
		got, err := newQuietParser(t).ParseDirectoryParallel(dir, 0)
		if err != nil {
			t.Fatalf("ParseDirectoryParallel: %v", err)
		}
		assertSameResults(t, got, parseOneByOne(t, dir))
	})
	t.Run("empty directory", func(t *testing.T) {
		got, err := newQuietParser(t).ParseDirectoryParallel(t.TempDir(), 4)
		if err != nil {
			t.Fatalf("Expected empty directory to parse without error, got %v", err)
		}
		if got == nil || len(got) != 0 {
			t.Errorf("Expected an empty result, got %#v", got)
		}
	})
}

// A barrier in readFile proves two files are parsed at once: each read waits
// until the other has started. A serial parse deadlocks, so the test fails it
// with a timeout instead of hanging the suite.
func TestParser_ParseDirectory_OverlapsFiles(t *testing.T) {
	dir := t.TempDir()
	writeJavaFiles(t, dir, 2)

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

	p := newQuietParser(t)
	done := make(chan []ParseResult, 1)
	go func() {
		results, _ := p.ParseDirectory(dir)
		done <- results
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
	case results := <-done:
		if len(results) != 2 {
			t.Fatalf("got %d results, want 2", len(results))
		}
		for i, result := range results {
			if result.Error != nil {
				t.Fatalf("result %d: %v", i, result.Error)
			}
		}
	case <-time.After(30 * time.Second):
		t.Fatal("ParseDirectory did not finish")
	}
	if !overlapped {
		t.Fatal("ParseDirectory did not read two files at once")
	}
}
