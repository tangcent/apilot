package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

const testSourcesPom = `<?xml version="1.0" encoding="UTF-8"?>
<project xmlns="http://maven.apache.org/POM/4.0.0">
  <modelVersion>4.0.0</modelVersion>
  <groupId>com.example</groupId>
  <artifactId>ping-service</artifactId>
  <version>1.0.0</version>
</project>
`

const javaPingController = `package com.example.ping;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class %s {
    @GetMapping("/%s")
    public %s ping() { return null; }
}
`

const kotlinPingController = `package com.example.ping

import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.RestController

@RestController
class %s {
    @GetMapping("/%s")
    fun ping(): %s = TODO()
}
`

const javaFixtureDto = `package com.example.ping;

public class FixtureDto {
    private String fixtureName;
}
`

const kotlinFixtureDto = `package com.example.ping

data class FixtureDto(val fixtureName: String)
`

func javaController(class, path, returns string) string {
	return fmt.Sprintf(javaPingController, class, path, returns)
}

func kotlinController(class, path, returns string) string {
	return fmt.Sprintf(kotlinPingController, class, path, returns)
}

// writeProject writes the files (slash-separated paths, relative to the project)
// into a new temporary directory and returns it.
func writeProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// responseFields returns the names of the fields of the response of an exported
// endpoint.
func responseFields(endpoint map[string]any) []string {
	response, _ := endpoint["response"].(map[string]any)
	schema, _ := response["schema"].(map[string]any)
	fields, _ := schema["fields"].([]any)
	var names []string
	for _, field := range fields {
		if f, ok := field.(map[string]any); ok {
			names = append(names, fmt.Sprint(f["name"]))
		}
	}
	return names
}

// exportOf runs the CLI on args and returns the endpoints it exports and what it
// wrote to stderr; the run must succeed.
func exportOf(t *testing.T, args ...string) ([]map[string]any, string) {
	t.Helper()
	args = append(args, "--formatter", "json", "--no-deps")
	stdout, stderr, exitCode := runCLISeparate(args...)
	if exitCode != 0 {
		t.Fatalf("exit code %d, stderr: %s", exitCode, stderr)
	}
	return exportedEndpoints(t, stdout), stderr
}

func merged(maps ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range maps {
		for name, content := range m {
			out[name] = content
		}
	}
	return out
}

// A project of one controller in its production sources, which the tests below
// put test controllers next to.
var (
	javaProject = map[string]string{
		"pom.xml": testSourcesPom,
		"src/main/java/com/example/ping/PingController.java": javaController("PingController", "ping", "String"),
	}
	kotlinProject = map[string]string{
		"build.gradle.kts": "",
		"src/main/kotlin/com/example/ping/PingController.kt": kotlinController("PingController", "ping", "String"),
	}
)

// An export of a directory does not export the endpoints declared in the test
// sources of a module, whichever language the project and its tests are written
// in, and says what it left out. Everything is read all the same: the collector
// is the one the project's sources decide, and only the document differs.
func TestDirectoryExportLeavesOutTestEndpoints(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		// args are given after the directory.
		args []string
		// leftOut is the file whose controller the export leaves out.
		leftOut string
	}{
		{
			name: "Java project with Java tests",
			files: merged(javaProject, map[string]string{
				"src/test/java/com/example/ping/PingFixtureController.java": javaController("PingFixtureController", "fixture", "String"),
			}),
			leftOut: "src/test/java/com/example/ping/PingFixtureController.java",
		},
		{
			name: "Kotlin project with Kotlin tests",
			files: merged(kotlinProject, map[string]string{
				"src/test/kotlin/com/example/ping/PingFixtureController.kt": kotlinController("PingFixtureController", "fixture", "String"),
			}),
			leftOut: "src/test/kotlin/com/example/ping/PingFixtureController.kt",
		},
		{
			name: "Java project with Kotlin tests",
			files: merged(javaProject, map[string]string{
				"src/test/kotlin/com/example/ping/PingFixtureController.kt": kotlinController("PingFixtureController", "fixture", "String"),
			}),
			leftOut: "src/test/kotlin/com/example/ping/PingFixtureController.kt",
		},
		{
			name: "Kotlin project with Java tests",
			files: merged(kotlinProject, map[string]string{
				"src/test/java/com/example/ping/PingFixtureController.java": javaController("PingFixtureController", "fixture", "String"),
			}),
			leftOut: "src/test/java/com/example/ping/PingFixtureController.java",
		},
		{
			name: "Kotlin multiplatform module",
			files: map[string]string{
				"build.gradle.kts": "",
				"src/commonMain/kotlin/com/example/ping/PingController.kt":     kotlinController("PingController", "ping", "String"),
				"src/jvmTest/kotlin/com/example/ping/PingFixtureController.kt": kotlinController("PingFixtureController", "fixture", "String"),
			},
			leftOut: "src/jvmTest/kotlin/com/example/ping/PingFixtureController.kt",
		},
		{
			name: "test fixtures",
			files: merged(javaProject, map[string]string{
				"src/testFixtures/java/com/example/ping/PingFixtureController.java": javaController("PingFixtureController", "fixture", "String"),
			}),
			leftOut: "src/testFixtures/java/com/example/ping/PingFixtureController.java",
		},
		{
			name: "Gradle root with a settings file only and a module with no build script",
			files: map[string]string{
				"settings.gradle.kts": "",
				"lib/src/main/java/com/example/ping/PingController.java":        javaController("PingController", "ping", "String"),
				"lib/src/test/kotlin/com/example/ping/PingFixtureController.kt": kotlinController("PingFixtureController", "fixture", "String"),
			},
			leftOut: "lib/src/test/kotlin/com/example/ping/PingFixtureController.kt",
		},
		{
			name: "Java project with Kotlin tests, the Kotlin collector asked for",
			files: merged(javaProject, map[string]string{
				"src/test/kotlin/com/example/ping/PingFixtureController.kt": kotlinController("PingFixtureController", "fixture", "String"),
			}),
			args:    []string{"--collector", "kotlin"},
			leftOut: "src/test/kotlin/com/example/ping/PingFixtureController.kt",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeProject(t, tc.files)

			endpoints, stderr := exportOf(t, append([]string{dir}, tc.args...)...)

			if got, want := endpointKeys(endpoints), []string{"PingController.ping"}; !reflect.DeepEqual(got, want) {
				t.Errorf("endpoints = %v, want %v", got, want)
			}
			if !strings.Contains(stderr, "warning: left out 1 endpoint declared in test sources") || !strings.Contains(stderr, tc.leftOut) {
				t.Errorf("stderr should say that the endpoint of %s was left out, got: %s", tc.leftOut, stderr)
			}
			if !strings.Contains(stderr, "; select a file there to export them\n") {
				t.Errorf("stderr should say how to export what was left out, got: %s", stderr)
			}
		})
	}
}

// A module whose endpoints are all in its tests exports nothing, and the
// warning that comes before the error says why.
func TestDirectoryExportOfOnlyTestEndpointsSaysWhy(t *testing.T) {
	dir := writeProject(t, map[string]string{
		"pom.xml": testSourcesPom,
		"src/main/java/com/example/ping/Ping.java":                  "package com.example.ping;\n\npublic class Ping {}\n",
		"src/test/java/com/example/ping/PingFixtureController.java": javaController("PingFixtureController", "fixture", "String"),
	})

	stdout, stderr, exitCode := runCLISeparate(dir, "--formatter", "json", "--no-deps")
	if exitCode == 0 {
		t.Fatalf("an export with no endpoint should fail, got: %s", stdout)
	}
	warning := strings.Index(stderr, "warning: left out 1 endpoint declared in test sources")
	failure := strings.Index(stderr, "extracted 0 endpoints")
	if warning < 0 || failure < 0 || warning > failure {
		t.Errorf("stderr should hold the warning, then the error: %s", stderr)
	}
	if !strings.Contains(stderr, "src/test/java/com/example/ping/PingFixtureController.java") {
		t.Errorf("the warning should name the file, got: %s", stderr)
	}

	// The export of the test sources themselves is not empty.
	endpoints, _ := exportOf(t, filepath.Join(dir, "src", "test"), "--collector", "java")
	if got, want := endpointKeys(endpoints), []string{"PingFixtureController.ping"}; !reflect.DeepEqual(got, want) {
		t.Errorf("endpoints = %v, want %v", got, want)
	}
}

// Everything the export reads stays what it was: the endpoints that are left in
// are those of the whole project, with the types of the tests resolved, and a
// directory that is not a module with test sources is exported whole.
func TestDirectoryExportKeepsWhatIsNotTestEndpoints(t *testing.T) {
	t.Run("a production controller that returns a type of the test fixtures", func(t *testing.T) {
		dir := writeProject(t, map[string]string{
			"pom.xml": testSourcesPom,
			"src/main/java/com/example/ping/PingController.java":     javaController("PingController", "ping", "FixtureDto"),
			"src/testFixtures/java/com/example/ping/FixtureDto.java": javaFixtureDto,
		})

		endpoints, _ := exportOf(t, dir)

		if got, want := endpointKeys(endpoints), []string{"PingController.ping"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("endpoints = %v, want %v", got, want)
		}
		if got, want := responseFields(endpoints[0]), []string{"fixtureName"}; !reflect.DeepEqual(got, want) {
			t.Errorf("response fields = %v, want %v: the type is declared in the test fixtures", got, want)
		}
	})

	t.Run("src/test beside no production source set", func(t *testing.T) {
		dir := writeProject(t, map[string]string{
			"pom.xml": testSourcesPom,
			"src/test/java/com/example/ping/PingFixtureController.java": javaController("PingFixtureController", "fixture", "String"),
		})

		endpoints, stderr := exportOf(t, dir)

		if got, want := endpointKeys(endpoints), []string{"PingFixtureController.ping"}; !reflect.DeepEqual(got, want) {
			t.Errorf("endpoints = %v, want %v", got, want)
		}
		if strings.Contains(stderr, "left out") {
			t.Errorf("nothing was left out, got: %s", stderr)
		}
	})

	t.Run("a package named test", func(t *testing.T) {
		dir := writeProject(t, merged(javaProject, map[string]string{
			"src/main/java/com/example/test/TestController.java": javaController("TestController", "test", "String"),
		}))

		endpoints, stderr := exportOf(t, dir)

		if got, want := endpointKeys(endpoints), []string{"PingController.ping", "TestController.ping"}; !reflect.DeepEqual(got, want) {
			t.Errorf("endpoints = %v, want %v", got, want)
		}
		if strings.Contains(stderr, "left out") {
			t.Errorf("nothing was left out, got: %s", stderr)
		}
	})

	// The directory asked for is the root of the export: what it holds is
	// exported, and only what is below it can be a test source set of a module.
	t.Run("a directory of the project exported directly", func(t *testing.T) {
		dir := writeProject(t, merged(javaProject, map[string]string{
			"src/test/java/com/example/ping/PingFixtureController.java": javaController("PingFixtureController", "fixture", "String"),
		}))
		both := []string{"PingController.ping", "PingFixtureController.ping"}
		testOnly := []string{"PingFixtureController.ping"}

		for _, tc := range []struct {
			directory string
			want      []string
		}{
			{"src", both},
			{"src/test", testOnly},
			{"src/test/java", testOnly},
		} {
			endpoints, stderr := exportOf(t, filepath.Join(dir, filepath.FromSlash(tc.directory)), "--collector", "java")
			if got := endpointKeys(endpoints); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("export of %s: endpoints = %v, want %v", tc.directory, got, tc.want)
			}
			if strings.Contains(stderr, "left out") {
				t.Errorf("export of %s: nothing was left out, got: %s", tc.directory, stderr)
			}
		}
	})

}

// With a project root a directory export is an export of the project root,
// whatever directory was named, so the endpoints of the test sources are left out
// of it; selecting the files exports them.
func TestDirectoryExportWithAProjectRootIsAnExportOfTheRoot(t *testing.T) {
	dir := writeProject(t, merged(javaProject, map[string]string{
		"src/test/java/com/example/ping/PingFixtureController.java": javaController("PingFixtureController", "fixture", "String"),
	}))

	for _, directory := range []string{"src/test/java", "src/main/java"} {
		endpoints, stderr := exportOf(t, filepath.Join(dir, filepath.FromSlash(directory)), "--project-root", dir, "--collector", "java")

		if got, want := endpointKeys(endpoints), []string{"PingController.ping"}; !reflect.DeepEqual(got, want) {
			t.Errorf("export of %s with the project root: endpoints = %v, want %v", directory, got, want)
		}
		if !strings.Contains(stderr, "warning: left out 1 endpoint declared in test sources") {
			t.Errorf("export of %s with the project root: stderr should say what was left out, got: %s", directory, stderr)
		}
	}

	file := filepath.Join(dir, filepath.FromSlash("src/test/java/com/example/ping/PingFixtureController.java"))
	endpoints, _ := exportOf(t, file, "--project-root", dir)
	if got, want := endpointKeys(endpoints), []string{"PingFixtureController.ping"}; !reflect.DeepEqual(got, want) {
		t.Errorf("export of the test file with the project root: endpoints = %v, want %v", got, want)
	}
}

// An export of selected files is what it always was: a selected test file is
// exported, with the types of the other test files expanded, whatever the
// languages of the project and of its tests.
func TestSelectedTestFilesAreExported(t *testing.T) {
	javaTests := map[string]string{
		"src/test/java/com/example/ping/PingFixtureController.java": javaController("PingFixtureController", "fixture", "FixtureDto"),
		"src/test/java/com/example/ping/FixtureDto.java":            javaFixtureDto,
	}
	kotlinTests := map[string]string{
		"src/test/kotlin/com/example/ping/PingFixtureController.kt": kotlinController("PingFixtureController", "fixture", "FixtureDto"),
		"src/test/kotlin/com/example/ping/FixtureDto.kt":            kotlinFixtureDto,
	}
	javaFixture := "src/test/java/com/example/ping/PingFixtureController.java"
	kotlinFixture := "src/test/kotlin/com/example/ping/PingFixtureController.kt"

	for _, tc := range []struct {
		name     string
		files    map[string]string
		selected []string
		want     []string
		// fixtureFields tells that the response of PingFixtureController is
		// expected to hold the fields of the type declared in the tests.
		fixtureFields bool
	}{
		{"Java test file of a Java project", merged(javaProject, javaTests), []string{javaFixture}, []string{"PingFixtureController.ping"}, true},
		{"Kotlin test file of a Kotlin project", merged(kotlinProject, kotlinTests), []string{kotlinFixture}, []string{"PingFixtureController.ping"}, true},
		{"Kotlin test file of a Java project", merged(javaProject, kotlinTests), []string{kotlinFixture}, []string{"PingFixtureController.ping"}, true},
		{"Java test file of a Kotlin project", merged(kotlinProject, javaTests), []string{javaFixture}, []string{"PingFixtureController.ping"}, true},
		{
			"a file of the production sources and a test file together",
			merged(javaProject, javaTests),
			[]string{"src/main/java/com/example/ping/PingController.java", javaFixture},
			[]string{"PingController.ping", "PingFixtureController.ping"},
			true,
		},
		{
			"a file of the production sources of a project with tests",
			merged(javaProject, javaTests),
			[]string{"src/main/java/com/example/ping/PingController.java"},
			[]string{"PingController.ping"},
			false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeProject(t, tc.files)
			args := make([]string, 0, len(tc.selected))
			for _, file := range tc.selected {
				args = append(args, filepath.Join(dir, filepath.FromSlash(file)))
			}

			endpoints, stderr := exportOf(t, args...)

			if got := endpointKeys(endpoints); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("endpoints = %v, want %v", got, tc.want)
			}
			if strings.Contains(stderr, "left out") {
				t.Errorf("an export of files leaves nothing out, got: %s", stderr)
			}
			if !tc.fixtureFields {
				return
			}
			for _, ep := range endpoints {
				if ep["folder"] != "PingFixtureController" {
					continue
				}
				if got, want := responseFields(ep), []string{"fixtureName"}; !reflect.DeepEqual(got, want) {
					t.Errorf("response fields = %v, want %v: the type is declared in the tests", got, want)
				}
			}
		})
	}

	// The path of a selected file is read as the disk has it, not as it is typed.
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		t.Run("a path spelled in another case than the disk has", func(t *testing.T) {
			dir := writeProject(t, merged(javaProject, javaTests))
			file := filepath.Join(dir, filepath.FromSlash("SRC/Test/JAVA/com/example/ping/PingFixtureController.java"))

			endpoints, _ := exportOf(t, file)

			if got, want := endpointKeys(endpoints), []string{"PingFixtureController.ping"}; !reflect.DeepEqual(got, want) {
				t.Errorf("endpoints = %v, want %v", got, want)
			}
		})
	}
}
