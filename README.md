# APilot

> Navigate your APIs. Automatically.

APilot scans your source code, extracts API endpoints, and exports them to the format you need — Postman collections, Markdown docs, cURL commands, and more. No annotations required, no runtime needed.

[![CI](https://github.com/tangcent/apilot/actions/workflows/ci.yml/badge.svg)](https://github.com/tangcent/apilot/actions/workflows/ci.yml)
[![codecov](https://codecov.io/gh/tangcent/apilot/graph/badge.svg)](https://codecov.io/gh/tangcent/apilot)
[![npm version](https://img.shields.io/npm/v/@tangcent/apilot.svg)](https://www.npmjs.com/package/@tangcent/apilot)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

1 AI Agent [Skill](./skills/)

| Skill | Description |
|-------|-------------|
| `apilot` | Scan source code and export API endpoints to Postman, Markdown, cURL, and more |

---

## What it does

Point APilot at a source directory and it figures out the rest:

```bash
apilot export ./my-service --formatter postman --output collection.json
apilot export ./my-service --formatter markdown --format detailed
apilot export ./my-service --formatter curl
apilot export ./my-service --formatter json --output api.json
```

It detects your language and framework automatically, walks the source tree, and produces clean, structured API output — ready to import into Postman, share as docs, or drop into a CI pipeline.

---

## Supported languages & frameworks

| Language   | Frameworks                              |
|------------|-----------------------------------------|
| Java       | Spring MVC, JAX-RS, Feign               |
| Kotlin     | Spring MVC                              |
| Go         | Gin, Echo, Fiber                        |
| Node.js    | Express, Fastify, NestJS                |
| Python     | FastAPI, Django REST, Flask             |

---

## Output formats

| Format   | Description                              |
|----------|------------------------------------------|
| markdown | Markdown docs (simple or detailed)       |
| curl     | One `curl` command per endpoint          |
| postman  | Postman Collection v2.1 JSON             |
| json     | Machine-readable endpoint JSON for CI    |
| yapi     | Saves endpoints to a YApi project, or prints YApi import JSON |

---

## Quick Start (AI Agent)

> The following steps are for AI Agents (Claude Code, Cursor, etc.).

**Step 1 — Install**

```bash
# Install CLI
npm install -g @tangcent/apilot

# Install CLI SKILL (required)
npx skills add tangcent/apilot -y -g
```

**Step 2 — Export APIs**

```bash
# Scan source code and export to Postman
apilot export ./my-service --formatter postman --output api.postman_collection.json

# Generate Markdown documentation
apilot export ./my-service --formatter markdown --format detailed --output API.md

# Generate cURL commands
apilot export ./my-service --formatter curl
```

**Step 3 — Verify**

```bash
apilot export --list-collectors
apilot export --list-formatters
```

---

## Installation

### npm (recommended)

```bash
npm install -g @tangcent/apilot
```

### Download binary

Grab the latest release for your platform from the [releases page](https://github.com/tangcent/apilot/releases):

```bash
# macOS (Apple Silicon)
curl -L https://github.com/tangcent/apilot/releases/latest/download/apilot-darwin-arm64 -o apilot
chmod +x apilot && sudo mv apilot /usr/local/bin/
```

### Build from source

```bash
git clone https://github.com/tangcent/apilot.git
cd apilot
go build -o apilot ./apilot-cli
```

### Install from source (local development)

Use the install script to build and install `apilot` to your local PATH — handy for testing changes before release:

```bash
# Clone and enter the repo
git clone https://github.com/tangcent/apilot.git
cd apilot

# Build and install to /usr/local/bin (or ~/.local/bin if no write access)
./scripts/install-local.sh

# Or specify a custom install directory
./scripts/install-local.sh /usr/local/bin

# Verify
apilot --version
```

After making code changes, just re-run `./scripts/install-local.sh` to rebuild and reinstall.

---

## Usage

```
apilot export <source-path> [flags]

  source-path can be a directory, or one or more source files.
  When files are given, the project root is auto-detected by walking up
  to find pom.xml, build.gradle, go.mod, package.json, etc.
  For multi-module projects, the topmost aggregator is used: the directory
  whose pom.xml lists the module, or that holds the settings.gradle(.kts)
  of its Gradle build. A project that no build above lists keeps its own.
  All files must belong to the same project; use --project-root otherwise.

Flags:
  --collector      string   Collector name (auto-detected if omitted)
  --formatter      string   Output format: markdown, curl, postman, json, yapi (default: markdown)
  --format         string   Format variant, e.g. simple, detailed (default: simple)
  --method         string   Filter to a specific method name (used with file-level export;
                            applies to every selected file)
  --project-root   string   Override auto-detected project root directory
  --no-deps                 Disable resolving request/response types from dependencies
  --allow-empty             Exit 0 when the collection yields no endpoints (default: fail)
  --required-fields string  How fields are marked required: default (unless @Nullable)
                            or constraints (only with @NotNull, @NotBlank, @NotEmpty)
  --output         string   Output file path (default: stdout)
  --list-collectors         Print available collectors and exit
  --list-formatters         Print available formatters and exit
```

An export of a directory leaves out the endpoints declared in the test source
sets of a Java or Kotlin module (`src/test`, `src/testFixtures`, `src/jvmTest`,
...) and says how many it left out. To export endpoints declared in tests,
select the test files, or export the test source directory directly with
`--collector java` or `--collector kotlin` (it has no build file to detect the
collector from).

### Examples

```bash
# Export a Spring Boot project to Postman
apilot export ./backend --formatter postman --output api.postman_collection.json

# Generate detailed Markdown docs
apilot export ./backend --formatter markdown --format detailed --output API.md

# Quick cURL reference to stdout
apilot export ./backend --formatter curl

# Export all APIs from a specific file
apilot export UserController.java --formatter markdown

# Export several files of one project in one run
apilot export UserController.java OrderController.java --formatter markdown

# Export a single method from a file
apilot export UserController.java --method getUser --formatter curl

# Multi-module project: override project root
apilot export user-service/src/.../UserController.java --project-root ./company-platform

# Machine-readable export for a CI gate
apilot export ./backend --formatter json --output api.json
```

### Dependency type resolution

Beyond the project's own sources, APilot expands request and response types
that are declared in your dependencies — a shared common module, a third-party
library, a framework base class. Each language reaches those types through its
own environment:

| Language | Prerequisite | What happens without it |
|----------|--------------|--------------------------|
| Java, Kotlin | [`maven-indexer-cli`](https://github.com/tangcent/maven-indexer-mcp) on PATH (`npm install -g maven-indexer-cli`); 1.3.0 or later reads types from the project's dependency jars with no index to build (older CLIs need one, see below) | Resolution is skipped; a warning names the tool and the number of declared dependencies affected |
| Go       | `go` toolchain on PATH (reads the module cache) | Resolution is skipped; a warning names the missing toolchain |
| Node.js  | `npm install` run (reads `node_modules`) | Resolution is skipped; a warning says to install first |
| Python   | A discoverable environment: project `.venv`/`venv`/`env`, `CONDA_PREFIX`, or `python` on PATH | Resolution is skipped; a warning says which environment to activate |

When resolution runs, APilot reports how many types were expanded from
dependencies (`info: resolved N types from dependencies`). Use `--no-deps` to
turn the capability off explicitly — useful in CI where the prerequisite is
known to be absent.

For Java and Kotlin, a class from a library written in Kotlin is read from its
Kotlin sources; a class without a sources JAR, such as a locally built
SNAPSHOT, is decompiled.

A library class is found by the name the source gives it: a single-type import,
the package of the source, or an import-on-demand (`import com.example.model.*`).
Each qualified name that the package of the source or an import-on-demand could
give an unimported name is asked of the indexer once, the package of the source
first and then the imports in the order they are written. A package that the
project's own sources declare is not asked, so a library class that sits in a
package of the project is not found by its simple name from a source of the
project (it can still be written in full). Which class a simple name denotes
follows the scope of the source, tier by tier, whatever the class comes from: a
class declared in the same file, a single-type import, the package of the source,
then the imports on demand. A class of the project that the source reaches by none
of these answers only when no tier does, and never for a class read from a library:
the library was built without the project, so a name it writes that no tier
declares stays unresolved.

A class nested in another is a class of its own, known by the classes it is
nested in: `Order.Item` and `Cart.Item` are two classes. Inside `Order`, and in
a class nested in it or one that extends it, a bare `Item` is the `Item` nested
in `Order`; elsewhere it is named `Order.Item`, by an import of
`com.example.Order.Item`, or by `import com.example.Order.*`. A bare name that no
scope declares is not guessed between two nested classes of that name, and it
is reported as unresolved. The indexer holds top-level classes only, so a class
nested in a library class is read from the source of the class that declares
it, in one call for the class and all that is nested in it.

A name written with a `$` is read as the binary name of a nested class
(`Outer$Inner`) and, when that finds no class, as the name of a class that has a
`$` in it (`Price$Value`); the indexer is asked for it as written, so it can say
which. A superclass is read like any other class, a library's included, whether it
is imported, imported on demand, a neighbour in the package or written in full, and
the arguments of its `extends` clause are read in the header of the subclass, where
the subclass's own nested classes are not in scope.

With maven-indexer-cli 1.2.0 or later, APilot asks the indexer to pin each
class to the version the project's dependency tree names (`--project-path`),
but on released CLIs up to 1.2.1 most types are still read from the version
the index holds and are reported as unpinned. It asks the indexer for the
project's dependency tree first: the indexer runs
`mvn dependency:tree` (or `gradle dependencies`) once and caches the result per
build file, so the first export of a project, and the first after its build
file changes, takes as long as that command, and later ones do not. A CLI that
has the `serve` command (1.2.3 or later) answers the tree and every class
lookup of an export from one long-running process; a CLI without it is started
once per lookup, with the same result.
An older CLI still resolves types, from the version the
index holds, and a warning says so.

From maven-indexer-cli 1.3.0, the indexer reads each class from the jars of
the project's dependency tree in the local Maven or Gradle repository, at the
versions the tree names
([maven-indexer-mcp#33](https://github.com/tangcent/maven-indexer-mcp/pull/33)),
so no index has to be built first, and a version or a snapshot class that no
index holds is read all the same. `mvn dependency:tree` downloads POMs only,
so the jar of a version the project has not been built with may be missing; the
class is then read from another local version of the same artifact and listed
as read from another version. When the tree command fails or does not finish,
the indexer approximates the tree from the build files of the project's modules
and the POMs in the local repository, and a warning says that the tree is
unavailable. Up to 1.2.3, a class is found only through the indexer's index,
and a type stays unresolved until an index that holds it is built (see below).

A call to the indexer that does not finish is ended: after two minutes, or five
for the dependency tree. A tree that is not read in time is reported as one that
could not be read, and types are still looked up. When a lookup of a type runs
out of time, the indexer is taken to be stuck: the type is listed as a failed
lookup, and the types after it are not looked up and are reported as unresolved.

Whenever a type may come from a version other than the project's, a warning
says why: the tree could not be resolved, or the version it names is not
indexed (from 1.3.0: its jar is not in the local repository). From 1.3.0, in
a Maven project whose tree is resolved, the types the indexer reports reading
from another version of a dependency the tree names are reported by
dependency: the version the project uses, the version they were read from, and
what to run to download the jars, reload the project in the IDE or
`mvn test-compile` in the project. That resolves every scope of the tree and
reads the project's own modules from the build, where `mvn dependency:resolve`
fails on a module not installed yet. The list of unresolved types then ends with
the same advice, since a type of a dependency of which no version is on disk is
unresolved. Other types the indexer reports reading from another version are
listed with the version each was read from, and a lookup that fails is listed
with the reason. A Gradle tree, as the indexer reads it, can name a version that
conflict resolution replaced, so its types are listed that way too.

Up to maven-indexer-cli 1.2.1, the indexer pins only the classes
of the first artifact of the tree it has indexed, which is often the project
itself ([maven-indexer-mcp#28](https://github.com/tangcent/maven-indexer-mcp/pull/28));
the other classes are read from the version the index holds and listed in
that warning.

With maven-indexer-cli 1.3.0 or later there is no index to build or refresh
for these lookups. Up to 1.2.3, build the index before the first export
(`maven-indexer-cli refresh-index`). The indexer's default index keeps one
version per artifact. To read the exact versions your projects use, index all
versions of your own libraries into an index of their own, which is fast
because the scope is small. The indexer reads both variables from the
environment, so keep them set when you run `apilot export`:

```bash
export DB_FILE="$HOME/.maven-indexer-mcp/my-libraries.sqlite"
export INCLUDED_PACKAGES='com.example.*'
maven-indexer-cli refresh-index --full
```

```bash
apilot export ./backend --formatter markdown --no-deps
```

### Required fields

Java and Kotlin fields are marked required in one of two ways:

| Mode | A field is required when | Use it when |
|------|--------------------------|-------------|
| `default` | it is not annotated `@Nullable` or `@Null` | fields are present unless declared otherwise |
| `constraints` | it carries `@NotNull`, `@NotBlank` or `@NotEmpty` | requests are validated with Bean Validation, so a field without a constraint may be left out |

`@Nullable` wins in both modes, and a `required` flag written in `@Schema` or
`@ApiModelProperty` overrides either. The `constraints` mode matches what the
validator enforces at runtime and how the EasyYapi IntelliJ plugin documents
fields.

```bash
apilot export ./backend --formatter json --required-fields constraints
```

### Empty exports

A run that yields no endpoints fails instead of writing a document that holds
only its heading. The failure names the collector and the path it looked at, so
an unsupported framework or a filter that matched nothing is visible rather than
silent:

```
endpoints: 0
error: collector "java" extracted 0 endpoints from "./backend" (pass --allow-empty to export an empty document)
```

Every run reports the exported endpoint count on stderr, so a pipeline can assert
the number from logs alone:

```bash
apilot export ./backend --output API.md 2>&1 | grep -qx 'endpoints: 244'
```

When an empty document is the intended result — a service that legitimately has
no endpoints yet — pass `--allow-empty` to keep the run at exit 0.

### Three levels of granularity

| Command | Scope |
|---------|-------|
| `apilot export ./project` | All APIs in project |
| `apilot export UserController.java` | All APIs in that file |
| `apilot export UserController.java OrderController.java` | All APIs in those files |
| `apilot export UserController.java --method getUser` | One specific API |

The whole project is read for the types the selected files refer to, but
endpoints are built, and dependency types looked up, only for the controllers
the selected files declare. The Java and Kotlin collectors work this way, so
exporting a few controllers of a large service costs far less than exporting the
service. Naming the files in one run reads the project, and sets up the
dependency lookups, once, where one run per file would repeat both. The
document holds the endpoints in the order of a directory export, whatever the
order of the arguments.

The files must belong to one project. The project root of a file starts at the
nearest directory with a build file and climbs while the build above declares
that directory as one of its modules, up to the topmost aggregator:

- **Maven**: a `pom.xml` whose `<modules>`, in the project or in a profile, lists
  the directory. A module path may be nested (`services/user`) or climb
  (`../user`). The pom is looked for in every ancestor and in the place the
  module's `<parent><relativePath>` names.
- **Gradle**: the nearest `settings.gradle` or `settings.gradle.kts` at or above
  the directory, as Gradle itself finds the root of a build. The directory that
  holds it must also have a `build.gradle(.kts)`. The `include` statements are
  not read.

The controllers of every module of a repository then share one root, so the
types they take from their sibling modules are read from the sources instead of
being looked up in the dependency index, and files of different modules can be
exported in one run. A project that no build above lists keeps its nearest
directory as its root. When files still belong to different projects, or the
detected root is not the one wanted, name it with `--project-root`.
`--method` applies to every selected file.

### Machine-readable JSON

`--formatter json` writes one document a pipeline can diff and gate on, instead
of counting headings in markdown:

```bash
apilot export ./backend --formatter json --output api.json
apilot export ./backend --formatter json | jq '.endpoints | length'
```

The output depends only on the collected endpoints — no timestamps, no absolute
paths, no host-specific values — so the same input produces byte-identical
output on every machine, and endpoints are sorted rather than left in whatever
order the source tree was walked.

```json
{
  "endpoints": [
    {
      "name": "getUser",
      "method": "GET",
      "path": "/users/:id",
      "protocol": "http",
      "description": "Returns a single user.",
      "folder": "UserController",
      "request": {
        "parameters": {
          "path": [
            { "name": "id", "type": "text", "required": true }
          ],
          "query": [
            { "name": "verbose", "type": "text", "required": false, "default": "false" }
          ]
        },
        "body": {
          "mediaType": "application/json",
          "schema": {
            "kind": "object",
            "fields": [
              { "name": "name", "kind": "single", "type": "string", "required": true, "description": "display name" }
            ]
          }
        }
      },
      "response": {
        "mediaType": "application/json",
        "schema": {
          "kind": "object",
          "fields": [
            { "name": "id", "kind": "single", "type": "long", "required": true },
            { "name": "roles", "kind": "array", "items": { "kind": "single", "type": "string" } }
          ]
        }
      }
    }
  ]
}
```

**Endpoint order.** `endpoints` is sorted by `folder`, then `name`, `method` and
`path`; endpoints that belong to no folder come last.

**Parameters** are grouped by location under `request.parameters`:

| Group | Location | Notes |
|-------|----------|-------|
| `path` | path variable | |
| `query` | query string | |
| `header` | request header | headers declared outside the parameter list are merged here |
| `cookie` | cookie | |
| `form` | form field | `type` is `file` for uploads |
| `body` | raw body parameter | separate from the `request.body` schema |

A group with no parameter is omitted. Order within a group is the order the
collector reported. Each parameter carries `name`, `type`, `required`, and —
when the source declares them — `default`, `value`, `description`, `example`
and `enum`.

**Schema** is a tree of nodes, one node per value, shared by request and
response bodies:

| `kind` | Meaning | Keys besides `kind` |
|--------|---------|---------------------|
| `single` | primitive | `type`: `string`, `int`, `long`, `float`, `double`, `boolean`, `null` |
| `ref` | named type left unexpanded | `type`: the type name |
| `object` | object | `fields`: member nodes |
| `array` | array | `items`: element node |
| `map` | map | `key`, `value`: nodes |

A member of an object is the same node plus `name`, and the documentation that
belongs to that member: `required`, `description`, `default`, `demo`, `generic`,
`options`. Optional keys are omitted when empty, so a field is required only
when `required` is `true`.

Object members are sorted by name. The collected model keeps fields in a map, so
declaration order is already lost before a formatter runs; sorting is the only
order that is stable across runs and machines. A type that refers back to itself
terminates as a `ref` node instead of expanding forever.

### YApi

`--formatter yapi` saves the endpoints to a [YApi](https://github.com/YMFE/yapi)
project when it knows the server and the project's token, and prints the
project it saved to, by its id (`project`) and, when YApi gives one, its name
(`projectName`), and what it created, updated or failed to save:

```bash
apilot set yapi.server https://yapi.example.com
apilot set yapi.token <project token>
apilot export ./backend --formatter yapi

# or per run
apilot export ./backend --formatter yapi --params '{"server":"https://yapi.example.com","token":"<project token>"}'
```

Each YApi project has a token of its own, shown in the project's settings in
YApi. To export several projects, set the token of each one as
`yapi.token.<project>`. `<project>` is the name of the project's root
directory, letter case included:

- the directory that is exported, or `--project-root` when it is given;
- for selected files, the project root found for them, which in a multi-module
  build is the topmost aggregator, not the module.

A project's own token takes precedence over `yapi.token`, and a token given
with `--params` over both:

```bash
apilot set yapi.token.order-service <token of the order service's YApi project>
apilot set yapi.token.billing-service <token of the billing service's YApi project>
apilot export ./order-service --formatter yapi
```

A project documented on another YApi server has its server set the same way,
as `yapi.server.<project>`, and needs a token of its own: `yapi.token` is not
sent to a project's own server. `yapi.server` is the server of every project
without one, and a server given with `--params` takes precedence over both:

```bash
apilot set yapi.server.billing-service https://yapi-b.example.com
apilot set yapi.token.billing-service <token of the billing service's project on that server>
```

Without a server or without a token it prints the interfaces in the JSON that
YApi's data import accepts, and a warning says that nothing was saved, with
the `apilot set` command of each setting that is missing: `yapi.server`, the
project's token, or both. Settings are kept in `settings.json`
in the configuration directory (`~/.config/apilot`, or `APILOT_CONFIG_DIR`);
`apilot get yapi.token.<project>` shows a project's token masked.

An interface is matched by path and method, so a second export updates the
first. Interfaces are grouped in categories named after the first line of the
controller's doc comment, or the controller's name, and created on demand; the
title is the first line of the endpoint's doc comment and the rest is its
description. This is how the EasyYapi IntelliJ plugin names them, so exports
from either tool land in the same place.

A project already documented with EasyYapi keeps its rules in
`.easy.api.config`. The YApi formatter reads that file from the project root
and from each module directory, and applies the parts that shape a YApi export:

| Rule | Effect |
|------|--------|
| `json.rule.convert[java.lang.Long]=java.lang.String` | Exports one primitive type as another, e.g. `long` as `string` |
| `mock.[path\|type]=value` | Mocks every schema node whose JSON path (`data.list[].name`) and JSON type match; `*.` matches any parent, `*` any run of characters, and the first matching rule wins |
| `properties.additional=<file or URL>` | Includes another rules file at that point |
| `name=value` and `${name}` | Defines a value and refers to it |

Extra rules files can be named with `--params '{"rules":["path/or/url"]}'`.
Other keys belong to EasyYapi's rule engine and are ignored.

---

## IDE integrations

- VSCode — via the [APilot VSCode extension](https://marketplace.visualstudio.com/items?itemName=tangcent.apilot) (right-click any folder to export)
- JetBrains — see [easy-api](https://github.com/tangcent/easy-api) for the IntelliJ plugin

---

## Extending APilot

APilot has a plugin system. Any binary that speaks the stdin/stdout JSON protocol can be registered as an external collector or formatter — no recompilation needed.

```json
// ~/.config/apilot/plugins.json
{
  "plugins": [
    {
      "name": "rust",
      "type": "collector",
      "command": "apilot-collector-rust"
    }
  ]
}
```

See [docs/plugin-protocol.md](docs/plugin-protocol.md) for the full protocol spec.

---

## Architecture

APilot is a multi-module Go monorepo with a clean three-layer design:

```
apilot-cli  (bundled binary)
  └── api-master  (engine + plugin runtime)
        ├── api-collector-{java,go,node,python}
        └── api-formatter-{markdown,curl,json,postman,yapi}
```

The `api-collector` and `api-formatter` packages define the stable interfaces. Everything else is an implementation. See [docs/architecture.md](docs/architecture.md) for the full breakdown.

---

## Contributing

PRs and issues are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md) to get started.

---

## License

[MIT](LICENSE)
