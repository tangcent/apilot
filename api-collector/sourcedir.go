package collector

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// InTestSources reports whether file lies in a test source set of a JVM module
// below root: a folder of src named test or testFixtures, or ending in Test
// (integrationTest, functionalTest, jvmTest, commonTest, ...), in a src that
// also holds a production source set, one named main or ending in Main
// (jvmMain, commonMain, ...). The production source set tells the test source
// set from a package path that happens to read src/test. The names are matched
// case sensitively.
//
// Only the part of file below root is read, and the src folder must be in it:
// the folder an export starts in is never a test source set of that export, so
// exporting src or src/test reads what it holds. The names come from the walk
// that found file, so they are the ones the disk has, whatever way root was
// spelled. A test source set that the build file configures elsewhere, such as
// the testSourceDirectory of a Maven build, is not recognized.
func InTestSources(root, file string) bool {
	segments, ok := segmentsBelow(root, file)
	if !ok || len(segments) == 0 {
		return false
	}
	return inTestSegments(root, segments[:len(segments)-1])
}

// segmentsBelow returns the names of the folders and the file of path below
// root, from the one in root down, or false when path is not below root.
func segmentsBelow(root, path string) ([]string, bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		absRoot, rootErr := filepath.Abs(root)
		absPath, pathErr := filepath.Abs(path)
		if rootErr != nil || pathErr != nil {
			return nil, false
		}
		if rel, err = filepath.Rel(absRoot, absPath); err != nil {
			return nil, false
		}
	}
	if rel == "." {
		return nil, true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, false
	}
	return strings.Split(filepath.ToSlash(rel), "/"), true
}

// inTestSegments reports whether the folders below root, given by their names
// from the top, include a test source set.
func inTestSegments(root string, folders []string) bool {
	for i := 1; i < len(folders); i++ {
		if folders[i-1] != "src" || !isTestSourceSetName(folders[i]) {
			continue
		}
		src := filepath.Join(append([]string{root}, folders[:i]...)...)
		if hasProductionSourceSet(src) {
			return true
		}
	}
	return false
}

func isTestSourceSetName(name string) bool {
	return name == "test" || name == "testFixtures" || strings.HasSuffix(name, "Test")
}

// hasProductionSourceSet reports whether the src folder holds a folder named main
// or ending in Main.
func hasProductionSourceSet(src string) bool {
	entries, err := os.ReadDir(src)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() && (entry.Name() == "main" || strings.HasSuffix(entry.Name(), "Main")) {
			return true
		}
	}
	return false
}

// TestEndpointFilter leaves the endpoints declared in test source sets out of
// the export of a whole directory, and counts them so the export can say so. A
// nil filter leaves nothing out.
type TestEndpointFilter struct {
	root      string
	endpoints int
	example   string
}

// LeaveOutTestEndpoints returns the filter of an export of the whole of
// SourceDir, which leaves out the endpoints declared in the test source sets
// below it (see InTestSources). It returns nil when the export leaves nothing
// out: it selects files, whatever directory they are in.
//
// Everything is parsed and resolved as for an export that leaves nothing out;
// the filter only decides which of the endpoints the collector found are
// exported.
func (c CollectContext) LeaveOutTestEndpoints() *TestEndpointFilter {
	if len(c.SelectedFiles()) > 0 {
		return nil
	}
	return &TestEndpointFilter{root: c.SourceDir}
}

// Leaves reports whether the endpoints of a controller declared in file, which
// are n, are left out, and counts them if they are. A controller read from no
// file, such as one of a dependency, is not left out.
func (f *TestEndpointFilter) Leaves(file string, n int) bool {
	if f == nil || file == "" || !InTestSources(f.root, file) {
		return false
	}
	if f.example == "" && n > 0 {
		if segments, ok := segmentsBelow(f.root, file); ok {
			f.example = strings.Join(segments, "/")
		} else {
			f.example = file
		}
	}
	f.endpoints += n
	return true
}

// Warnings returns the one warning that says how many endpoints were left out
// and where one of them was declared, or none when nothing was.
func (f *TestEndpointFilter) Warnings() []string {
	if f == nil || f.endpoints == 0 {
		return nil
	}
	noun := "endpoints"
	if f.endpoints == 1 {
		noun = "endpoint"
	}
	return []string{fmt.Sprintf(
		"left out %d %s declared in test sources, for example in %s; select a file there, or export the test source directory, to export them",
		f.endpoints, noun, f.example)}
}
