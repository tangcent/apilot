package collector

// DependencyResolutionState classifies the outcome of dependency-based type
// resolution during a Collect call.
type DependencyResolutionState string

const (
	// DependencyResolutionActive means the dependency resolver ran and could
	// expand types beyond the project's own sources.
	DependencyResolutionActive DependencyResolutionState = "active"

	// DependencyResolutionToolMissing means resolution was skipped because a
	// prerequisite is absent: an external tool is not on PATH, or the artifacts
	// a resolver reads from have not been fetched. Detail names it and says
	// how to restore the capability.
	DependencyResolutionToolMissing DependencyResolutionState = "tool-missing"

	// DependencyResolutionNoDeps means there was nothing to resolve: the
	// project carries no dependency manifest or declares no dependencies.
	DependencyResolutionNoDeps DependencyResolutionState = "no-deps"

	// DependencyResolutionDisabled means the caller turned dependency
	// resolution off (e.g. the --no-deps flag).
	DependencyResolutionDisabled DependencyResolutionState = "disabled"
)

// DependencyResolution reports how dependency-based type resolution fared
// during the last Collect call.
//
// Dependency types live outside the project's own sources — dependency JARs,
// node_modules, site-packages, the Go module cache — and reaching them depends
// on tooling or artifacts that are often absent. When resolution is skipped
// silently, an export full of opaque scalar types looks like a resolution
// success; this report tells the two apart.
type DependencyResolution struct {
	// State classifies the outcome.
	State DependencyResolutionState

	// Detail explains a non-active state: it names the missing tool or
	// artifacts with guidance for restoring them. For Active it is usually
	// empty; when set, it says why types may come from a version other than
	// the one the project uses.
	Detail string

	// ResolvedTypes counts the distinct endpoint types expanded from
	// dependencies during the last Collect call. Meaningful only for Active;
	// zero there means the endpoints never referenced a dependency type.
	ResolvedTypes int

	// Unpinned lists the resolved types that could not be pinned to the
	// version the project's dependency tree names, each as
	// "type (artifact it was read from)", except those StandIns lists.
	// Meaningful only for Active.
	Unpinned []string

	// StandIns lists, by dependency, the resolved types read from another
	// version of a dependency because the jar of the version the project uses
	// is not in the local repository. Meaningful only for Active.
	StandIns []DependencyStandIn

	// Download says how to put the jars of the project's dependencies in the
	// local repository, when types are read from those jars and the project's
	// build is known: what to run, and where. Empty otherwise.
	Download string

	// Failed lists the types whose lookup failed, each as "type: reason":
	// the tool errored or answered in a shape the resolver does not know.
	// A type the tool simply does not have is not a failure. Meaningful only
	// for Active.
	Failed []string
}

// DependencyStandIn is a dependency whose types were read from another version
// because the jar of the version the project uses is not in the local
// repository.
type DependencyStandIn struct {
	// Artifact is the dependency, as groupId:artifactId.
	Artifact string
	// Version is the version the project uses.
	Version string
	// ReadFrom is the version the types were read from.
	ReadFrom string
	// Types are the types read from it, sorted.
	Types []string
}

// DependencyResolutionReporter is an optional interface implemented by
// collectors whose type resolution can reach beyond the project's own sources.
//
// Like UnresolvedReporter, it is deliberately not part of Collector: subprocess
// plugins cannot report across the process boundary, so the engine must
// type-assert.
type DependencyResolutionReporter interface {
	// DependencyResolution reports the outcome of dependency-based type
	// resolution during the last Collect call.
	DependencyResolution() DependencyResolution
}
