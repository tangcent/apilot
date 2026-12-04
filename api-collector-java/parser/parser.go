// Package parser provides Tree-sitter based Java source parsing.
package parser

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	tree_sitter "github.com/tree-sitter/go-tree-sitter"
	java "github.com/tree-sitter/tree-sitter-java/bindings/go"
)

const (
	// maxWalkDepth prevents stack overflow in deeply nested AST structures.
	maxWalkDepth = 1000
)

// Parser provides Java source parsing with caching, logging, and parallel support.
type Parser struct {
	parser *tree_sitter.Parser
	cache  *Cache
	logger *Logger
	mu     sync.Mutex // Protects parser access (tree-sitter is not thread-safe)
}

// ParserOptions configures parser behavior.
type ParserOptions struct {
	CacheDir string
	LogLevel LogLevel
}

// readFile reads a source file. A variable so that a test can have a file
// fail to read.
var readFile = os.ReadFile

// NewParser creates a new Java parser.
func NewParser(opts ParserOptions) (*Parser, error) {
	p, err := newJavaParser()
	if err != nil {
		return nil, err
	}

	cache, err := NewCache(opts.CacheDir)
	if err != nil {
		return nil, fmt.Errorf("failed to create cache: %w", err)
	}

	return &Parser{
		parser: p,
		cache:  cache,
		logger: NewLogger(opts.LogLevel),
	}, nil
}

// newJavaParser creates a tree-sitter parser for the Java grammar.
func newJavaParser() (*tree_sitter.Parser, error) {
	p := tree_sitter.NewParser()
	if err := p.SetLanguage(tree_sitter.NewLanguage(java.Language())); err != nil {
		p.Close()
		return nil, fmt.Errorf("failed to set language: %w", err)
	}
	return p, nil
}

// newWorker creates a parser for one worker of a parallel parse. It owns its
// tree-sitter parser, which is not safe for concurrent use, and shares p's
// cache and logger, which are.
func (p *Parser) newWorker() (*Parser, error) {
	tp, err := newJavaParser()
	if err != nil {
		return nil, err
	}
	return &Parser{parser: tp, cache: p.cache, logger: p.logger}, nil
}

// ParseFile parses a single Java file with caching.
func (p *Parser) ParseFile(path string) (*ParseResult, error) {
	p.logger.Debug("Parsing file: %s", path)

	source, err := readFile(path)
	if err != nil {
		return &ParseResult{FilePath: path, Error: fmt.Errorf("failed to read file: %w", err)}, err
	}

	if cached, found := p.cache.Get(path, source); found {
		p.logger.Debug("Cache hit for: %s", path)
		return cached, nil
	}

	p.logger.Debug("Cache miss for: %s", path)

	p.mu.Lock()
	tree := p.parser.Parse(source, nil)
	p.mu.Unlock()

	if tree == nil {
		err := fmt.Errorf("failed to parse file")
		return &ParseResult{FilePath: path, Error: err}, err
	}
	defer tree.Close()

	classes, err := extractAllClasses(tree, source)
	if err != nil {
		return &ParseResult{FilePath: path, Error: err}, err
	}
	for i := range classes {
		classes[i].FilePath = path
	}

	result := &ParseResult{FilePath: path, Classes: classes}

	if cacheErr := p.cache.Set(path, source, result); cacheErr != nil {
		p.logger.Warn("Failed to cache result for %s: %v", path, cacheErr)
	}

	p.logger.Info("Parsed %s: %d classes found", filepath.Base(path), len(classes))
	return result, nil
}

func (p *Parser) ParseSource(source []byte) ([]Class, error) {
	p.mu.Lock()
	tree := p.parser.Parse(source, nil)
	p.mu.Unlock()

	if tree == nil {
		return nil, fmt.Errorf("failed to parse source")
	}
	defer tree.Close()

	return extractAllClasses(tree, source)
}

// ParseDirectory parses all Java files in a directory, as many at a time as
// there are CPUs to run them. Every export parses the whole project, so this is
// a fixed cost of each run.
func (p *Parser) ParseDirectory(dir string) ([]ParseResult, error) {
	p.logger.Info("Parsing directory: %s", dir)

	javaFiles, err := findJavaFiles(dir)
	if err != nil {
		return nil, err
	}

	if len(javaFiles) == 0 {
		if ktErr := checkKotlinOnly(dir); ktErr != nil {
			return nil, ktErr
		}
	}

	p.logger.Info("Found %d Java files", len(javaFiles))

	return p.parseFiles(javaFiles, runtime.GOMAXPROCS(0)), nil
}

// ParseDirectoryParallel parses all Java files in a directory using a worker pool.
func (p *Parser) ParseDirectoryParallel(dir string, workers int) ([]ParseResult, error) {
	p.logger.Info("Parsing directory (parallel, workers=%d): %s", workers, dir)

	javaFiles, err := findJavaFiles(dir)
	if err != nil {
		return nil, err
	}

	if len(javaFiles) == 0 {
		if ktErr := checkKotlinOnly(dir); ktErr != nil {
			return nil, ktErr
		}
	}

	p.logger.Info("Found %d Java files", len(javaFiles))

	results := p.parseFiles(javaFiles, workers)

	p.logger.Info("Parsed %d files (%d with errors)", len(results), countErrors(results))
	return results, nil
}

// parseFiles parses files with up to workers parsers at a time and returns one
// result per file, in the order of files, whichever worker finishes first.
func (p *Parser) parseFiles(files []string, workers int) []ParseResult {
	results := make([]ParseResult, len(files))
	if workers > len(files) {
		workers = len(files)
	}
	if workers <= 1 {
		for i, file := range files {
			result, _ := p.ParseFile(file)
			results[i] = *result
		}
		return results
	}

	jobs := make(chan int, len(files))
	for i := range files {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			// p serves the first worker; every other worker has a parser of
			// its own.
			wp := p
			if w > 0 {
				var err error
				if wp, err = p.newWorker(); err != nil {
					// p loaded the same grammar, so this does not happen in
					// practice; the other workers take the files.
					p.logger.Warn("Worker %d: failed to create parser: %v", w, err)
					return
				}
				defer wp.Close()
			}
			for i := range jobs {
				result, _ := wp.ParseFile(files[i])
				results[i] = *result
			}
		}(w)
	}
	wg.Wait()
	return results
}

// Close releases parser resources.
func (p *Parser) Close() {
	if p.parser != nil {
		p.parser.Close()
	}
}

// findJavaFiles returns the .java files of the project under dir, in walk
// order.
func findJavaFiles(dir string) ([]string, error) {
	return findSourceFiles(dir, ".java")
}

// findSourceFiles returns the files with extension ext under dir, in walk
// order, leaving out the folders that hold no source of the project (see
// skipSourceDir). dir itself is always entered.
func findSourceFiles(dir, ext string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != dir && skipSourceDir(path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) == ext {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to walk directory: %w", err)
	}
	return files, nil
}

// skipSourceDir reports whether the folder at path, named name, holds no
// source of the project: version control and IDE folders, other tools'
// packages, the IDE's build output (the folders the Kotlin collector skips),
// and the build output of a module except its generated sources
// (target/generated-sources, build/generated, ...), which the build compiles
// with the project.
func skipSourceDir(path, name string) bool {
	switch name {
	case ".git", ".gradle", ".idea", ".kotlin", "out", "node_modules":
		return true
	}
	return isBuildOutput(filepath.Dir(path)) && !strings.HasPrefix(name, "generated")
}

// isBuildOutput reports whether dir is the build output of a module: a target
// folder next to a pom.xml, or a build folder next to a Gradle build script. A
// package that happens to be named target or build is not.
func isBuildOutput(dir string) bool {
	module := filepath.Dir(dir)
	switch filepath.Base(dir) {
	case "target":
		return isFile(filepath.Join(module, "pom.xml"))
	case "build":
		return isFile(filepath.Join(module, "build.gradle")) || isFile(filepath.Join(module, "build.gradle.kts"))
	}
	return false
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// KotlinOnlyError reports a directory that contains Kotlin sources but no
// Java sources. The Java grammar cannot parse Kotlin, so an empty result
// would silently look like a successful collection with zero endpoints.
type KotlinOnlyError struct {
	// Dir is the directory that was scanned.
	Dir string
	// KotlinFiles is the number of .kt files found under Dir.
	KotlinFiles int
}

func (e *KotlinOnlyError) Error() string {
	return fmt.Sprintf(
		"no Java sources found under %s: found %d Kotlin file(s) (.kt) but the java collector only parses Java",
		e.Dir, e.KotlinFiles)
}

// checkKotlinOnly returns a *KotlinOnlyError when the project under dir has
// .kt files, in the folders findJavaFiles walks. It is called when a directory
// scan produced no Java files so a Kotlin-only project fails loudly instead of
// returning an empty success.
func checkKotlinOnly(dir string) error {
	kt, err := findSourceFiles(dir, ".kt")
	if err != nil {
		return err
	}
	if len(kt) > 0 {
		return &KotlinOnlyError{Dir: dir, KotlinFiles: len(kt)}
	}
	return nil
}

// extractAllClasses extracts classes and interfaces from a parsed tree.
func extractAllClasses(tree *tree_sitter.Tree, source []byte) ([]Class, error) {
	var classes []Class
	var packageName string

	rootNode := tree.RootNode()
	imports := extractImports(rootNode, source)
	cursor := rootNode.Walk()
	defer cursor.Close()

	for i := uint(0); i < rootNode.ChildCount(); i++ {
		child := rootNode.Child(i)
		if child.Kind() == "package_declaration" {
			packageName = extractPackageName(child, source)
			break
		}
	}

	walkTreeWithDepth(cursor, source, func(node *tree_sitter.Node) {
		switch node.Kind() {
		case "class_declaration":
			class := extractClass(node, source)
			class.Package = packageName
			class.Outer = enclosingTypes(node, source)
			class.Local = isLocalType(node)
			class.Inner = isInnerClass(node)
			class.Imports = imports
			classes = append(classes, class)
		case "interface_declaration":
			iface := extractInterface(node, source)
			iface.Package = packageName
			iface.Outer = enclosingTypes(node, source)
			iface.Local = isLocalType(node)
			iface.Imports = imports
			classes = append(classes, iface)
		case "record_declaration":
			rec := extractRecord(node, source)
			rec.Package = packageName
			rec.Outer = enclosingTypes(node, source)
			rec.Local = isLocalType(node)
			rec.Imports = imports
			classes = append(classes, rec)
		case "enum_declaration":
			enum := extractEnum(node, source)
			enum.Package = packageName
			enum.Outer = enclosingTypes(node, source)
			enum.Local = isLocalType(node)
			enum.Imports = imports
			classes = append(classes, enum)
		case "annotation_type_declaration":
			ann := extractAnnotationType(node, source)
			ann.Package = packageName
			ann.Outer = enclosingTypes(node, source)
			ann.Local = isLocalType(node)
			ann.Imports = imports
			classes = append(classes, ann)
		}
	}, 0)

	return classes, nil
}

// countErrors counts parse results with errors.
func countErrors(results []ParseResult) int {
	count := 0
	for _, r := range results {
		if r.Error != nil {
			count++
		}
	}
	return count
}
