package kotlincollector

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	collector "github.com/tangcent/apilot/api-collector"
)

// A Kotlin project with a controller in its production sources and another in
// its test sources, which returns a type declared in another file of the tests.
var testSourcesProject = map[string]string{
	"src/main/kotlin/com/example/ping/PingController.kt": `package com.example.ping

import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.RestController

@RestController
class PingController {
    @GetMapping("/ping")
    fun ping(): PingDto = TODO()
}
`,
	"src/main/kotlin/com/example/ping/PingDto.kt": `package com.example.ping

data class PingDto(val pingName: String)
`,
	"src/test/kotlin/com/example/ping/PingFixtureController.kt": `package com.example.ping

import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.RestController

@RestController
class PingFixtureController {
    @GetMapping("/fixture/ping")
    fun ping(): FixtureDto = TODO()
}
`,
	"src/test/kotlin/com/example/ping/FixtureDto.kt": `package com.example.ping

data class FixtureDto(val fixtureName: String)
`,
}

// Java sources next to them: a controller of the production sources, and
// controllers of the test sources and of the test fixtures.
var javaSources = map[string]string{
	"src/main/java/com/example/ping/LegacyController.java": `package com.example.ping;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class LegacyController {
    @GetMapping("/legacy")
    public String legacy() { return null; }
}
`,
	"src/test/java/com/example/ping/JavaFixtureController.java": `package com.example.ping;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class JavaFixtureController {
    @GetMapping("/fixture/java")
    public JavaFixtureDto fixture() { return null; }
}
`,
	"src/test/java/com/example/ping/JavaFixtureDto.java": `package com.example.ping;

public class JavaFixtureDto {
    private String javaFixtureName;
}
`,
	"src/testFixtures/java/com/example/ping/FixtureResource.java": `package com.example.ping;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class FixtureResource {
    @GetMapping("/fixture/resource")
    public String one() { return null; }
}
`,
}

func warningsOf(c *KotlinCollector, part string) []string {
	var out []string
	for _, w := range c.Warnings() {
		if strings.Contains(w, part) {
			out = append(out, w)
		}
	}
	return out
}

func writeProject(t *testing.T, maps ...map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for _, files := range maps {
		writeTree(t, dir, files)
	}
	return dir
}

// An export of a directory leaves out the endpoints declared in the test source
// sets of a module, and says so. The test sources are read all the same.
func TestDirectoryExportLeavesOutTestEndpoints(t *testing.T) {
	dir := writeProject(t, testSourcesProject)

	endpoints, c, _ := mustCollectSelected(t, dir, collector.CollectContext{})

	if got, want := folderNames(endpoints), []string{"PingController"}; !reflect.DeepEqual(got, want) {
		t.Errorf("endpoints of folders %v, want %v", got, want)
	}
	const want = "left out 1 endpoint declared in test sources, for example in src/test/kotlin/com/example/ping/PingFixtureController.kt"
	if got := warningsOf(c, "left out"); len(got) != 1 || !strings.HasPrefix(got[0], want) {
		t.Errorf("warnings = %q, want one that starts with %q", got, want)
	}
}

// In a tree with Java sources too, the Java half leaves out its test endpoints
// as the Kotlin half does, and each says what it left out.
func TestMixedTreeLeavesOutTestEndpointsOfBothLanguages(t *testing.T) {
	dir := writeProject(t, testSourcesProject, javaSources)

	endpoints, c, _ := mustCollectSelected(t, dir, collector.CollectContext{})

	if got, want := folderNames(endpoints), []string{"PingController", "LegacyController"}; !reflect.DeepEqual(got, want) {
		t.Errorf("endpoints of folders %v, want %v", got, want)
	}
	if got := warningsOf(c, "left out"); len(got) != 2 {
		t.Errorf("warnings = %q, want one for each language", got)
	}
}

// Java classes that are in the tests only are left out, and the tree is still
// read as a mixed one, as it always was.
func TestJavaTestsOfAKotlinProjectAreLeftOut(t *testing.T) {
	dir := writeProject(t, testSourcesProject, map[string]string{
		"src/test/java/com/example/ping/JavaFixtureController.java": javaSources["src/test/java/com/example/ping/JavaFixtureController.java"],
		"src/test/java/com/example/ping/JavaFixtureDto.java":        javaSources["src/test/java/com/example/ping/JavaFixtureDto.java"],
	})

	endpoints, c, _ := mustCollectSelected(t, dir, collector.CollectContext{})

	if got, want := folderNames(endpoints), []string{"PingController"}; !reflect.DeepEqual(got, want) {
		t.Errorf("endpoints of folders %v, want %v", got, want)
	}
	if got := warningsOf(c, "left out"); len(got) != 2 {
		t.Errorf("warnings = %q, want one for each language", got)
	}
}

// A file the export selects is exported, whatever directory it is in, with the
// types of the other test files expanded, and an export of files leaves nothing
// out.
func TestSelectedTestFilesAreExported(t *testing.T) {
	dir := writeProject(t, testSourcesProject, javaSources)

	for _, tc := range []struct {
		name  string
		files []string
		want  []string
		field string
	}{
		{"a Kotlin test file", []string{"src/test/kotlin/com/example/ping/PingFixtureController.kt"}, []string{"PingFixtureController"}, "fixtureName"},
		{"a Java test file", []string{"src/test/java/com/example/ping/JavaFixtureController.java"}, []string{"JavaFixtureController"}, "javaFixtureName"},
		{
			"a file of the production sources and a test file",
			[]string{"src/main/kotlin/com/example/ping/PingController.kt", "src/test/kotlin/com/example/ping/PingFixtureController.kt"},
			[]string{"PingController", "PingFixtureController"},
			"",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := make([]string, 0, len(tc.files))
			for _, file := range tc.files {
				files = append(files, filepath.Join(dir, filepath.FromSlash(file)))
			}

			endpoints, c, _ := mustCollectSelected(t, dir, collector.CollectContext{SourceFiles: files})

			if got := folderNames(endpoints); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("endpoints of folders %v, want %v", got, tc.want)
			}
			if tc.field != "" {
				objectField(t, endpoints[0].Response.Body, tc.field)
			}
			if got := warningsOf(c, "left out"); len(got) != 0 {
				t.Errorf("an export of files leaves nothing out, got %q", got)
			}
		})
	}
}

// The folder that is exported is the root of the export: what it holds is
// exported, and only a test source set below it is left out.
func TestExportOfADirectoryOfTheProject(t *testing.T) {
	dir := writeProject(t, testSourcesProject)

	for _, tc := range []struct {
		directory string
		want      []string
	}{
		{"src", []string{"PingController", "PingFixtureController"}},
		{filepath.Join("src", "test"), []string{"PingFixtureController"}},
		{filepath.Join("src", "test", "kotlin"), []string{"PingFixtureController"}},
	} {
		endpoints, c, _ := mustCollectSelected(t, dir, collector.CollectContext{SourceDir: filepath.Join(dir, tc.directory)})

		if got := folderNames(endpoints); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("export of %s: endpoints of folders %v, want %v", tc.directory, got, tc.want)
		}
		if left := warningsOf(c, "left out"); len(left) != 0 {
			t.Errorf("export of %s: nothing was left out, got %q", tc.directory, left)
		}
	}
}

// A type declared in the test sources is still there for a production endpoint
// that returns it, as a module that takes the test fixtures of another does.
func TestProductionEndpointResolvesATypeOfTheTestFixtures(t *testing.T) {
	dir := writeProject(t, map[string]string{
		"src/main/kotlin/com/example/ping/PingController.kt": `package com.example.ping

import org.springframework.web.bind.annotation.GetMapping
import org.springframework.web.bind.annotation.RestController

@RestController
class PingController {
    @GetMapping("/ping")
    fun ping(): FixtureDto = TODO()
}
`,
		"src/testFixtures/kotlin/com/example/ping/FixtureDto.kt": testSourcesProject["src/test/kotlin/com/example/ping/FixtureDto.kt"],
	})

	endpoints, _, _ := mustCollectSelected(t, dir, collector.CollectContext{})

	if got, want := folderNames(endpoints), []string{"PingController"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("endpoints of folders %v, want %v", got, want)
	}
	objectField(t, endpoints[0].Response.Body, "fixtureName")
}
