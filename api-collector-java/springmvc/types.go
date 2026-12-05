// Package springmvc provides Spring MVC specific API extraction.
package springmvc

import model "github.com/tangcent/apilot/api-model"

// HTTPMethod represents HTTP methods
type HTTPMethod string

const (
	GET    HTTPMethod = "GET"
	POST   HTTPMethod = "POST"
	PUT    HTTPMethod = "PUT"
	DELETE HTTPMethod = "DELETE"
	PATCH  HTTPMethod = "PATCH"
)

// EndpointParameter represents a parameter in an API endpoint
type EndpointParameter struct {
	Name string
	Type string
	// File marks a parameter that is uploaded as file parts: Spring's
	// MultipartFile, or a collection or an array of them, held by a
	// java.util.Optional or not. The parser decides it where the type is
	// written, so that the scope of its names is known.
	File         bool
	ParamType    string
	Required     bool
	DefaultValue string
	Description  string
	Example      string
	Enum         []string
}

// Endpoint represents a REST API endpoint
type Endpoint struct {
	Path              string
	Method            HTTPMethod
	MethodName        string
	Description       string
	Parameters        []EndpointParameter
	ReturnType        string
	// Consumes and Produces hold the media types the mapping annotation
	// declares (`@PostMapping(consumes = "multipart/form-data")`), resolved
	// to wire media types. Empty when the annotation declares none.
	Consumes          []string
	Produces          []string
	ClassName         string
	Package           string
	RequestBodySchema *model.ObjectModel
	ResponseSchema    *model.ObjectModel

	// Deprecated and DeprecationNote report the deprecation of the handler
	// method or its class (see doc.DeprecationOf).
	Deprecated      bool
	DeprecationNote string
}

// Controller represents a Spring MVC controller with its endpoints
type Controller struct {
	Name      string
	Package   string
	BasePath  string
	Endpoints []Endpoint
	// Description is the controller's Javadoc.
	Description string
	// FilePath is the file the controller is declared in, as the parser read it.
	FilePath string
}
