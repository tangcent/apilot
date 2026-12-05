// Package jaxrs provides JAX-RS specific API extraction.
package jaxrs

import model "github.com/tangcent/apilot/api-model"

// HTTPMethod represents HTTP methods.
type HTTPMethod string

const (
	GET     HTTPMethod = "GET"
	POST    HTTPMethod = "POST"
	PUT     HTTPMethod = "PUT"
	DELETE  HTTPMethod = "DELETE"
	PATCH   HTTPMethod = "PATCH"
	HEAD    HTTPMethod = "HEAD"
	OPTIONS HTTPMethod = "OPTIONS"
)

// EndpointParameter describes a single parameter of a JAX-RS endpoint.
type EndpointParameter struct {
	Name string
	Type string
	// File marks a parameter that is uploaded as file parts: Spring's
	// MultipartFile, or a collection or an array of them. The parser decides it
	// where the type is written, so that the scope of its names is known.
	File         bool
	ParamType    string // path, query, form, header, cookie, body
	Required     bool
	DefaultValue string
	Description  string
	Example      string
	Enum         []string
}

// Endpoint represents a JAX-RS REST endpoint.
type Endpoint struct {
	Path              string
	Method            HTTPMethod
	MethodName        string
	Description       string
	Parameters        []EndpointParameter
	ReturnType        string
	Produces          []string
	Consumes          []string
	ClassName         string
	Package           string
	RequestBodySchema *model.ObjectModel
	ResponseSchema    *model.ObjectModel

	// Deprecated and DeprecationNote report the deprecation of the resource
	// method or its class (see doc.DeprecationOf).
	Deprecated      bool
	DeprecationNote string
}

// Resource represents a JAX-RS resource class with its endpoints.
type Resource struct {
	Name      string
	Package   string
	BasePath  string
	Endpoints []Endpoint
	Produces  []string
	Consumes  []string
	// Description is the resource class's Javadoc.
	Description string
	// FilePath is the file the resource is declared in, as the parser read it.
	FilePath string
}
