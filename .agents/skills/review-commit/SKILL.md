---
name: "review-commit"
description: "Reviews a git commit or pull request delta and produces a test coverage plan for the changed Go source files. Invoke when the user asks to review a commit, analyze changes, or create a test coverage plan for recent changes."
---

# Review Commit

This skill analyzes a commit or a PR delta and proposes a test coverage plan for
the changed Go source files. The plan is returned in the response; do not add a
generated document to the repository.

## When to Use

Invoke this skill when:

- User asks to "review a commit" or "analyze a commit"
- User wants a test plan for recent changes
- User wants to check test coverage for changed code

## Workflow

### Step 1 — Collect changed files

```bash
# Latest commit (squash-merged commits have a single parent)
git log -1 --pretty=format:"%H%n%an%n%ad%n%s%n%b"
git diff HEAD~1 --name-status

# Unmerged PR branch: compare against main instead
git diff --name-status main...HEAD
```

Use `git show <sha> --name-status` when the target is an older commit, so a
merge commit is not reduced to its first parent.

### Step 2 — Categorize changes

Group files by module from `go.work` (`api-collector-*`, `api-formatter-*`,
`api-master`, `apilot-cli`, shared contracts) and classify them as Added (A),
Modified (M) or Deleted (D).

Focus on Go source files:

- Include `*.go` outside of tests.
- Exclude `*_test.go`, `testdata/`, `samples/`, generated files and config.
- Do not treat Java/Kotlin/Python/Node fixtures under `testdata/` as source;
  they are inputs parsed by collector tests.

### Step 3 — Read and analyze each file

Use the `Read` tool on each changed source file. For each one, record:

- What the file does and which exported functions changed
- Its module layer and dependencies
- Testing priority:
  - **HIGH**: core parsing, orchestration, public contracts, error paths
  - **MEDIUM**: helpers, resolvers, configuration
  - **LOW**: constants, simple data types, pure formatting glue

### Step 4 — Produce the test plan

Return a markdown plan with this structure:

```markdown
# Test Plan for <commit subject>

**Commit:** `<hash>`
**Author:** <author>
**Date:** <date>

## Summary
<What changed and why>

## 1. Changed source files

| File | Module | Status | Priority | Existing tests | Notes |
|---|---|---|---|---|---|
| `api-formatter-json/formatter.go` | api-formatter-json | M | **HIGH** | yes | ... |

## 2. Test scenarios

### <file or function>
- Scenario 1
- Scenario 2 (edge case: nil / empty input, error path)

## 3. Existing tests to run

| Test file | Status | Notes |
|---|---|---|
| `formatter_test.go` | unchanged / modified | ... |

## 4. Implementation order

1. Critical (HIGH) tests
2. Medium tests
3. Low tests

## 5. Coverage summary

| Category | Total | Has test | Needs test |
|---|---|---|---|
| Added source files | X | Y | Z |
| Modified source files | X | Y | Z |
```

Group scenarios by module, and name the target `file_test.go` next to the
source file.

### Step 5 — Identify existing test patterns

Read the module's existing tests before proposing new ones:

- Table-driven cases with `t.Run` (`t.TempDir()` for filesystem state)
- Fixtures under the module's `testdata/`
- Golden files in `apilot-cli/testdata/**` with `assertGolden`
- Contract cases: collectors return `nil, nil` when no endpoints are found;
  formatters return valid empty output for an empty endpoint slice
- Platform-sensitive paths and line endings (CI runs on Linux, macOS and Windows)

## Example Usage

```
User: review the latest commit
```

1. `git log -1` and `git diff HEAD~1 --name-status`
2. Filter to changed `*.go` source files, grouped by module
3. Read each file and check for an existing `*_test.go`
4. Return the test plan in the response

## Notes

- Focus on source files; test files are where the plan lands, not input.
- Exclude build files, resources and configuration from detailed analysis.
- Consider integration tests for stable exported output, but never refresh a
  golden file with `-update` just to make a test pass.
- Keep the plan in the response: generated one-off documents under `docs/`
  are not tracked in the `AGENTS.md` index.
