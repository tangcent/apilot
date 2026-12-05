package javacollector

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	collector "github.com/tangcent/apilot/api-collector"
)

// A project with a controller in its production sources, and in its test
// sources one endpoint of each framework the collector reads: a controller, a
// resource and a client.
var testSourcesProject = map[string]string{
	"src/main/java/com/example/ping/PingController.java": `package com.example.ping;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class PingController {
    @GetMapping("/ping")
    public PingDto ping() { return null; }
}
`,
	"src/main/java/com/example/ping/PingDto.java": `package com.example.ping;

public class PingDto {
    private String pingName;
}
`,
	"src/test/java/com/example/ping/PingFixtureController.java": `package com.example.ping;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class PingFixtureController {
    @GetMapping("/fixture/ping")
    public FixtureDto ping() { return null; }
}
`,
	"src/test/java/com/example/ping/FixtureDto.java": `package com.example.ping;

public class FixtureDto {
    private String fixtureName;
}
`,
	"src/testFixtures/java/com/example/ping/FixtureResource.java": `package com.example.ping;

import javax.ws.rs.GET;
import javax.ws.rs.Path;

@Path("/fixture/resource")
public class FixtureResource {
    @GET
    @Path("/one")
    public String one() { return null; }
}
`,
	"src/integrationTest/java/com/example/ping/FixtureClient.java": `package com.example.ping;

import org.springframework.cloud.openfeign.FeignClient;
import org.springframework.web.bind.annotation.GetMapping;

@FeignClient(name = "fixture")
public interface FixtureClient {
    @GetMapping("/fixture/client")
    String call();
}
`,
}

func warningsOf(c *JavaCollector, part string) []string {
	var out []string
	for _, w := range c.Warnings() {
		if strings.Contains(w, part) {
			out = append(out, w)
		}
	}
	return out
}

// An export of a directory leaves out the endpoints declared in the test source
// sets of a module, whichever framework they are of, and says so once. The test
// sources are read all the same.
func TestDirectoryExportLeavesOutTestEndpoints(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, testSourcesProject)

	endpoints, c, _ := collectSelected(t, dir, collector.CollectContext{})

	if got, want := folderNames(endpoints), []string{"PingController"}; !reflect.DeepEqual(got, want) {
		t.Errorf("endpoints of folders %v, want %v", got, want)
	}
	const want = "left out 3 endpoints declared in test sources, for example in src/test/java/com/example/ping/PingFixtureController.java"
	if got := warningsOf(c, "left out"); len(got) != 1 || !strings.HasPrefix(got[0], want) {
		t.Errorf("warnings = %q, want one that starts with %q", got, want)
	}
}

// A file the export selects is exported, whatever directory it is in, and an
// export of files leaves nothing out.
func TestSelectedTestFilesAreExported(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, testSourcesProject)

	files := []string{
		filepath.Join(dir, "src", "test", "java", "com", "example", "ping", "PingFixtureController.java"),
		filepath.Join(dir, "src", "main", "java", "com", "example", "ping", "PingController.java"),
	}
	endpoints, c, _ := collectSelected(t, dir, collector.CollectContext{SourceFiles: files})

	if got, want := folderNames(endpoints), []string{"PingController", "PingFixtureController"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("endpoints of folders %v, want %v", got, want)
	}
	body := endpoints[1].Response.Body
	if body == nil || body.Fields["fixtureName"] == nil {
		t.Errorf("the response should expand the type of the tests with fixtureName: %s", describe(body))
	}
	if got := warningsOf(c, "left out"); len(got) != 0 {
		t.Errorf("an export of files leaves nothing out, got %q", got)
	}
}

// The folder that is exported is the root of the export: what it holds is
// exported, and only a test source set below it is left out.
func TestExportOfADirectoryOfTheProject(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, testSourcesProject)

	for _, tc := range []struct {
		directory string
		want      []string
	}{
		{"src", []string{"PingController", "FixtureClient", "PingFixtureController", "FixtureResource"}},
		{filepath.Join("src", "test"), []string{"PingFixtureController"}},
		{filepath.Join("src", "test", "java"), []string{"PingFixtureController"}},
	} {
		endpoints, c, _ := collectSelected(t, dir, collector.CollectContext{SourceDir: filepath.Join(dir, tc.directory)})

		got := folderNames(endpoints)
		if len(got) != len(tc.want) {
			t.Errorf("export of %s: endpoints of folders %v, want those of %v", tc.directory, got, tc.want)
		}
		for _, folder := range tc.want {
			if len(endpointsOf(endpoints, folder)) == 0 {
				t.Errorf("export of %s: endpoints of folders %v, want those of %v", tc.directory, got, tc.want)
				break
			}
		}
		if left := warningsOf(c, "left out"); len(left) != 0 {
			t.Errorf("export of %s: nothing was left out, got %q", tc.directory, left)
		}
	}
}

// Two endpoints of one key, the folder, path, method and name, one in the tests
// and one in the production sources, are exported once, and the production one is
// the one that is kept, whichever the walk reaches first.
func TestEndpointOfTheSameKeyInTheTestsAndInTheProductionSources(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"src/main/java/com/example/ping/PingController.java": testSourcesProject["src/main/java/com/example/ping/PingController.java"],
		"src/main/java/com/example/ping/PingDto.java":        testSourcesProject["src/main/java/com/example/ping/PingDto.java"],
		// src/integrationTest comes before src/main in the walk.
		"src/integrationTest/java/com/example/other/PingController.java": `package com.example.other;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class PingController {
    @GetMapping("/ping")
    public FixtureDto ping() { return null; }
}
`,
		"src/integrationTest/java/com/example/other/FixtureDto.java": `package com.example.other;

public class FixtureDto {
    private String fixtureName;
}
`,
	})

	endpoints, _, _ := collectSelected(t, dir, collector.CollectContext{})

	if got, want := folderNames(endpoints), []string{"PingController"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("endpoints of folders %v, want %v", got, want)
	}
	body := endpoints[0].Response.Body
	if body == nil || body.Fields["pingName"] == nil {
		t.Errorf("the endpoint of the production sources should be the one kept, with pingName: %s", describe(body))
	}
}

// A type declared in the test sources is still there for a production endpoint
// that returns it, as a module that takes the test fixtures of another does.
func TestProductionEndpointResolvesATypeOfTheTestFixtures(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"src/main/java/com/example/ping/PingController.java": `package com.example.ping;

import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
public class PingController {
    @GetMapping("/ping")
    public FixtureDto ping() { return null; }
}
`,
		"src/testFixtures/java/com/example/ping/FixtureDto.java": testSourcesProject["src/test/java/com/example/ping/FixtureDto.java"],
	})

	endpoints, _, _ := collectSelected(t, dir, collector.CollectContext{})

	if got, want := folderNames(endpoints), []string{"PingController"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("endpoints of folders %v, want %v", got, want)
	}
	body := endpoints[0].Response.Body
	if body == nil || body.Fields["fixtureName"] == nil {
		t.Errorf("the response should expand the type of the test fixtures with fixtureName: %s", describe(body))
	}
}
