---
name: write-test-case
description: Guide how to write test cases in this Go workspace by identifying the module layer and reusing the existing fixtures and golden files. Activate when user asks to write tests, add test coverage, or create test cases for any module.
---

# Write Test Case

## Overview

APilot is a Go multi-module workspace (`go.work`), not an IntelliJ plugin. Tests
use the standard `testing` package with table-driven cases, `t.TempDir()` and
fixtures under `testdata/`. There is no JUnit, Mockito, PSI or IDE fixture layer;
do not introduce one. Add tests in the module that owns the code, as `*_test.go`
files with `TestXxx(t *testing.T)` functions.

---

## Step 1 — Identify the module layer

| Target lives in | Test pattern | Inputs |
|---|---|---|
| `api-collector`, `api-collector-*` | Collector contract + framework parser tests | Fixture source trees under `testdata/` |
| `api-formatter`, `api-formatter-*` | Formatter contract tests | Inline `[]model.ApiEndpoint` |
| `api-master` | Engine / config tests | `t.TempDir()`, mock collectors and formatters |
| `apilot-cli` | Integration and golden-file tests | `apilot-cli/testdata/**` |

Read `docs/contributing-collectors.md` and `docs/contributing-formatters.md`
before adding a collector or formatter test; they define the required cases.

---

## Principle — Test behavior, not implementation

Test what a function returns and how it changes its inputs, not its internal
call graph. Do not use reflection to reach unexported code: if a helper is worth
testing on its own, expose it through the package API or test it through the
public entry point. Assert on exported results, exit codes and output bytes.

---

## Step 2 — Choose the right pattern

### Pattern A — Table-driven unit test

**When:** A pure function maps inputs to outputs (path resolution, selection
filtering, type argument parsing).

**How:** Build a slice of cases, run each with `t.Run`, and give failures a
descriptive message.

```go
func TestResolveProjectName(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
	}{
		{name: "plain directory", path: "/repos/my-service", want: "my-service"},
		{name: "relative path", path: "./my-api", want: "my-api"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveProjectName(tt.path); got != tt.want {
				t.Errorf("resolveProjectName(%q) = %q, want %q", tt.path, got, tt.want)
			}
		})
	}
}
```

**Real examples:** `api-master/engine/projectroot_test.go`,
`api-collector/selection_test.go`, `api-collector-kotlin/dependency_test.go`.

### Pattern B — Collector contract test

**When:** Adding or changing a collector or a framework parser.

**Required cases:** empty source dir, source with no routes (both must return
`nil, nil`), source with routes, framework filtering, `Name()` and
`SupportedLanguages()`.

```go
func TestCollect_NoEndpoints(t *testing.T) {
	c := New()
	endpoints, err := c.Collect(collector.CollectContext{
		SourceDir:  "testdata/no_routes",
		Frameworks: []string{"gin"},
	})
	if err != nil {
		t.Fatalf("no endpoints should not error: %v", err)
	}
	if endpoints != nil {
		t.Fatalf("expected nil endpoints, got %d", len(endpoints))
	}
}
```

**Real examples:** `api-collector-go/gin/parser_test.go`,
`api-collector-java/collector_test.go`, `api-collector-kotlin/collector_test.go`.

### Pattern C — Formatter contract test

**When:** Adding or changing a formatter.

**Required cases:** empty input must produce valid empty output without an
error, plus single and multiple endpoint inputs.

```go
func TestFormat_EmptyInput(t *testing.T) {
	f := New()
	out, err := f.Format([]model.ApiEndpoint{}, formatter.FormatOptions{})
	if err != nil {
		t.Fatalf("Format() error = %v, want nil", err)
	}
	if out == nil {
		t.Fatal("Format() returned nil, want non-nil bytes")
	}
}
```

**Real examples:** `api-formatter-markdown/formatter_test.go`,
`api-formatter-postman/formatter_test.go`, `api-formatter-json/formatter_test.go`.

### Pattern D — Engine test with temporary state

**When:** Exercising `api-master/engine` orchestration or `api-master/config`.

Use `t.TempDir()` for filesystem state and restore any package-level globals or
`os.Stdout` with `defer`. Register lightweight fake collectors/formatters
instead of calling external tools.

**Real examples:** `api-master/engine/engine_test.go`,
`api-master/engine/projectroot_test.go`, `api-master/config/settings_test.go`.

### Pattern E — Golden-file integration test

**When:** Export output is a large document (Markdown, Postman JSON, cURL,
JSON) whose stability matters across a CLI run.

Golden files live in `apilot-cli/testdata/goproject/` (and the sibling
`javafiles/`, `javaplain/`, `javawildcard/` directories). The helper compares
stdout with `<name>.golden` and rewrites it only when `-update` is set.

```go
func TestExportMarkdown(t *testing.T) {
	assertGolden(t, "markdown",
		testdataProject(), "--collector", "go", "--formatter", "markdown")
}
```

Refresh deliberately, review the diff, and never refresh just to make a test
pass:

```bash
cd apilot-cli && go test ./... -update
```

**Real examples:** `apilot-cli/integration_test.go`,
`apilot-cli/selected_files_test.go`.

### Pattern F — Registration / parity test

**When:** Verifying that collectors, formatters or settings stay in sync with
the documented set.

```go
func TestSupportedFormats(t *testing.T) {
	f := New()
	if len(f.SupportedFormats()) == 0 {
		t.Fatal("expected at least one supported format")
	}
}
```

**Real examples:** `docs/contributing-formatters.md` → "TestSupportedFormats",
`api-master/engine/engine_test.go`.

---

## Step 3 — Test fixtures

| Directory | Contents |
|---|---|
| `api-collector-{lang}/testdata/` | Minimal source trees for one language or framework |
| `apilot-cli/testdata/goproject/` | Go sample project plus five `.golden` baselines |
| `apilot-cli/testdata/javafiles/` | Multi-file Java export fixtures |
| `apilot-cli/testdata/javaplain/`, `javawildcard/` | Java type-resolution fixtures |
| `samples/` | Larger end-to-end sample projects |

Keep each fixture minimal and realistic: create only the declarations the test
needs. Prefer `t.TempDir()` when a test must write files.

---

## Step 4 — Naming and location

- Test file: next to the source, `foo_test.go`, in the same package or `foo_test` package.
- Test function: `func TestXxx(t *testing.T)`; subtests use `t.Run("case name", ...)`.
- Fixture data: under the module's `testdata/`, which Go tooling ignores as source.
- Golden files: `apilot-cli/testdata/<project>/<name>.golden`.
- Failure messages: include what was expected and what was returned.

---

## Step 5 — Verify

```bash
bash scripts/test.sh                             # every Go module
(cd <module> && go test ./... && go vet ./...)   # mirrors CI for a touched module
cd apilot-cli && go test ./...                   # golden files, no -update
```

CI runs `go test ./... && go vet ./...` per module on Linux, macOS and Windows
with Go 1.22 and 1.23; `api-collector-kotlin` is skipped on Go 1.22.
