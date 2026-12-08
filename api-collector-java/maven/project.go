package maven

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

// runner runs the indexer CLI with the given arguments and returns its
// standard output. Tests replace it to answer without the CLI.
type runner func(args ...string) ([]byte, error)

// The time a call of the indexer CLI is given before it is ended. Only
// project-context can legitimately be slow: it waits for the build tool to
// resolve the dependency tree, which is capped at a minute on the indexers
// that cap it, and takes as long as the build does on those that do not. The
// other calls read the index, never build it, and answer at once or not at
// all. They are variables so that a test can shorten them.
var (
	// ProjectContextTimeout is the time project-context is given.
	ProjectContextTimeout = 5 * time.Minute
	// CallTimeout is the time every other call is given: explore, get-class
	// and --version.
	CallTimeout = 2 * time.Minute
)

// cliWaitDelay is how long a call waits for its output to close once the CLI
// has ended, or has been ended: a build tool the CLI started may hold the
// output open for ever. A variable so that a test can shorten it.
var cliWaitDelay = 5 * time.Second

// endCLI ends the CLI of a call at its deadline, with what it started. A
// variable so that a test can have it find the CLI already gone.
var endCLI = endProcessTree

// timeoutError is a call of the indexer CLI that did not finish in time and was
// ended.
type timeoutError struct {
	command string
	timeout time.Duration
}

func (e *timeoutError) Error() string {
	return fmt.Sprintf("%s %s did not finish within %v", cliName, e.command, e.timeout)
}

// isTimeout reports whether err, or an error it wraps, is a call that was ended
// at its deadline.
func isTimeout(err error) bool {
	var timeout *timeoutError
	return errors.As(err, &timeout)
}

// cliCommand returns the command of a call, such as explore: the first
// argument that is not --json.
func cliCommand(args []string) string {
	for _, arg := range args {
		if arg != "--json" {
			return arg
		}
	}
	return ""
}

// timeoutFor returns the time a call is given.
func timeoutFor(args []string) time.Duration {
	if cliCommand(args) == "project-context" {
		return ProjectContextTimeout
	}
	return CallTimeout
}

// runCLI runs the indexer CLI and returns what it printed to its standard
// output.
//
// A call that is not finished in the time timeoutFor gives it is ended, with
// everything it started where the platform allows, and is a timeout error. That
// is also true of a CLI that has printed its answer and does not exit: a
// stuck process cannot be told from one that is about to print more, so the
// output comes back with the error and the callers take the error as the
// answer. A CLI that exits with a status other than 0 is an error that ends
// with the last line it printed to standard error, also when a process it
// started holds the output past the deadline: the CLI itself finished in time.
func runCLI(args ...string) ([]byte, error) {
	return runCLIContext(context.Background(), timeoutFor(args), args...)
}

// runCLIContext is runCLI with a time limit of its own, which ends when ctx
// ends too.
func runCLIContext(ctx context.Context, timeout time.Duration, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, cliName, args...)
	// Cancel is called only when ctx ends before the CLI is seen to exit, and
	// finds nothing to end when the CLI exited on its own in that instant, so
	// interrupted tells a CLI the deadline ended from one that exited in time,
	// whether or not a process it started holds the output past the deadline.
	var interrupted atomic.Bool
	cmd.Cancel = func() error {
		err := endCLI(cmd.Process)
		if err == nil {
			interrupted.Store(true)
		}
		return err
	}
	cmd.WaitDelay = cliWaitDelay

	out, err := cmd.Output()
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState != nil && cmd.ProcessState.Success() {
		// The CLI exited and printed what it had to say; a process it left behind
		// holds the output open, and is not what the call waits for.
		return out, nil
	}
	if err != nil && interrupted.Load() && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return out, &timeoutError{command: cliCommand(args), timeout: timeout}
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
		// Progress goes to stderr too; the error is its last line.
		return out, fmt.Errorf("%w: %s", err, lastLine(string(exitErr.Stderr)))
	}
	return out, err
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexAny(s, "\r\n"); i >= 0 {
		return s[i+1:]
	}
	return s
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return s[:i]
	}
	return s
}

// CLIVersion returns the version maven-indexer-cli reports, such as "1.2.1".
func CLIVersion() (string, error) {
	return cliVersion(runCLI)
}

func cliVersion(run runner) (string, error) {
	out, err := run("--version")
	if err != nil {
		return "", fmt.Errorf("%s --version: %w", cliName, err)
	}
	return firstLine(string(out)), nil
}

// PinsProjectVersions reports whether a CLI version has the commands that pin
// classes to a project's dependency tree, project-context and explore, which
// arrived in 1.2.0. A version that cannot be read is given the benefit of the
// doubt: the resolver falls back class by class when explore fails.
func PinsProjectVersions(version string) bool {
	var major, minor int
	if _, err := fmt.Sscanf(strings.TrimPrefix(version, "v"), "%d.%d", &major, &minor); err != nil {
		return true
	}
	return major > 1 || major == 1 && minor >= 2
}

// ReadsTreeJars reports whether a CLI version reads the classes of a project's
// dependency tree from the jars in the local repositories, which it does from
// 1.3.0: a class it reports reading from a version other than the one a Maven
// tree names is then one whose jar of that version is not on disk. An older
// CLI reads them from its index, and a version that cannot be read is not taken
// for a newer one.
func ReadsTreeJars(version string) bool {
	var major, minor int
	if _, err := fmt.Sscanf(strings.TrimPrefix(version, "v"), "%d.%d", &major, &minor); err != nil {
		return false
	}
	return major > 1 || major == 1 && minor >= 3
}

// ProjectContext is the indexer's view of a project's dependencies, from
// `maven-indexer-cli project-context`.
type ProjectContext struct {
	// Kind is the build system the indexer found: maven, gradle or none.
	Kind string
	// Tree says which dependency view is known: "resolved" (the full tree,
	// transitives included, from `mvn dependency:tree` or `gradle
	// dependencies`), "declared" (the dependencies the build file lists
	// itself) or "none".
	Tree string
	// Declared and Resolved count the dependencies of each view.
	Declared int
	Resolved int
	// ResolveError tells why the resolved view is missing, when it failed.
	ResolveError string
	// Versions names, for each dependency of the resolved view by
	// groupId:artifactId, the versions it lists, usually one. Empty when the
	// tree is not resolved.
	Versions map[string][]string
}

// HasDependencies reports whether the indexer knows any dependency of the
// project.
func (c ProjectContext) HasDependencies() bool {
	return c.Declared+c.Resolved > 0
}

type projectContextJSON struct {
	Kind     string            `json:"kind"`
	Tree     string            `json:"tree"`
	Declared []json.RawMessage `json:"declared"`
	Resolved *struct {
		Coordinates []json.RawMessage `json:"coordinates"`
	} `json:"resolved"`
	ResolveError string `json:"resolveError"`
}

// LoadProjectContext asks the indexer for the dependency tree of the project
// at projectPath. It needs maven-indexer-cli 1.2.0 or later.
//
// On a project the indexer has not seen, the first answer is the declared
// view: the indexer resolves the full tree before it exits and caches it per
// build file, so a second call reads it. Every later class lookup then pins
// versions against the full tree, which is what a multi-module project needs:
// its root build file usually declares nothing itself. For the same reason a
// second call that fails is an error, not the declared view: on such a root
// that view lists no dependency, and would make a project that has them look
// like one that has none.
func LoadProjectContext(projectPath string) (ProjectContext, error) {
	return loadProjectContext(runCLI, projectPath)
}

// LoadProjectContextVia is LoadProjectContext through run, which makes the
// calls of the indexer CLI: the Run of a ServeSession answers the first
// project-context already settled, and the second call is then not made.
func LoadProjectContextVia(run func(args ...string) ([]byte, error), projectPath string) (ProjectContext, error) {
	return loadProjectContext(run, projectPath)
}

func loadProjectContext(run runner, projectPath string) (ProjectContext, error) {
	ctx, err := queryProjectContext(run, projectPath)
	if err != nil {
		return ctx, err
	}
	if ctx.Kind != "none" && ctx.Tree == "declared" && ctx.ResolveError == "" {
		return queryProjectContext(run, projectPath)
	}
	return ctx, nil
}

func queryProjectContext(run runner, projectPath string) (ProjectContext, error) {
	out, err := run("--json", "project-context", projectPath)
	if err != nil {
		if isTimeout(err) {
			// It names the CLI and the command already.
			return ProjectContext{}, err
		}
		return ProjectContext{}, fmt.Errorf("%s project-context: %w", cliName, err)
	}
	var raw projectContextJSON
	if err := json.Unmarshal(out, &raw); err != nil {
		return ProjectContext{}, fmt.Errorf("%s project-context: unexpected output: %w", cliName, err)
	}
	ctx := ProjectContext{
		Kind:         raw.Kind,
		Tree:         raw.Tree,
		Declared:     len(raw.Declared),
		ResolveError: firstLine(raw.ResolveError),
	}
	if raw.Resolved != nil {
		ctx.Resolved = len(raw.Resolved.Coordinates)
		for _, entry := range raw.Resolved.Coordinates {
			var dep struct {
				GroupID    string `json:"groupId"`
				ArtifactID string `json:"artifactId"`
				Version    string `json:"version"`
			}
			if json.Unmarshal(entry, &dep) != nil || dep.GroupID == "" || dep.ArtifactID == "" || dep.Version == "" {
				continue
			}
			if ctx.Versions == nil {
				ctx.Versions = map[string][]string{}
			}
			key := dep.GroupID + ":" + dep.ArtifactID
			if !slices.Contains(ctx.Versions[key], dep.Version) {
				ctx.Versions[key] = append(ctx.Versions[key], dep.Version)
			}
		}
	}
	return ctx, nil
}

// DeclaresModules reports whether the build file in sourceDir aggregates
// modules: a pom.xml with <modules>, or a Gradle settings file. Such a root
// usually declares no dependency itself, while its modules do.
func DeclaresModules(sourceDir string) bool {
	for _, f := range []string{"settings.gradle", "settings.gradle.kts"} {
		if _, err := os.Stat(filepath.Join(sourceDir, f)); err == nil {
			return true
		}
	}
	data, err := os.ReadFile(filepath.Join(sourceDir, "pom.xml"))
	if err != nil {
		return false
	}
	var pom struct {
		Modules struct {
			Module []string `xml:"module"`
		} `xml:"modules"`
	}
	if err := xml.Unmarshal(data, &pom); err != nil {
		return false
	}
	return len(pom.Modules.Module) > 0
}
