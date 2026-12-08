package engine

import (
	"bytes"
	"testing"

	collector "github.com/tangcent/apilot/api-collector"
)

func TestReportDependencyResolution_Active(t *testing.T) {
	var buf bytes.Buffer

	reportDependencyResolution(&buf, collector.DependencyResolution{
		State:         collector.DependencyResolutionActive,
		ResolvedTypes: 7,
	})

	want := "info: resolved 7 types from dependencies\n"
	if buf.String() != want {
		t.Errorf("reportDependencyResolution output:\n%q\nwant:\n%q", buf.String(), want)
	}
}

func TestReportDependencyResolution_ActiveSingular(t *testing.T) {
	var buf bytes.Buffer

	reportDependencyResolution(&buf, collector.DependencyResolution{
		State:         collector.DependencyResolutionActive,
		ResolvedTypes: 1,
	})

	want := "info: resolved 1 type from dependencies\n"
	if buf.String() != want {
		t.Errorf("reportDependencyResolution output:\n%q\nwant:\n%q", buf.String(), want)
	}
}

func TestReportDependencyResolution_ActiveZeroIsSilent(t *testing.T) {
	var buf bytes.Buffer

	// Active with nothing resolved means the endpoints never referenced a
	// dependency type; there is nothing to act on.
	reportDependencyResolution(&buf, collector.DependencyResolution{
		State: collector.DependencyResolutionActive,
	})

	if buf.String() != "" {
		t.Errorf("expected no output for active with zero resolved types, got %q", buf.String())
	}
}

func TestReportDependencyResolution_ActiveWarnsAboutVersions(t *testing.T) {
	var buf bytes.Buffer

	reportDependencyResolution(&buf, collector.DependencyResolution{
		State:         collector.DependencyResolutionActive,
		ResolvedTypes: 3,
		Detail:        "the project's dependency tree is unavailable (mvn exited with code 1)",
		Unpinned:      []string{"com.example.Page (com.example:lib:1.0.0)"},
	})

	want := "info: resolved 3 types from dependencies\n" +
		"warning: dependency versions: the project's dependency tree is unavailable (mvn exited with code 1)\n" +
		"warning: 1 dependency type was not pinned to the project's version and read from the indexed one: com.example.Page (com.example:lib:1.0.0)\n"
	if buf.String() != want {
		t.Errorf("reportDependencyResolution output:\n%q\nwant:\n%q", buf.String(), want)
	}
}

// Types read from another version because the jar of the project's version is
// not on disk are reported by dependency, with what to do; the other types not
// read from the project's version are listed as before.
func TestReportDependencyResolution_StandInsByDependency(t *testing.T) {
	var buf bytes.Buffer

	reportDependencyResolution(&buf, collector.DependencyResolution{
		State:         collector.DependencyResolutionActive,
		ResolvedTypes: 9,
		StandIns: []collector.DependencyStandIn{
			{Artifact: "com.example:big", Version: "2.0.0-SNAPSHOT", ReadFrom: "1.9.0", Types: []string{"a.A", "a.B", "a.C", "a.D", "a.E"}},
			{Artifact: "com.example:small", Version: "3.1", ReadFrom: "3.0", Types: []string{"s.S"}},
		},
		Unpinned: []string{"x.X (com.other:x:1.0)"},
		Download: "reload the project in the IDE, or run `mvn test-compile` in /p",
	})

	want := "info: resolved 9 types from dependencies\n" +
		"warning: 6 dependency types of 2 dependencies were read from other versions, because the jars of the versions the project uses are not in the local repository:\n" +
		"  com.example:big 2.0.0-SNAPSHOT, read from 1.9.0: 5 types (A, B, C and 2 more)\n" +
		"  com.example:small 3.1, read from 3.0: 1 type (S)\n" +
		"  To read the project's versions, reload the project in the IDE, or run `mvn test-compile` in /p, and export again.\n" +
		"warning: 1 dependency type was not pinned to the project's version and read from the indexed one: x.X (com.other:x:1.0)\n"
	if buf.String() != want {
		t.Errorf("reportDependencyResolution output:\n%s\nwant:\n%s", buf.String(), want)
	}
}

func TestReportDependencyResolution_OneStandIn(t *testing.T) {
	var buf bytes.Buffer

	reportDependencyResolution(&buf, collector.DependencyResolution{
		State:         collector.DependencyResolutionActive,
		ResolvedTypes: 1,
		StandIns:      []collector.DependencyStandIn{{Artifact: "g:a", Version: "2", ReadFrom: "1", Types: []string{"p.T", "p.U", "p.V"}}},
	})

	// Without a known build, no remedy is made up.
	want := "info: resolved 1 type from dependencies\n" +
		"warning: 3 dependency types of 1 dependency were read from another version, because the jar of the version the project uses is not in the local repository:\n" +
		"  g:a 2, read from 1: 3 types (T, U, V)\n"
	if buf.String() != want {
		t.Errorf("reportDependencyResolution output:\n%s\nwant:\n%s", buf.String(), want)
	}
}

func TestReportDependencyResolution_OneStandInType(t *testing.T) {
	var buf bytes.Buffer

	reportDependencyResolution(&buf, collector.DependencyResolution{
		State:    collector.DependencyResolutionActive,
		StandIns: []collector.DependencyStandIn{{Artifact: "g:a", Version: "2", ReadFrom: "1", Types: []string{"p.T"}}},
	})

	want := "warning: 1 dependency type was read from another version, because the jar of the version the project uses is not in the local repository:\n" +
		"  g:a 2, read from 1: 1 type (T)\n"
	if buf.String() != want {
		t.Errorf("reportDependencyResolution output:\n%s\nwant:\n%s", buf.String(), want)
	}
}

// A dependency read from two other versions is one dependency.
func TestReportDependencyResolution_OneDependencyReadFromTwoVersions(t *testing.T) {
	var buf bytes.Buffer

	reportDependencyResolution(&buf, collector.DependencyResolution{
		State: collector.DependencyResolutionActive,
		StandIns: []collector.DependencyStandIn{
			{Artifact: "g:a", Version: "2", ReadFrom: "1", Types: []string{"p.T", "p.U"}},
			{Artifact: "g:a", Version: "2", ReadFrom: "0.9", Types: []string{"p.Old"}},
		},
	})

	want := "warning: 3 dependency types of 1 dependency were read from other versions, because the jars of the versions the project uses are not in the local repository:\n" +
		"  g:a 2, read from 1: 2 types (T, U)\n" +
		"  g:a 2, read from 0.9: 1 type (Old)\n"
	if buf.String() != want {
		t.Errorf("reportDependencyResolution output:\n%s\nwant:\n%s", buf.String(), want)
	}
}

// Types that share a simple name are shown by their full names; a nested class
// keeps its binary name.
func TestReportDependencyResolution_StandInTypesThatShareASimpleName(t *testing.T) {
	var buf bytes.Buffer

	reportDependencyResolution(&buf, collector.DependencyResolution{
		State: collector.DependencyResolutionActive,
		StandIns: []collector.DependencyStandIn{
			{Artifact: "g:a", Version: "2", ReadFrom: "1", Types: []string{"p.Page", "p.Page$Sort", "q.Page", "r.Page"}},
		},
	})

	want := "warning: 4 dependency types of 1 dependency were read from another version, because the jar of the version the project uses is not in the local repository:\n" +
		"  g:a 2, read from 1: 4 types (p.Page, Page$Sort, q.Page and 1 more)\n"
	if buf.String() != want {
		t.Errorf("reportDependencyResolution output:\n%s\nwant:\n%s", buf.String(), want)
	}
}

func TestReportDependencyResolution_ActiveVersionDetailNeedsResolvedTypes(t *testing.T) {
	var buf bytes.Buffer

	// Nothing came from dependencies, so no version can be off.
	reportDependencyResolution(&buf, collector.DependencyResolution{
		State:  collector.DependencyResolutionActive,
		Detail: "the project's dependency tree is unavailable",
	})

	if buf.String() != "" {
		t.Errorf("expected no output, got %q", buf.String())
	}
}

func TestReportDependencyResolution_ToolMissing(t *testing.T) {
	var buf bytes.Buffer

	reportDependencyResolution(&buf, collector.DependencyResolution{
		State:  collector.DependencyResolutionToolMissing,
		Detail: "maven-indexer-cli not found on PATH",
	})

	want := "warning: dependency type resolution skipped: maven-indexer-cli not found on PATH\n"
	if buf.String() != want {
		t.Errorf("reportDependencyResolution output:\n%q\nwant:\n%q", buf.String(), want)
	}
}

func TestReportDependencyResolution_Disabled(t *testing.T) {
	var buf bytes.Buffer

	reportDependencyResolution(&buf, collector.DependencyResolution{
		State: collector.DependencyResolutionDisabled,
	})

	want := "info: dependency type resolution disabled (--no-deps)\n"
	if buf.String() != want {
		t.Errorf("reportDependencyResolution output:\n%q\nwant:\n%q", buf.String(), want)
	}
}

func TestReportDependencyResolution_NoDepsIsSilent(t *testing.T) {
	var buf bytes.Buffer

	reportDependencyResolution(&buf, collector.DependencyResolution{
		State: collector.DependencyResolutionNoDeps,
	})

	if buf.String() != "" {
		t.Errorf("expected no output for no-deps, got %q", buf.String())
	}
}

func TestReportDependencyResolution_ActiveReportsFailedLookups(t *testing.T) {
	var buf bytes.Buffer

	// Nothing resolved, but lookups failed: an export of opaque types must
	// not pass for a project that never referenced a dependency type.
	reportDependencyResolution(&buf, collector.DependencyResolution{
		State:  collector.DependencyResolutionActive,
		Detail: "maven-indexer-cli could not read the project's dependency tree (exit status 1)",
		Failed: []string{
			"com.example.Page: explore answered without a classes list; get-class: get-class failed: exit status 1",
			"com.example.Sort: explore failed: exit status 1",
		},
	})

	want := "warning: dependency versions: maven-indexer-cli could not read the project's dependency tree (exit status 1)\n" +
		"warning: 2 dependency type lookups failed: com.example.Page: explore answered without a classes list; get-class: get-class failed: exit status 1; com.example.Sort: explore failed: exit status 1\n"
	if buf.String() != want {
		t.Errorf("reportDependencyResolution output:\n%q\nwant:\n%q", buf.String(), want)
	}
}
