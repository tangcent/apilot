// Package javacollector implements the Collector interface for Java projects.
// Supported frameworks: Spring MVC, JAX-RS, Feign.
package javacollector

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	collector "github.com/tangcent/apilot/api-collector"
	"github.com/tangcent/apilot/api-collector-java/feign"
	"github.com/tangcent/apilot/api-collector-java/jaxrs"
	"github.com/tangcent/apilot/api-collector-java/maven"
	"github.com/tangcent/apilot/api-collector-java/parser"
	"github.com/tangcent/apilot/api-collector-java/springmvc"
)

// JavaCollector parses Java source trees for API endpoints.
type JavaCollector struct {
	mu            sync.Mutex
	unresolved    map[string]int
	warnings      []string
	frameworks    []string
	depResolution collector.DependencyResolution
	// shared, when set, is the dependency resolution of a Collect call that
	// spans another language as well; its owner closes it.
	shared *Dependencies
}

// indexerSession is the long-running indexer a Collect call reads the project's
// dependency tree and its dependency classes through: Run is a call of the
// indexer CLI, and Close ends the indexer.
type indexerSession interface {
	Run(args ...string) ([]byte, error)
	Close()
}

// mavenAvailable, mavenVersion, loadProjectContext and newIndexerSession are
// variables so tests can force each branch without installing or uninstalling
// maven-indexer-cli. loadProjectContext asks for the project's dependency tree
// through run, the indexer session's; newIndexerSession starts nothing until
// the first request.
var (
	mavenAvailable     = maven.IsAvailable
	mavenVersion       = maven.CLIVersion
	loadProjectContext = maven.LoadProjectContextVia
	newIndexerSession  = func() indexerSession { return maven.NewServeSession() }
)

// New returns a new JavaCollector.
func New() collector.Collector { return &JavaCollector{} }

func (c *JavaCollector) Name() string { return "java" }

// SupportedLanguages reports only java: Kotlin is not parsed. Claiming it
// made Kotlin-only projects look like successful collections with zero
// endpoints (issue #142).
func (c *JavaCollector) SupportedLanguages() []string { return []string{"java"} }

// Unresolved reports type names the Java type resolver could not expand during
// the last Collect call, mapped to occurrence counts.
func (c *JavaCollector) Unresolved() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]int, len(c.unresolved))
	for name, n := range c.unresolved {
		out[name] = n
	}
	return out
}

// Warnings reports the diagnostics raised during the last Collect call: gaps
// the collector worked around so the export could still be produced. A JAX-RS
// response whose payload is only built in the method body is the first of them.
func (c *JavaCollector) Warnings() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.warnings...)
}

// DependencyResolution reports whether dependency-based type resolution ran
// during the last Collect call, and why not when it did not.
func (c *JavaCollector) DependencyResolution() collector.DependencyResolution {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.depResolution
}

// Frameworks reports the frameworks the last Collect call found endpoints for.
// The parsers run in a fixed order, so the report is stable across runs.
func (c *JavaCollector) Frameworks() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.frameworks...)
}

// Collect walks the source directory and extracts endpoints from Spring MVC, JAX-RS, and Feign sources.
// When maven-indexer-cli is available and a build file (pom.xml/build.gradle)
// declares dependencies, it resolves types that live in dependency sources via
// the indexer CLI; when that is not possible the outcome is reported through
// DependencyResolution.
func (c *JavaCollector) Collect(ctx collector.CollectContext) ([]collector.ApiEndpoint, error) {
	endpoints, _, err := c.collect(ctx, nil)
	return endpoints, err
}

// CollectWithTypes collects the Java endpoints of a tree that also holds
// sources of another JVM language, such as a Kotlin service with a few Java
// classes left in it.
//
// convert is given the Java declarations parsed from the tree and returns the
// other language's declarations converted to the Java model. They join the type
// table of every framework parser, so a Java controller can resolve a request or
// response class written in that language; they never contribute endpoints of
// their own. The conversion takes the Java declarations because the names the
// other language writes bind to them: a class of the package that is called
// Number hides the standard Number there, as it does in Java. The Java
// declarations are returned alongside the endpoints too, so the caller can
// resolve its own endpoints against them without parsing the tree a second time.
func (c *JavaCollector) CollectWithTypes(ctx collector.CollectContext, convert func(javaTypes []parser.Class) []parser.Class) ([]collector.ApiEndpoint, []parser.Class, error) {
	return c.collect(ctx, convert)
}

// ShareDependencies makes the next Collect call resolve dependency types
// through deps instead of setting up its own, so the two halves of a mixed
// tree read the project's dependency tree once and fetch each class once.
// The caller keeps ownership of deps and closes it.
func (c *JavaCollector) ShareDependencies(deps *Dependencies) {
	c.shared = deps
}

func (c *JavaCollector) collect(ctx collector.CollectContext, convert func(javaTypes []parser.Class) []parser.Class) ([]collector.ApiEndpoint, []parser.Class, error) {
	requiredFields, err := ctx.RequiredFields()
	if err != nil {
		return nil, nil, err
	}
	deps := c.shared
	if deps == nil {
		deps = SetupDependencies(ctx.SourceDir, ctx.NoDeps)
		defer deps.Close()
	}
	depResolver := deps.resolver
	c.mu.Lock()
	c.depResolution = deps.Resolution()
	c.mu.Unlock()

	p, err := parser.NewParser(parser.ParserOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create java parser: %w", err)
	}
	defer p.Close()

	// A file-level export parses the whole project all the same, because the
	// selected files refer to types declared anywhere in it, but the framework
	// parsers below extract endpoints only for the declarations of the
	// selected files.
	selection := ctx.FileSelection()
	for _, file := range ctx.SelectedFiles() {
		if filepath.Ext(file) == ".kt" {
			return nil, nil, fmt.Errorf("%s is a Kotlin source file but the java collector only parses Java", file)
		}
	}

	var warnings []string
	var results []parser.ParseResult
	if selection == nil {
		results, err = p.ParseDirectory(ctx.SourceDir)
		if err != nil {
			// A Kotlin-only project must fail loudly: the Java grammar
			// cannot parse it, and an empty success would hide the gap.
			var ko *parser.KotlinOnlyError
			if errors.As(err, &ko) {
				return nil, nil, err
			}
			return nil, nil, fmt.Errorf("failed to parse directory %s: %w", ctx.SourceDir, err)
		}
	} else {
		results, warnings, err = parseSelectedProject(p, ctx.SourceDir, selection)
		if err != nil {
			return nil, nil, err
		}
	}

	var parsed []parser.Class
	for _, r := range results {
		if r.Error == nil {
			parsed = append(parsed, r.Classes...)
		}
	}
	if convert != nil {
		if types := convert(parsed); len(types) > 0 {
			results = append(results, parser.ParseResult{Classes: types})
		}
	}

	frameworks := resolveFrameworks(ctx)
	var endpoints []collector.ApiEndpoint
	// Only a framework that produced endpoints was actually in use: a project
	// written for Spring MVC still has its JAX-RS parser run over it.
	var matched []string

	// Shared across framework parsers: a type may be referenced by endpoints
	// from more than one framework.
	unresolved := collector.NewUnresolvedSet()

	// An export of a directory does not export the endpoints declared in test
	// sources; they are extracted and resolved all the same.
	leaveOut := ctx.LeaveOutTestEndpoints()

	if frameworks["spring-mvc"] {
		sm := springmvc.NewParser()
		if depResolver != nil {
			sm.SetDependencyResolver(depResolver)
		}
		sm.SetUnresolved(unresolved)
		sm.SetRequiredFields(requiredFields)
		sm.SetSelection(selection)
		before := len(endpoints)
		controllers := sm.ExtractControllers(results)
		warnings = append(warnings, sm.Warnings()...)
		for _, ctrl := range controllers {
			if leaveOut.Leaves(ctrl.FilePath, len(ctrl.Endpoints)) {
				continue
			}
			for _, ep := range ctrl.Endpoints {
				api := springmvcEndpointToAPI(ep, ctrl.Name)
				api.FolderDescription = ctrl.Description
				endpoints = append(endpoints, api)
			}
		}
		if len(endpoints) > before {
			matched = append(matched, "spring-mvc")
		}
	}

	if frameworks["jaxrs"] {
		jr := jaxrs.NewParser()
		if depResolver != nil {
			jr.SetDependencyResolver(depResolver)
		}
		jr.SetUnresolved(unresolved)
		jr.SetRequiredFields(requiredFields)
		jr.SetSelection(selection)
		before := len(endpoints)
		for _, res := range jr.ExtractResources(results) {
			if leaveOut.Leaves(res.FilePath, len(res.Endpoints)) {
				continue
			}
			for _, ep := range res.Endpoints {
				api := jaxrsEndpointToAPI(ep, res.Name)
				api.FolderDescription = res.Description
				endpoints = append(endpoints, api)
			}
		}
		if len(endpoints) > before {
			matched = append(matched, "jaxrs")
		}
		warnings = append(warnings, jr.Warnings()...)
	}

	if frameworks["feign"] {
		fg := feign.NewParser()
		if depResolver != nil {
			fg.SetDependencyResolver(depResolver)
		}
		fg.SetUnresolved(unresolved)
		fg.SetRequiredFields(requiredFields)
		fg.SetSelection(selection)
		before := len(endpoints)
		for _, client := range fg.ExtractClients(results) {
			if leaveOut.Leaves(client.FilePath, len(client.Endpoints)) {
				continue
			}
			for _, ep := range client.Endpoints {
				endpoints = append(endpoints, feignEndpointToAPI(ep, client.Name))
			}
		}
		if len(endpoints) > before {
			matched = append(matched, "feign")
		}
	}

	warnings = append(warnings, leaveOut.Warnings()...)

	c.mu.Lock()
	c.unresolved = unresolved.Counts()
	c.warnings = warnings
	c.depResolution = deps.Resolution()
	c.frameworks = matched
	c.mu.Unlock()

	// Deduplicate endpoints by (Folder, Path, Method, Name).
	seen := make(map[string]bool, len(endpoints))
	deduped := make([]collector.ApiEndpoint, 0, len(endpoints))
	for _, ep := range endpoints {
		key := ep.Folder + "|" + ep.Path + "|" + ep.Method + "|" + ep.Name
		if !seen[key] {
			seen[key] = true
			deduped = append(deduped, ep)
		}
	}
	return deduped, parsed, nil
}

// SelectsFiles reports that Collect limits its result to the files a context
// selects: it extracts and resolves endpoints only for the declarations of
// those files, so the engine takes the result as it is.
func (c *JavaCollector) SelectsFiles() bool { return true }

// ParseTypes parses the Java sources under dir and returns their declarations
// without extracting any endpoint. A collector of another JVM language whose
// selected files hold no Java needs them only as types its endpoints may refer
// to.
func ParseTypes(dir string) ([]parser.Class, error) {
	p, err := parser.NewParser(parser.ParserOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to create java parser: %w", err)
	}
	defer p.Close()

	results, err := p.ParseDirectory(dir)
	if err != nil {
		return nil, fmt.Errorf("failed to parse directory %s: %w", dir, err)
	}
	var classes []parser.Class
	for _, r := range results {
		if r.Error == nil {
			classes = append(classes, r.Classes...)
		}
	}
	return classes, nil
}

// parseSelectedProject parses the project under dir for a file-level export.
//
// The project is parsed as a directory export parses it, and each selected file
// is read as part of that parse, once. A selected file the directory walk did
// not reach, such as one outside dir, is parsed on its own and added. A
// selected file that cannot be parsed fails the export; a project that cannot
// be read as a whole leaves the selected files alone, and says so in a
// warning, because the types declared elsewhere are then unavailable.
func parseSelectedProject(p *parser.Parser, dir string, selection *collector.FileSelection) ([]parser.ParseResult, []string, error) {
	var warnings []string
	results, err := p.ParseDirectory(dir)
	if err != nil {
		warnings = append(warnings, fmt.Sprintf(
			"could not read the project under %s (%v): types declared outside the selected files are not available", dir, err))
		results = nil
	}

	paths := make([]string, 0, len(results))
	for _, r := range results {
		paths = append(paths, r.FilePath)
	}
	for _, file := range selection.Unmatched(paths) {
		r, parseErr := p.ParseFile(file)
		if parseErr != nil {
			return nil, nil, fmt.Errorf("failed to parse file %s: %w", file, parseErr)
		}
		results = append(results, *r)
	}

	for _, r := range results {
		if r.Error != nil && selection.Contains(r.FilePath) {
			return nil, nil, fmt.Errorf("failed to parse file %s: %w", r.FilePath, r.Error)
		}
	}
	return results, warnings, nil
}

// installGuidance tells how to get the indexer CLI.
const installGuidance = "Install it with `npm install -g maven-indexer-cli` (https://github.com/tangcent/maven-indexer-mcp) and make sure it is on PATH"

// Dependencies is the dependency-based type resolution of one Collect call.
type Dependencies struct {
	resolution collector.DependencyResolution
	resolver   *maven.MavenDependencyResolver
	// session is the indexer process the resolver reads through, when it reads
	// through one that Close has to end.
	session indexerSession
	// treeVersions holds the versions the resolved tree of a Maven project
	// names, by groupId:artifactId, when the indexer reads the classes of the
	// tree from the jars on disk; a class it reports reading from another
	// version of one of them was then read from a stand-in for a jar that is not
	// there (see downloadGuidance for Gradle).
	treeVersions map[string][]string
	// download says how to put the project's dependency jars on disk.
	download string
}

// NewDependencies returns the active dependency resolution that reads classes
// through dr. SetupDependencies builds one when the project's build file and
// the indexer allow it; a caller that brings a resolver of its own, such as a
// test that scripts the indexer's answers, shares it between collectors the
// same way. The caller closes the result.
func NewDependencies(dr *maven.MavenDependencyResolver) *Dependencies {
	return &Dependencies{
		resolution: collector.DependencyResolution{State: collector.DependencyResolutionActive},
		resolver:   dr,
	}
}

// SetupDependencies decides whether dependency-based type resolution runs for
// the project in sourceDir, and why not when it does not.
//
// The build file is read before the tool check so that a project with no
// dependencies reports no-deps instead of blaming a missing tool. A root that
// aggregates modules usually declares no dependency itself, so it is asked
// about before it is judged to have none, and only a resolved tree that is
// empty judges so: the indexer answers such a root with a declared view that
// lists nothing until it has resolved the tree, and still does when the build
// tool fails or runs out of time.
//
// When resolution runs with maven-indexer-cli 1.2.0 or later, the project's
// dependency tree is read first: every class is then pinned to the version
// the tree names. An older CLI reads classes with get-class, as before, from
// the version the index holds.
//
// The tree and the classes are asked of one indexer session, which keeps a
// single `maven-indexer-cli serve` process for the whole run when the CLI has
// that command, and starts one process per call when it does not.
func SetupDependencies(sourceDir string, noDeps bool) *Dependencies {
	state := func(s collector.DependencyResolutionState, detail string) *Dependencies {
		return &Dependencies{resolution: collector.DependencyResolution{State: s, Detail: detail}}
	}
	if noDeps {
		return state(collector.DependencyResolutionDisabled, "")
	}

	if !maven.HasBuildFile(sourceDir) {
		return state(collector.DependencyResolutionNoDeps, "")
	}

	declared, _ := maven.DetectDependencies(sourceDir)
	modules := maven.DeclaresModules(sourceDir)
	if len(declared) == 0 && !modules {
		return state(collector.DependencyResolutionNoDeps, "")
	}

	if !mavenAvailable() {
		affected := fmt.Sprintf("the %d declared dependencies", len(declared))
		if len(declared) == 0 {
			affected = "the dependencies of its modules"
		}
		return state(collector.DependencyResolutionToolMissing,
			fmt.Sprintf("%s not found on PATH — request and response types from %s cannot be resolved. %s",
				maven.ToolName, affected, installGuidance))
	}

	// active makes the resolution that reads classes through session, or one
	// process per class when session is nil. It takes over session, and ends it
	// when it cannot make the resolution.
	active := func(detail string, session indexerSession) *Dependencies {
		dr, err := maven.NewMavenDependencyResolver()
		if err != nil {
			if session != nil {
				session.Close()
			}
			return state(collector.DependencyResolutionToolMissing,
				fmt.Sprintf("%s found but the dependency class resolver failed to start: %v", maven.ToolName, err))
		}
		deps := state(collector.DependencyResolutionActive, detail)
		deps.resolver = dr
		if session != nil {
			dr.SetRunner(session.Run)
			deps.session = session
		}
		return deps
	}

	// A CLI older than 1.2.0 has neither project-context nor explore.
	version, versionErr := mavenVersion()
	if versionErr == nil && !maven.PinsProjectVersions(version) {
		deps := active(fmt.Sprintf("%s %s reads each type from the version the index holds; 1.2.0 or later pins types to the versions the project uses",
			maven.ToolName, version), nil)
		if deps.resolver != nil {
			deps.resolver.UseGetClass()
		}
		return deps
	}

	session := newIndexerSession()
	project, err := loadProjectContext(session.Run, sourceDir)
	if err != nil {
		// Classes can still be read; only the versions are in doubt.
		deps := active(fmt.Sprintf("%s could not read the project's dependency tree (%v): types may come from a version other than the one the project uses",
			maven.ToolName, err), session)
		if deps.resolver != nil {
			deps.resolver.SetProjectPath(sourceDir)
		}
		return deps
	}
	if project.Tree == "resolved" && !project.HasDependencies() && len(declared) == 0 {
		session.Close()
		return state(collector.DependencyResolutionNoDeps, "")
	}

	detail := ""
	if project.Tree != "resolved" {
		detail = unpinnedTreeDetail(project)
	}
	deps := active(detail, session)
	if deps.resolver != nil {
		deps.resolver.SetProjectPath(sourceDir)
		if versionErr == nil && maven.ReadsTreeJars(version) && project.Tree == "resolved" && project.Kind == "maven" {
			deps.treeVersions = project.Versions
			deps.download = downloadGuidance(sourceDir)
		}
	}
	return deps
}

// downloadGuidance says how to put the jars of the dependencies of the Maven
// project in sourceDir on disk. Compiling the tests resolves every scope the
// tree lists, compile, runtime and test, and reads the modules of the build
// from the build: `mvn dependency:resolve` fails on a module that depends on
// another module of the build not yet installed, and `compile` downloads
// neither runtime nor test dependencies.
//
// A Gradle tree, as the indexer reads it, can name a version that conflict
// resolution replaced, whose jar Gradle never downloads; a type read from the
// replacing version says nothing then about a missing jar, so a Gradle build
// gets no stand-ins and no advice.
func downloadGuidance(sourceDir string) string {
	return fmt.Sprintf("reload the project in the IDE, or run `mvn test-compile` in \"%s\"", sourceDir)
}

// unpinnedTreeDetail explains why versions may not follow the project when its
// full dependency tree is unknown.
func unpinnedTreeDetail(project maven.ProjectContext) string {
	reason := "it has not been resolved"
	if project.ResolveError != "" {
		reason = project.ResolveError
	}
	if project.Declared > 0 {
		return fmt.Sprintf("the project's full dependency tree is unavailable (%s): only the %d dependencies its build file declares are pinned to their versions, other types come from the version the index holds",
			reason, project.Declared)
	}
	return fmt.Sprintf("the project's dependency tree is unavailable (%s): types come from the version the index holds, not the one the project uses", reason)
}

// Resolution reports the outcome, counting what the resolver did so far.
func (d *Dependencies) Resolution() collector.DependencyResolution {
	res := d.resolution
	if d.resolver != nil {
		res.ResolvedTypes = d.resolver.ResolvedCount()
		res.Unpinned, res.StandIns = d.standIns(d.resolver.UnpinnedArtifacts())
		res.Failed = d.resolver.Failed()
		res.Download = d.download
	}
	return res
}

// standIns sorts the classes read from a version other than the project's
// (class to groupId:artifactId:version) into the dependencies whose jar of the
// project's version is not on disk, by dependency, and the rest, as Unpinned
// lists them: a class of an artifact the tree does not name, or one read by a
// CLI that reads from its index.
func (d *Dependencies) standIns(unpinned map[string]string) ([]string, []collector.DependencyStandIn) {
	rest := make([]string, 0, len(unpinned))
	byJar := map[string]*collector.DependencyStandIn{}
	for class, artifact := range unpinned {
		parts := strings.Split(artifact, ":")
		if len(parts) == 3 {
			key := parts[0] + ":" + parts[1]
			if versions := d.treeVersions[key]; len(versions) > 0 && !slices.Contains(versions, parts[2]) {
				id := key + ":" + parts[2]
				if byJar[id] == nil {
					byJar[id] = &collector.DependencyStandIn{Artifact: key, Version: strings.Join(versions, ", "), ReadFrom: parts[2]}
				}
				byJar[id].Types = append(byJar[id].Types, class)
				continue
			}
		}
		rest = append(rest, fmt.Sprintf("%s (%s)", class, artifact))
	}
	sort.Strings(rest)
	standIns := make([]collector.DependencyStandIn, 0, len(byJar))
	for _, s := range byJar {
		sort.Strings(s.Types)
		standIns = append(standIns, *s)
	}
	sort.Slice(standIns, func(i, j int) bool {
		if len(standIns[i].Types) != len(standIns[j].Types) {
			return len(standIns[i].Types) > len(standIns[j].Types)
		}
		return standIns[i].Artifact+":"+standIns[i].ReadFrom < standIns[j].Artifact+":"+standIns[j].ReadFrom
	})
	if len(standIns) == 0 {
		standIns = nil
	}
	return rest, standIns
}

// Resolver returns the class resolver, or nil when resolution does not run.
func (d *Dependencies) Resolver() *maven.MavenDependencyResolver {
	return d.resolver
}

// Close releases the resolver and ends the indexer session it reads through.
func (d *Dependencies) Close() {
	if d.resolver != nil {
		d.resolver.Close()
	}
	if d.session != nil {
		d.session.Close()
	}
}

// resolveFrameworks returns the set of frameworks to parse.
// If no hints are provided, all supported frameworks are enabled.
func resolveFrameworks(ctx collector.CollectContext) map[string]bool {
	if len(ctx.Frameworks) == 0 {
		return map[string]bool{
			"spring-mvc": true,
			"jaxrs":      true,
			"feign":      true,
		}
	}

	frameworks := make(map[string]bool, len(ctx.Frameworks))
	for _, f := range ctx.Frameworks {
		switch f {
		case "spring", "spring-mvc", "springmvc":
			frameworks["spring-mvc"] = true
		case "jaxrs", "jax-rs":
			frameworks["jaxrs"] = true
		case "feign":
			frameworks["feign"] = true
		}
	}
	return frameworks
}

func springmvcEndpointToAPI(ep springmvc.Endpoint, folder string) collector.ApiEndpoint {
	out := collector.ApiEndpoint{
		Name:        ep.MethodName,
		Folder:      folder,
		Description: ep.Description,
		Tags:        []string{folder},
		Path:        ep.Path,
		Method:      string(ep.Method),
		Protocol:    "http",
		Consumes:    ep.Consumes,
		Produces:    ep.Produces,
	}
	out.Deprecated, out.DeprecationNote = ep.Deprecated, ep.DeprecationNote
	for _, p := range ep.Parameters {
		if p.ParamType == "body" {
			out.RequestBody = &collector.ApiBody{Name: p.Name, MediaType: "application/json"}
		} else if p.File {
			out.Parameters = append(out.Parameters, collector.ApiParameter{
				Name:        p.Name,
				Type:        "file",
				TypeName:    p.Type,
				In:          "form",
				Required:    p.Required,
				Default:     p.DefaultValue,
				Description: p.Description,
				Example:     p.Example,
				Enum:        p.Enum,
			})
		} else if p.ParamType == "header" {
			out.Headers = append(out.Headers, collector.ApiHeader{
				Name:        p.Name,
				Value:       p.DefaultValue,
				Description: p.Description,
				Example:     p.Example,
				Required:    p.Required,
			})
		} else {
			out.Parameters = append(out.Parameters, collector.ApiParameter{
				Name:        p.Name,
				Type:        "text",
				TypeName:    p.Type,
				In:          p.ParamType,
				Required:    p.Required,
				Default:     p.DefaultValue,
				Description: p.Description,
				Example:     p.Example,
				Enum:        p.Enum,
			})
		}
	}
	if ep.RequestBodySchema != nil && out.RequestBody != nil {
		out.RequestBody.Body = ep.RequestBodySchema
	}
	if ep.ResponseSchema != nil {
		out.Response = &collector.ApiBody{
			MediaType: "application/json",
			Body:      ep.ResponseSchema,
		}
	}
	return out
}

func jaxrsEndpointToAPI(ep jaxrs.Endpoint, folder string) collector.ApiEndpoint {
	out := collector.ApiEndpoint{
		Name:        ep.MethodName,
		Folder:      folder,
		Description: ep.Description,
		Tags:        []string{folder},
		Path:        ep.Path,
		Method:      string(ep.Method),
		Protocol:    "http",
		Consumes:    ep.Consumes,
		Produces:    ep.Produces,
	}
	out.Deprecated, out.DeprecationNote = ep.Deprecated, ep.DeprecationNote
	for _, p := range ep.Parameters {
		if p.ParamType == "body" {
			out.RequestBody = &collector.ApiBody{Name: p.Name, MediaType: firstMediaType(ep.Consumes)}
		} else if p.File {
			out.Parameters = append(out.Parameters, collector.ApiParameter{
				Name:        p.Name,
				Type:        "file",
				TypeName:    p.Type,
				In:          "form",
				Required:    p.Required,
				Default:     p.DefaultValue,
				Description: p.Description,
				Example:     p.Example,
				Enum:        p.Enum,
			})
		} else if p.ParamType == "header" {
			out.Headers = append(out.Headers, collector.ApiHeader{
				Name:        p.Name,
				Value:       p.DefaultValue,
				Description: p.Description,
				Example:     p.Example,
				Required:    p.Required,
			})
		} else {
			out.Parameters = append(out.Parameters, collector.ApiParameter{
				Name:        p.Name,
				Type:        "text",
				TypeName:    p.Type,
				In:          p.ParamType,
				Required:    p.Required,
				Default:     p.DefaultValue,
				Description: p.Description,
				Example:     p.Example,
				Enum:        p.Enum,
			})
		}
	}
	if ep.RequestBodySchema != nil && out.RequestBody != nil {
		out.RequestBody.Body = ep.RequestBodySchema
	}
	if ep.ResponseSchema != nil {
		out.Response = &collector.ApiBody{
			MediaType: firstMediaType(ep.Produces, "application/json"),
			Body:      ep.ResponseSchema,
		}
	}
	return out
}

func feignEndpointToAPI(ep feign.Endpoint, folder string) collector.ApiEndpoint {
	out := collector.ApiEndpoint{
		Name:        ep.MethodName,
		Folder:      folder,
		Description: ep.Description,
		Tags:        []string{folder},
		Path:        ep.Path,
		Method:      string(ep.Method),
		Protocol:    "http",
	}
	out.Deprecated, out.DeprecationNote = ep.Deprecated, ep.DeprecationNote
	for _, p := range ep.Parameters {
		if p.ParamType == "body" {
			out.RequestBody = &collector.ApiBody{Name: p.Name, MediaType: "application/json"}
		} else if p.File {
			out.Parameters = append(out.Parameters, collector.ApiParameter{
				Name:        p.Name,
				Type:        "file",
				TypeName:    p.Type,
				In:          "form",
				Required:    p.Required,
				Default:     p.DefaultValue,
				Description: p.Description,
				Example:     p.Example,
				Enum:        p.Enum,
			})
		} else if p.ParamType == "header" {
			out.Headers = append(out.Headers, collector.ApiHeader{
				Name:        p.Name,
				Value:       p.DefaultValue,
				Description: p.Description,
				Example:     p.Example,
				Required:    p.Required,
			})
		} else {
			out.Parameters = append(out.Parameters, collector.ApiParameter{
				Name:        p.Name,
				Type:        "text",
				TypeName:    p.Type,
				In:          p.ParamType,
				Required:    p.Required,
				Default:     p.DefaultValue,
				Description: p.Description,
				Example:     p.Example,
				Enum:        p.Enum,
			})
		}
	}
	if ep.RequestBodySchema != nil && out.RequestBody != nil {
		out.RequestBody.Body = ep.RequestBodySchema
	}
	if ep.ResponseSchema != nil {
		out.Response = &collector.ApiBody{
			MediaType: "application/json",
			Body:      ep.ResponseSchema,
		}
	}
	return out
}

// firstMediaType returns the first declared media type, or fallback when the
// source declares none.
func firstMediaType(mediaTypes []string, fallback ...string) string {
	if len(mediaTypes) > 0 {
		return mediaTypes[0]
	}
	if len(fallback) > 0 {
		return fallback[0]
	}
	return ""
}
