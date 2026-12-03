module github.com/tangcent/apilot/api-collector-java

go 1.23

require (
	github.com/tangcent/apilot/api-collector v0.0.0
	github.com/tangcent/apilot/api-docmeta v0.0.0
	github.com/tangcent/apilot/api-model v0.0.0
)

require (
	github.com/mattn/go-pointer v0.0.1 // indirect
	github.com/tree-sitter/go-tree-sitter v0.24.1-0.20251112173626-72007cfc03d1 // indirect
	github.com/tree-sitter/tree-sitter-java v0.23.5 // indirect
)

replace github.com/tangcent/apilot/api-collector => ../api-collector

replace github.com/tangcent/apilot/api-docmeta => ../api-docmeta

replace github.com/tangcent/apilot/api-model => ../api-model
