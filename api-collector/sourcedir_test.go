package collector

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// makeTree creates the folders and the files (slash-separated, relative to the
// root) under a new temporary directory and returns it.
func makeTree(t *testing.T, dirs, files []string) string {
	t.Helper()
	root := t.TempDir()
	for _, dir := range dirs {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(dir)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range files {
		path := filepath.Join(root, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestInTestSources(t *testing.T) {
	tests := []struct {
		name string
		// dirs and files are created under the tree, slash-separated.
		dirs  []string
		files []string
		// root is the folder the export starts in, relative to the tree; empty for
		// the tree itself.
		root string
		// file is the one asked about, relative to the tree.
		file string
		want bool
	}{
		{name: "test beside main", dirs: []string{"src/main", "src/test"}, file: "src/test/java/com/example/AppTest.java", want: true},
		{name: "testFixtures beside main", dirs: []string{"src/main", "src/testFixtures"}, file: "src/testFixtures/java/Fixture.java", want: true},
		{name: "integrationTest beside main", dirs: []string{"src/main", "src/integrationTest"}, file: "src/integrationTest/java/Flow.java", want: true},
		{name: "functionalTest beside main", dirs: []string{"src/main", "src/functionalTest"}, file: "src/functionalTest/java/Flow.java", want: true},
		{name: "jvmTest beside jvmMain", dirs: []string{"src/jvmMain", "src/jvmTest"}, file: "src/jvmTest/kotlin/AppTest.kt", want: true},
		{name: "commonTest beside commonMain", dirs: []string{"src/commonMain", "src/commonTest"}, file: "src/commonTest/kotlin/AppTest.kt", want: true},
		{name: "test beside a source set ending in Main only", dirs: []string{"src/jvmMain", "src/test"}, file: "src/test/java/AppTest.java", want: true},
		{name: "a file right in the test source set", dirs: []string{"src/main", "src/test"}, file: "src/test/AppTest.java", want: true},
		{name: "test of a module below the root", dirs: []string{"api/src/main", "api/src/test"}, file: "api/src/test/java/ApiTest.java", want: true},
		{name: "a package named test inside a test source set", dirs: []string{"src/main", "src/test"}, file: "src/test/java/com/example/test/Helper.java", want: true},

		{name: "a file of the production sources", dirs: []string{"src/main", "src/test"}, file: "src/main/java/com/example/App.java", want: false},
		{name: "a file of a production source set ending in Main", dirs: []string{"src/jvmMain", "src/jvmTest"}, file: "src/jvmMain/kotlin/App.kt", want: false},
		{name: "test beside no production source set", dirs: []string{"src/test"}, file: "src/test/java/AppTest.java", want: false},
		{name: "test beside source sets that are not production ones", dirs: []string{"src/it", "src/test", "src/mainline"}, file: "src/test/java/AppTest.java", want: false},
		{name: "main is a file, not a source set", dirs: []string{"src/test"}, files: []string{"src/main"}, file: "src/test/java/AppTest.java", want: false},
		{name: "a package named test", dirs: []string{"src/main/java/com/example/test"}, file: "src/main/java/com/example/test/Helper.java", want: false},
		{name: "a package named testFixtures", dirs: []string{"src/main/java/com/example/testFixtures"}, file: "src/main/java/com/example/testFixtures/Fixture.java", want: false},
		{name: "a package named integrationTest", dirs: []string{"src/main/java/com/example/integrationTest"}, file: "src/main/java/com/example/integrationTest/Flow.java", want: false},
		{name: "a package path src/test", dirs: []string{"src/main/java/com/example/src/test"}, file: "src/main/java/com/example/src/test/Probe.java", want: false},
		{name: "test below a folder not named src", dirs: []string{"source/main", "source/test"}, file: "source/test/java/AppTest.java", want: false},
		{name: "tests", dirs: []string{"src/main", "src/tests"}, file: "src/tests/java/AppTests.java", want: false},
		{name: "integrationtest in lower case", dirs: []string{"src/main", "src/integrationtest"}, file: "src/integrationtest/java/Flow.java", want: false},
		{name: "TEST in upper case", dirs: []string{"src/main", "src/TEST"}, file: "src/TEST/java/AppTest.java", want: false},
		{name: "testing", dirs: []string{"src/main", "src/testing"}, file: "src/testing/java/Testing.java", want: false},
		{name: "a file right in the root", dirs: []string{"src/main", "src/test"}, file: "App.java", want: false},

		{name: "the root is src", dirs: []string{"src/main", "src/test"}, root: "src", file: "src/test/java/AppTest.java", want: false},
		{name: "the root is src/test", dirs: []string{"src/main", "src/test"}, root: "src/test", file: "src/test/java/AppTest.java", want: false},
		{name: "the root is src/test/java", dirs: []string{"src/main", "src/test"}, root: "src/test/java", file: "src/test/java/AppTest.java", want: false},
		{name: "a test source set of a module below a root named src", dirs: []string{"src/api/src/main", "src/api/src/test"}, root: "src", file: "src/api/src/test/java/ApiTest.java", want: true},
		{name: "a file outside the root", dirs: []string{"src/main", "src/test", "other"}, root: "other", file: "src/test/java/AppTest.java", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tree := makeTree(t, tt.dirs, tt.files)
			root := filepath.Join(tree, filepath.FromSlash(tt.root))
			file := filepath.Join(tree, filepath.FromSlash(tt.file))

			if got := InTestSources(root, file); got != tt.want {
				t.Errorf("InTestSources(%q, %q) = %v, want %v", root, file, got, tt.want)
			}
		})
	}
}

func TestLeaveOutTestEndpoints(t *testing.T) {
	tree := makeTree(t, []string{"src/main/java", "src/test/java", "src/testFixtures/java"}, nil)
	file := func(name string) string { return filepath.Join(tree, filepath.FromSlash(name)) }

	t.Run("an export of the whole directory leaves test endpoints out", func(t *testing.T) {
		filter := CollectContext{SourceDir: tree}.LeaveOutTestEndpoints()
		if filter == nil {
			t.Fatal("the filter of an export of a directory should not be nil")
		}
		if filter.Leaves(file("src/main/java/App.java"), 2) {
			t.Error("an endpoint of the production sources is not left out")
		}
		if filter.Leaves("", 2) {
			t.Error("a controller read from no file is not left out")
		}
		if warnings := filter.Warnings(); len(warnings) != 0 {
			t.Errorf("nothing was left out yet, got %q", warnings)
		}

		if !filter.Leaves(file("src/test/java/com/example/AppTest.java"), 0) {
			t.Error("a controller of the tests is left out")
		}
		if warnings := filter.Warnings(); len(warnings) != 0 {
			t.Errorf("a controller with no endpoint is left out without a word, got %q", warnings)
		}
		if !filter.Leaves(file("src/test/java/com/example/PingController.java"), 1) ||
			!filter.Leaves(file("src/testFixtures/java/com/example/Fixture.java"), 2) {
			t.Error("the controllers of the tests are left out")
		}
		warnings := filter.Warnings()
		if len(warnings) != 1 {
			t.Fatalf("want one warning, got %q", warnings)
		}
		const want = "left out 3 endpoints declared in test sources, for example in src/test/java/com/example/PingController.java; " +
			"select a file there, or export the test source directory, to export them"
		if warnings[0] != want {
			t.Errorf("warning = %q, want %q", warnings[0], want)
		}
	})

	t.Run("one endpoint", func(t *testing.T) {
		filter := CollectContext{SourceDir: tree}.LeaveOutTestEndpoints()
		filter.Leaves(file("src/test/java/PingController.java"), 1)
		if warnings := filter.Warnings(); len(warnings) != 1 || !strings.HasPrefix(warnings[0], "left out 1 endpoint declared in test sources,") {
			t.Errorf("warnings = %q", warnings)
		}
	})

	t.Run("selected files leave nothing out, wherever they are", func(t *testing.T) {
		for _, ctx := range []CollectContext{
			{SourceDir: tree, SourceFile: file("src/test/java/AppTest.java")},
			{SourceDir: tree, SourceFiles: []string{file("src/main/java/App.java")}},
		} {
			if filter := ctx.LeaveOutTestEndpoints(); filter != nil {
				t.Errorf("an export of files leaves nothing out: %+v", ctx)
			}
		}
	})

	t.Run("a nil filter leaves nothing out", func(t *testing.T) {
		var filter *TestEndpointFilter
		if filter.Leaves(file("src/test/java/AppTest.java"), 1) {
			t.Error("a nil filter leaves nothing out")
		}
		if warnings := filter.Warnings(); len(warnings) != 0 {
			t.Errorf("a nil filter says nothing, got %q", warnings)
		}
	})

}
