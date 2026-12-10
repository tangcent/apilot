---
name: apilot
version: 0.5.0
description: "Navigate your APIs. Automatically scans source code (Java/Spring, Go/Gin, Node.js/Express, Python/FastAPI) and exports API endpoints to Postman collections, Markdown docs, or cURL commands. Use when the user needs to extract APIs from code, generate API documentation, create Postman collections, or export API endpoints from a codebase."
metadata:
  requires:
    bins: ["apilot"]
  cliHelp: "apilot --help"
---

# apilot

APilot automatically discovers API endpoints in your source code and exports them to various formats — no annotations or runtime required.

## Quick Start

```bash
# Export directly to Postman (recommended)
apilot export ./my-service --formatter postman --params '{"mode":"api"}'

# Export to Postman collection JSON file
apilot export ./my-service --formatter postman --output api.postman_collection.json

# Generate Markdown documentation
apilot export ./my-service --formatter markdown --format detailed --output API.md

# Generate cURL commands
apilot export ./my-service --formatter curl

# Export endpoint JSON for a CI gate
apilot export ./my-service --formatter json --output api.json
```

## Core Commands

### `apilot export <source-path>`

Scan source code and export API endpoints.

`source-path` can be a **directory**, or **one or more source files**. When files are given, the project root is auto-detected by walking up to find `pom.xml`, `build.gradle`, `go.mod`, `package.json`, etc. For multi-module projects, the topmost aggregator is used as the project root: starting from the nearest directory with a build file, the search climbs while the build above declares that directory as a module. For Maven that is a `pom.xml` whose `<modules>` (also inside a profile) lists the directory, found in any ancestor or through the module's `<parent><relativePath>`. For Gradle it is the nearest `settings.gradle(.kts)` at or above the directory, provided its directory also has a `build.gradle(.kts)`; the `include` statements are not read. A project that no build above lists keeps its nearest directory, and files of different modules of one repository share the aggregator. All the files must belong to the same project: files of projects with different roots are rejected unless `--project-root` names the root they share. A directory cannot be combined with files.

Name several files in one run rather than running once per file: the project is read once, and the dependency lookups are set up once, for all of them. The Java and Kotlin collectors read the whole project for the types the files refer to, but build endpoints and look up dependency types only for the controllers the selected files declare. The endpoints come in the order of a directory export, whatever the order of the arguments.

**Flags:**
- `--collector <name>` — Collector to use (auto-detected if omitted)
- `--formatter <name>` — Output format: `markdown`, `curl`, `postman`, `json`, `yapi` (default: `markdown`)
- `--format <variant>` — Format variant: `simple`, `detailed` (default: `simple`)
- `--method <name>` — Filter to a specific method name (used with file-level export; applies to every selected file)
- `--project-root <path>` — Override auto-detected project root directory
- `--no-deps` — Disable resolving request/response types from dependencies
- `--allow-empty` — Exit 0 when the collection yields no endpoints (default: fail)
- `--params <json>` — Formatter-specific params as JSON
- `--output <path>` — Output file path (default: stdout)
- `--required-fields <mode>` — How fields are marked required: `default` (unless `@Nullable`) or `constraints` (only with `@NotNull`, `@NotBlank`, `@NotEmpty`)
- `--plugin-registry <path>` — Path to a `plugins.json` registry for external collectors and formatters

**Exit code and endpoint count:** a run that yields zero endpoints fails with a non-zero exit and a message naming the collector and the source path, because an empty document usually means the framework is unsupported rather than that the service has no APIs. Every run prints `endpoints: N` to stderr, so the exported count can be asserted from logs. Pass `--allow-empty` when an empty document is the intended result.

**Dependency type resolution:** request and response types declared in dependencies (shared modules, third-party libraries) are resolved when the language's prerequisite is present: `maven-indexer-cli` on PATH for Java and Kotlin (1.3.0 or later reads each type from the jars of the project's dependency tree in the local repository, at the versions the project uses, with no index to build; up to 1.2.3 types are found only through the indexer's index, which has to be built first with `maven-indexer-cli refresh-index`; 1.2.0 or later asks the indexer to pin each type to the version the project uses, but up to 1.2.1 only the first indexed artifact of the tree is pinned, so most types are read from the version the index holds and are named in the warning; an older CLI reads the version its index holds, and stderr says so), the `go` toolchain for Go, `npm install` having run for Node.js, and a discoverable Python environment (project venv, `CONDA_PREFIX`, or `python` on PATH) for Python. When a prerequisite is missing, stderr carries a warning naming it; when resolution runs, stderr reports how many types it expanded, and warns about types read from a version other than the project's and about failed lookups. Pass `--no-deps` to skip the capability explicitly.

**Examples:**

```bash
# Auto-detect language and export to Postman
apilot export ./backend --formatter postman --output collection.json

# Push directly to Postman cloud
apilot export ./backend --formatter postman --params '{"mode":"api"}'

# Generate detailed Markdown docs
apilot export ./backend --formatter markdown --format detailed --output API.md

# Quick cURL reference
apilot export ./backend --formatter curl

# Stable JSON to assert on in a pipeline
apilot export ./backend --formatter json --output api.json
```

### `apilot set <key> <value>`

Persist a configuration value.

```bash
apilot set postman.api.key PMAK-xxxx
apilot set postman.export.mode UPDATE_EXISTING
```

### `apilot get <key>`

Read a configuration value.

```bash
apilot get postman.api.key
apilot get postman.export.mode
```

### `apilot settings`

List all settings required by registered formatters.

### `apilot collections [list|remove]`

Manage project-to-collection bindings (saved automatically after a successful Postman API push).

```bash
# List all project collection bindings
apilot collections

# Remove a binding for a specific project
apilot collections remove my-project
```

### `apilot export --list-collectors`

List all available collectors (language/framework parsers).

### `apilot export --list-formatters`

List all available output formatters.

## Supported Languages & Frameworks

| Language | Frameworks |
|----------|-----------|
| Java | Spring MVC, JAX-RS, Feign |
| Kotlin | Spring MVC |
| Go | Gin, Echo, Fiber |
| Node.js | Express, Fastify, NestJS |
| Python | FastAPI, Django REST, Flask |

## Output Formats

| Format | Description |
|--------|-------------|
| `markdown` | Markdown documentation (simple or detailed) |
| `curl` | One cURL command per endpoint |
| `postman` | Postman Collection v2.1 JSON or direct API push |
| `json` | Machine-readable endpoint JSON for CI assertions |
| `yapi` | Saves endpoints to a YApi project, or prints YApi import JSON |

## Postman Settings

| Setting | Description |
|---------|-------------|
| `postman.api.key` | Postman API key (required for API push mode) |
| `postman.export.mode` | Export mode: `CREATE_NEW` (always create new collection) or `UPDATE_EXISTING` (update previously exported collection per project, default: `CREATE_NEW`) |

## Smart Mode Detection

The Postman formatter automatically detects the export mode based on context:

| Condition | Mode | Behavior |
|-----------|------|----------|
| API key configured, no `--output` | **api** | Push directly to Postman cloud |
| `--output` specified | **file** | Write Postman Collection JSON to file |
| No API key configured | **file** | Output Postman Collection JSON to stdout |
| `--params '{"mode":"api"}'` | **api** | Explicit push to Postman (overrides auto-detection) |
| `--params '{"mode":"file"}'` | **file** | Explicit file output (overrides auto-detection) |

This means the simplest command just works:

```bash
# If postman.api.key is set → pushes to Postman automatically
apilot export ./backend --formatter postman

# If you want a JSON file instead → use --output
apilot export ./backend --formatter postman --output collection.json
```

## Project Name Inference

The project name is automatically inferred from the source directory path using the basename:

- `/Users/tangcent/code/github/java-spring-demo` → `java-spring-demo`
- `/home/user/repos/api-service` → `api-service`
- `./my-project` → `my-project`

This project name is used as the key for per-project collection bindings and for per-project YApi tokens and servers (`yapi.token.<project>`, `yapi.server.<project>`), letter case included. The CLI derives it from the source directory and injects it into the formatter params, so a `projectName` passed in `--params` is ignored. When files are selected, the source directory is the project root found for them, which in a multi-module build is the topmost aggregator rather than the module; a module directory exported on its own is named after itself. Use `--project-root` to control which directory supplies the name.

## Postman Export Modes

### CREATE_NEW (default)

Always creates a new collection in Postman. Each export produces a new collection with a fresh UID.

### UPDATE_EXISTING

Remembers which collection and workspace each project maps to. On first export, creates a new collection and saves the binding (including workspace). On subsequent exports, updates the same collection in-place — no duplicates. Bindings are saved after any successful API push; only UPDATE_EXISTING reads and reuses them.

The project name is derived from the source directory basename (e.g. `/code/my-service` → `my-service`).

Bindings are stored in `~/.config/apilot/postman_collections.json` and can be managed with:

```bash
apilot collections          # list all bindings
apilot collections remove my-project  # remove a binding
```

## Per-Project Workspace & Collection

Workspace and collection bindings are stored **per-project**, not globally. This means:

- Each project can export to a different workspace and collection
- When using `UPDATE_EXISTING` mode, the workspace is remembered alongside the collection
- No global workspace configuration is needed — the first export determines the workspace

To specify a workspace for the first export of a project:

```bash
# Create collection in a specific workspace (workspace is remembered for future exports)
apilot export ./backend --formatter postman --params '{"mode":"api","workspaceId":"ws-xxxx"}'
```

## Smart Postman Export Workflow

When the user asks to export APIs to Postman, follow this workflow:

### Step 1: Check for Postman API key

Run `apilot get postman.api.key` to check if a key is already configured.

- **If key exists**: Proceed to Step 2.
- **If key is missing**: Ask the user:
  > "No Postman API key found. Would you like to provide one, or export as a JSON file instead?"
  >
  > Options:
  > 1. **Provide API key** — I'll save it with `apilot set postman.api.key <key>` so you can push directly to Postman. Get your key at: https://go.postman.co/settings/api-keys
  > 2. **Export as JSON file** — I'll generate a `.postman_collection.json` file you can import manually.

### Step 2: Check export mode

Run `apilot get postman.export.mode` to check the current export mode.

- **If UPDATE_EXISTING**: The export will automatically update the previously created collection for this project (if one exists). No further configuration needed.
- **If CREATE_NEW or not set**: Each export creates a new collection. Ask the user:
  > "Would you like to use UPDATE_EXISTING mode so the same collection is updated on each export?"
  >
  > Options:
  > 1. **Yes, set UPDATE_EXISTING** — I'll save it with `apilot set postman.export.mode UPDATE_EXISTING`. Future exports will update the same collection.
  > 2. **No, keep CREATE_NEW** — Each export creates a new collection (useful for versioned snapshots).

### Step 3: Check for existing project binding

Run `apilot collections` to see if this project already has a binding.

- **If binding exists**: The export will update the existing collection in the remembered workspace. No further configuration needed.
- **If no binding**: Ask the user:
  > "Would you like to create the collection in a specific Postman workspace?"
  >
  > Options:
  > 1. **Specify workspace** — Provide the workspace ID and it will be remembered for this project: `apilot export <path> --formatter postman --params '{"workspaceId":"ws-xxxx"}'`
  > 2. **Use personal workspace** — The collection will be created in your default personal workspace

### Step 4: Run the export

```bash
apilot export <source-path> --formatter postman
```

The formatter automatically pushes to Postman API when the API key is configured. If you need a JSON file instead, use `--output`.

If the user wants to override defaults for this run:

```bash
# Push to a specific workspace (workspace is remembered for this project)
apilot export <source-path> --formatter postman --params '{"workspaceId":"ws-xxxx"}'

# Update a specific collection (overrides UPDATE_EXISTING binding)
apilot export <source-path> --formatter postman --params '{"collectionUid":"12345-xxxx"}'

# Custom collection name
apilot export <source-path> --formatter postman --params '{"collectionName":"My API"}'

# Force file output (Postman Collection JSON) instead of API push
apilot export <source-path> --formatter postman --output collection.json
```

### Step 5: Report the result

On success, the output will be JSON like:

```json
{
  "collectionId": "...",
  "collectionUid": "...",
  "collectionUrl": "https://go.postman.co/collection/...",
  "action": "created"
}
```

or

```json
{
  "collectionId": "...",
  "collectionUid": "...",
  "collectionUrl": "https://go.postman.co/collection/...",
  "action": "updated"
}
```

Tell the user:
- Whether the collection was **created** or **updated**
- The URL to open it in Postman
- The binding (including workspace) is saved automatically after an API push — no manual configuration needed

## Common Workflows

### Generate API documentation for a Spring Boot project

```bash
apilot export ./spring-boot-app --formatter markdown --format detailed --output API.md
```

### Push APIs directly to Postman (one-time setup)

```bash
apilot set postman.api.key PMAK-xxxx
apilot set postman.export.mode UPDATE_EXISTING
apilot export ./backend --formatter postman
```

### Push to a specific workspace (workspace is remembered per-project)

```bash
# First export: specify workspace, it's remembered for this project
apilot export ./backend --formatter postman --params '{"workspaceId":"ws-xxxx"}'

# Subsequent exports: workspace is automatically used from the saved binding
apilot export ./backend --formatter postman
```

### Update an existing Postman collection automatically

```bash
# First export creates the collection and remembers the binding
apilot export ./backend --formatter postman

# Subsequent exports update the same collection (with UPDATE_EXISTING mode)
apilot export ./backend --formatter postman
```

### Export to Postman JSON file (manual import)

```bash
apilot export ./express-app --formatter postman --output api.postman_collection.json
```

### Push APIs to YApi (one token per project)

Each YApi project has its own token, in the project's settings in YApi. Save the server once, and the token of each project under the name of its root directory (see Project Name Inference):

```bash
apilot set yapi.server https://yapi.example.com
apilot set yapi.token.order-service <token of the order service's YApi project>
apilot export ./order-service --formatter yapi
```

`yapi.token` is the token of every project that has none of its own; a `token` in `--params` overrides both. A project documented on another YApi server has its server saved the same way, `apilot set yapi.server.<project> <url>`, and needs its own `yapi.token.<project>`, since `yapi.token` is not sent to a project's own server; `yapi.server` is the server of every project without one, and a `server` in `--params` overrides both. When stderr warns that no YApi server is set, or that there is no YApi token for this project, the export printed YApi import JSON instead of saving: ask the user for what the warning names (the YApi server's URL, the token of the YApi project the endpoints go to, or both), and save each with the `apilot set` command the warning names. After a save, check that `projectName` in the result (or the `project` id, when YApi gives no name) is the YApi project the user meant: a token copied from another project's settings saves to that project.

### Quick API reference with cURL

```bash
apilot export ./my-api --formatter curl > api-reference.sh
```

### Export specific collector

```bash
apilot export ./mixed-project --collector java --formatter postman --params '{"mode":"api"}'
```

### Export APIs from a specific file

```bash
# Export all APIs from a single Java controller
apilot export UserController.java --formatter postman --output user-api.json

# Export all APIs from a specific file in a Go project
apilot export handlers/user.go --formatter markdown

# Export the APIs of several controllers of one project in one run
apilot export UserController.java OrderController.java --formatter postman --output api.json
```

### Export a specific method from a file

```bash
# Export only the getUser API from UserController
apilot export UserController.java --method getUser --formatter curl

# Export a specific endpoint as Postman collection
apilot export OrderController.java --method createOrder --formatter postman
```

### Three levels of granularity

| Command | Scope |
|---------|-------|
| `apilot export ./project` | All APIs in project |
| `apilot export UserController.java` | All APIs in that file |
| `apilot export UserController.java OrderController.java` | All APIs in those files |
| `apilot export UserController.java --method getUser` | One specific API |

### Manage collection bindings

```bash
# See which projects are bound to which collections
apilot collections

# Remove a stale binding
apilot collections remove old-project
```

## Tips

- APilot auto-detects the language and framework — you rarely need `--collector`
- Use `--format detailed` with markdown formatter for comprehensive docs including request/response examples
- The tool works on source code, not running services — no server startup required
- Set `postman.export.mode` to `UPDATE_EXISTING` to avoid creating duplicate collections on every export
- Project-to-collection bindings (including workspace) are stored automatically per-project after an API push — no need to manually configure collection UIDs or workspace IDs
- The project name is auto-inferred from the source directory basename
- Output to stdout by default — redirect or use `--output` to save to file
- When pointing at a single file, the project root is auto-detected by walking up to find build files (pom.xml, build.gradle, go.mod, etc.)
- For multi-module projects, auto-detection walks to the topmost aggregator (the Maven `pom.xml` that lists the module, or the Gradle `settings.gradle(.kts)` of its build) — use `--project-root` to override
- Use `--method` with a file path to export a single API endpoint — great for quick lookups
- To export several controllers, pass all their files to one `apilot export` — much cheaper than one run per file

## Plugin System

APilot supports external collectors and formatters via a plugin protocol. Any binary that speaks the stdin/stdout JSON protocol can be registered.

See the [plugin protocol documentation](https://github.com/tangcent/apilot/blob/main/docs/plugin-protocol.md) for details.
