// Package feign provides Feign client specific API extraction.
package feign

import model "github.com/tangcent/apilot/api-model"

// HTTPMethod represents HTTP methods.
type HTTPMethod string

const (
	GET    HTTPMethod = "GET"
	POST   HTTPMethod = "POST"
	PUT    HTTPMethod = "PUT"
	DELETE HTTPMethod = "DELETE"
	PATCH  HTTPMethod = "PATCH"
)

// EndpointParameter describes a single parameter of a Feign endpoint.
type EndpointParameter struct {
	Name string
	Type string
	// File marks a parameter that is uploaded as file parts: Spring's
	// MultipartFile, or a collection or an array of them. The parser decides it
	// where the type is written, so that the scope of its names is known.
	File         bool
	ParamType    string // path, query, body, header, form
	Required     bool
	DefaultValue string
	Description  string
	Example      string
	Enum         []string
}

// Endpoint represents a Feign client endpoint.
type Endpoint struct {
	Path              string
	Method            HTTPMethod
	MethodName        string
	Description       string
	Parameters        []EndpointParameter
	ReturnType        string
	ClassName         string
	Package           string
	RequestBodySchema *model.ObjectModel
	ResponseSchema    *model.ObjectModel

	// Deprecated and DeprecationNote report the deprecation of the client
	// method or its interface (see doc.DeprecationOf).
	Deprecated      bool
	DeprecationNote string
}

// FeignClient represents a Feign client interface with its endpoints.
type FeignClient struct {
	Name        string
	Package     string
	ServiceName string // from @FeignClient(name = "...")
	URL         string // from @FeignClient(url = "...")
	Endpoints   []Endpoint
	// FilePath is the file the client is declared in, as the parser read it.
	FilePath string
}
