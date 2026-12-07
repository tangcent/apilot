## [0.1.7] - 2026-12-07

### Added
- feat(yapi): save each project with its own token (#267)

### Improved
- docs(readme): no index to build for dependency types from maven-indexer-cli 1.3.0 (#265)

---

## [0.1.6] - 2026-12-06

### Changed
- leave out the endpoints of test sources when exporting a directory

### Fixed
- fix(kotlin): keep the arguments the export reads when the grammar falls back
- fix(skills): align agent skills with the Go workspace (#255)

### Improved
- perf: skip build output when walking Java sources, and walk with WalkDir
- docs(skills): state the test stack without negating the old one (#259)

---

## [0.1.5] - 2026-12-04

### Fixed
- end indexer calls that do not finish (#246)

### Improved
- perf: let tree-sitter allocate with the C library directly (#253)
- perf: parse the Java and Kotlin sources of a project in parallel (#252)
- perf: read dependency classes through one long-running indexer process (#248)
- chore(ci): remove npm publish from release workflow (#244)

---

## [0.1.4] - 2026-11-29

### Added
- feat(java): export enum fields as strings of their constants (#223)
-  pin dependency types to the project's versions, Kotlin included (#201)
- feat(yapi): tag and describe deprecated endpoints as EasyYapi does (#204)
-  give fields documented with @see SomeEnum the enum's values
-  report deprecated endpoints (#204)
- feat(yapi): render descriptions as Markdown and give parameters EasyYapi's examples (#197)
-  add a YApi formatter that reads EasyYapi rules files (#197)
-  select how fields are marked required with --required-fields (#196)
- feat(kotlin): add a Spring MVC collector for Kotlin sources (#171) (#183)
- feat(formatter): add a json formatter for CI assertions (#174)
-  parse validate tag keywords into documentation metadata (#148) (#159)
-  populate Tags and Headers from framework metadata (#140) (#154)
-  resolve record components as DTO fields (#139) (#153)
-  surface dependency type resolution status (#138) (#152)
-  preserve JAX-RS and Feign documentation metadata (#151)
-  surface unresolved types instead of silently falling back (#144)

### Fixed
-  export byte and char arrays as the strings Jackson writes (#235)
-  resolve type names by the scope they are written in (#242)
-  read every declarator of a field and varargs parameters (#233)
- fix(java): export fields declared with an array or qualified type (#231)
-  leave annotations out of the type arguments of a type (#225)
-  build endpoints only for the files selected for export (#222)
- fix(java): read a decompiled Kotlin enum as an enum (#220)
-  resolve binding names written as constants (#216)
- fix(java): keep the arguments of a generic type argument (#212)
- fix(java): bump the parser cache schema for new doc fields
-  treat parameters Spring may leave empty as optional
- fix(java): resolve an upper-bounded wildcard to its bound
- fix(java): keep RawJavaDoc on enum classes after merging main
- fix(kotlin): recover from grammar errors instead of aborting the collection (#188) (#193)
-  keep paragraph breaks in doc comments (#202)
-  keep enum handling to the binding view (#190)
- fix(yapi): report upload results, redact token in errors, keep enum pick mocks
-  match required-field annotations by qualified name
-  address review of implicit Spring MVC binding (#190)
-  do not count JetBrains @NotNull as a constraint (#196)
- fix(kotlin): collect the Java and Kotlin sources of a mixed tree together (#189) (#194)
- fix(kotlin): clean property and class KDoc before export (#187) (#192)
- fix(kotlin): accept use-site targets that cannot change the exported name (#186) (#191)
-  bind Spring MVC parameters without a binding annotation as Spring does (#190)
- fix(markdown): identify the document, order fields as declared, and make headings unique (#170) (#182)
- fix(formatter): export the parameter type and the declared media types (#169) (#181)
- fix(java): derive response properties from getters exposed under Jackson (#168) (#180)
- fix(java): export an open wildcard argument as an object, filled from the method body (#167) (#179)
- fix(java): keep the parameter name on scalar and raw-collection request bodies (#166) (#178)
- fix(java): resolve simple type names by compilation unit, import, then package (#165) (#177)
-  recover the JAX-RS response payload from the method body (#164) (#176)
-  unwrap reactor publishers in the Java type resolver (#163) (#175)
- fix(cli): fail the run when a collection yields no endpoints (#161) (#173)
-  widen pydantic model and Field descriptor detection (#147) (#158)
-  keep plain defaults on annotated pydantic fields (#146) (#157)
-  stop claiming Kotlin support in the java collector (#142) (#156)
-  keep final instance fields during type resolution (#141) (#155)

### Changed
- refactor(kotlin): describe enum values where they are used (#207)
-  share documentation-metadata extraction across collectors (#145)

### Improved
- enhance: look up @see enums in the project's dependencies (#218)
- chore: unify AI agent instructions and define git conventions (#214)
- docs(readme): fix Codecov badge to follow default branch (#185)
- chore(skills): move .agent to .agents for native discovery (#184)
- test: declare documentation metadata in samples (#149) (#160)
- test: assert exported output with golden files (#150)

---

## [0.1.3] - 2026-06-23

### Added
-  enhance samples with 10+ controllers, generic bases, and complex DTOs
-  add export dialog for per-export formatter and destination
-  export spring mvc documentation comments
-  add pip dependency resolver for Python site-packages model resolution (#123) (#128)
-  resolve dependency structs from Go module cache (#122) (#127)
-  resolve types from node_modules .d.ts files for complete API schemas (#126)
-  add DependencyResolver (#125)
- feat(java): wire maven-indexer-cli into TypeResolver for dependency class resolution (#124)
-  support file-level and method-level API export (#118)
-  per-project Postman workspace/collection binding with smart mode detection (#116)

### Fixed
-  support swagger2 api params
-  correct archive arch/platform naming in plugin-package.sh (#129)

### Improved
- chore: normalize archived java doc spec
- chore: archive java doc export change
- chore: mark java doc export verified
- chore: record java doc export verification
- ci: fix fork-PR workflow permissions (#131)
- doc: remove outdated research, POC results, and completed spec docs
- chore: correct changelog line number comparison

---

## [0.1.2] - 2026-04-26

### Added
-  enhance markdown formatter with detailed API export (#113)
-  enhance postman formatter to parse detailed API information (#112)
- feat(flask): add detailed request/response type resolution (#111)
-  add DRF serializer type resolution for Django parser (#110)
- feat(fastapi): add detailed request/response type resolution for Python FastAPI (#109)
-  add detailed request/response type resolution to NestJS parser (#108)
-  add detailed request/response type resolution for Fastify parser (#107)
-  add detailed request/response type resolution for Express TypeScript (#106)
-  add detailed request/response type resolution for Go Fiber (#105)
-  add detailed request/response type resolution for Go Echo (#104)
-  add Go struct type resolution to Gin parser (#103)
-  resolve jaxrs request and response schemas (#101)
- feat(ci): enhance release workflows and scripts

### Fixed
-  improve Java type resolution and CLI flag handling for markdown export (#114)
-  resolve feign request and response schemas (#102)
-  resolve inherited Java model fields (#100)

### Changed
-  make TypeResolver framework-agnostic (#99)

### Improved
- docs: update readme and add skill documentation
- release: cli v0.1.1

---

## [0.1.1] - 2026-04-19

### Added
- feat(ci): enhance release workflows and scripts
- feat(vscode): implement VSCode extension with tests and CI (#33, #35, #36, #37) (#82)
-  implement maven-indexer-cli dependency resolver (#19) (#80)
-  add integration tests for Node collector wiring (#25) (#78)
-  implement NestJS decorator parser for API endpoint collection (#77)
-  implement Express route parser using tree-sitter-javascript (#22) (#75)
-  implement Fastify route parser using tree-sitter-javascript (#23) (#76)
-  add unit tests for Python collector Collect() (#30) (#74)
-  implement Flask route parser (#28) (#73)
-  implement Django REST Framework parser (#27) (#72)
-  implement FastAPI route parser (#71)
-  add settings management and Postman API client (#69)
- feat(java-parser): Phase 3-4 JAX-RS + Feign parsers, parser refactor (#68)
-  add integration tests with sample projects and separate workflow (#65)
- feat(java-parser): Phase 0-2 实现 + 线程安全修复 (#66)
-  add path params and response examples to Postman formatter (#63)
- feat(curl): add path param substitution and form param support (#31) (#62)
-  wire Gin/Echo/Fiber parsers into Collect() and add unit tests (#14) (#60)
-  implement Fiber route parser using go/ast (#13) (#59)
-  implement Echo route parser using go/ast (#12) (#58)
-  implement Gin route parser using go/ast (#57)
-  implement --help output and integration tests for apilot-cli (#56)
-  add build.Version / build.Date ldflags wiring (#51)
-  add npm wrapper, goreleaser config, scripts, and update CI workflows for Go
-  initial APilot project setup migrated from easy-api

### Fixed
-  support Netflix Feign interfaces without @FeignClient annotation (#81)
-  improve test scripts with better error handling and debugging (#67)

### Changed
-  extract api-model module and replace FormatOptions with typed Params (#54)
-  rename api-collector-support-* to api-collector-* and fix formater typo to formatter

### Improved
- docs: add Node.js/TypeScript parsing strategy research notes (#21) (#79)
- chore: split integration tests by framework using matrix strategy (#70)
- test: add tests for scripts/install.js across all platforms (#64)
- [api-formatter-markdown] Implement simple and detailed templates (#61)
- docs: mark issues #3, #4, #6, #7 as completed in todo.md (#55)
- chore(npm): add .npmignore to keep published package lean (#40) (#53)
- chore: move skills under .agent and add init script (#52)
- docs: fix CI table, config dir, and binary name in architecture.md (#50)
- doc: add contributing-formatters and contributing-collectors guides (#49)
- docs: add implementation todo list
- Initial commit

---

# APilot Changelog

## Unreleased

- fix(markdown): export the parameter type and the declared media types (#169)
  - Query, Path Params and Headers tables carry a `type` column, mirroring Form, so a `Long id` is distinguishable from a `String id` (Java collectors propagate the declared type; other collectors leave the cell empty rather than guessing)
  - `Content-Type` (`@Consumes`) and `Accept` (`@Produces`) render near the method when the source declares them; `MediaType.*` constant references resolve to wire media types
  - `MultipartFile` parameters export under Form with `type: file` instead of Query, and `@RequestPart` is recognized as a form part
  - The JSON formatter exposes `typeName` plus `consumes`/`produces` for CI gates; `ApiParameter`/`ApiEndpoint` gain the matching fields
  - Output changes for every project with parameters: committed exports need a refresh (golden files updated)
- Initial release — migrated from [easy-api](https://github.com/tangcent/easy-api) Go engine layer
- Renamed project to APilot
- Added support for Java (Spring MVC, JAX-RS, Feign), Go (Gin, Echo, Fiber), Node.js (Express, Fastify, NestJS), Python (FastAPI, Django REST, Flask)
- Output formats: Markdown, cURL, Postman Collection v2.1
- VSCode extension with bundled binary support
- External plugin system via stdin/stdout JSON protocol
