// Package feign parses Feign client interfaces for API endpoints.
package feign

import (
	"strings"

	collector "github.com/tangcent/apilot/api-collector"
	javadoc "github.com/tangcent/apilot/api-collector-java/doc"
	"github.com/tangcent/apilot/api-collector-java/parser"
	"github.com/tangcent/apilot/api-collector-java/resolver"
)

// Parser extracts Feign client endpoints from parsed Java classes.
type Parser struct {
	dependencyResolver resolver.DependencyResolver
	collectorDepResolver collector.DependencyResolver
	unresolved           *collector.UnresolvedSet
	requiredFields       string
	selection            *collector.FileSelection
}

// NewParser creates a new Feign client parser.
func NewParser() *Parser {
	return &Parser{}
}

func (p *Parser) SetDependencyResolver(dr resolver.DependencyResolver) {
	p.dependencyResolver = dr
}

func (p *Parser) SetCollectorDependencyResolver(cdr collector.DependencyResolver) {
	p.collectorDepResolver = cdr
}

// SetUnresolved attaches a shared sink collecting types the resolver could not
// expand. Optional; type resolution behaviour is unchanged without it.
func (p *Parser) SetUnresolved(u *collector.UnresolvedSet) {
	p.unresolved = u
}

// SetRequiredFields selects how resolved fields are marked required: one of
// collector.RequiredFieldsDefault or collector.RequiredFieldsConstraints.
func (p *Parser) SetRequiredFields(mode string) {
	p.requiredFields = mode
}

// SetSelection limits ExtractClients to the clients declared in the selected
// files. The type table still holds every class of the parse results, so a
// selected client resolves types declared anywhere in the project, but nothing
// is extracted or resolved for a client outside the selection. Optional; a nil
// selection extracts every client.
func (p *Parser) SetSelection(selection *collector.FileSelection) {
	p.selection = selection
}

// ExtractClients extracts Feign clients from parse results.
// It supports both Spring Cloud OpenFeign (Spring MVC annotations) and
// Netflix Feign (@RequestLine annotations).
func (p *Parser) ExtractClients(results []parser.ParseResult) []FeignClient {
	typeResolver := resolver.NewTypeResolver(flattenClasses(results))
	if p.dependencyResolver != nil {
		typeResolver.SetDependencyResolver(p.dependencyResolver)
	} else if p.collectorDepResolver != nil {
		typeResolver.SetCollectorDependencyResolver(p.collectorDepResolver)
	}
	typeResolver.SetUnresolved(p.unresolved)
	typeResolver.SetRequiredFields(p.requiredFields)

	var clients []FeignClient
	for _, result := range results {
		if result.Error != nil {
			continue
		}
		for _, class := range result.Classes {
			if !p.selection.Contains(class.FilePath) {
				continue
			}
			if client := p.extractClient(class, typeResolver); client != nil {
				clients = append(clients, *client)
			}
		}
	}
	return clients
}

func flattenClasses(results []parser.ParseResult) []parser.Class {
	var classes []parser.Class
	for _, result := range results {
		if result.Error != nil {
			continue
		}
		classes = append(classes, result.Classes...)
	}
	return classes
}

// buildTypeBindings binds the type parameters of class's superclass to the
// arguments of its extends clause. bindings binds the type parameters of class
// itself, for an argument that mentions them. Each argument is spelled so that
// the superclass, which resolves it in its own scope, reads the type class
// named (see TypeResolver.SuperClassBindings).
func buildTypeBindings(class parser.Class, bindings map[string]string, typeResolver *resolver.TypeResolver) map[string]string {
	if class.SuperClass == "" {
		return nil
	}

	superClass, found := typeResolver.Supertype(class, class.SuperClass)
	if !found {
		return nil
	}

	return typeResolver.SuperClassBindings(class, superClass, bindings)
}

func (p *Parser) extractClient(class parser.Class, typeResolver *resolver.TypeResolver) *FeignClient {
	ann := findAnnotation(class.Annotations, "FeignClient")
	if ann != nil {
		name := ann.Params["name"]
		if name == "" {
			name = ann.Params["value"]
		}

		typeBindings := buildTypeBindings(class, nil, typeResolver)

		var endpoints []Endpoint
		for _, method := range class.Methods {
			if ep := p.extractEndpoint(method, class, class, typeResolver, typeBindings); ep != nil {
				endpoints = append(endpoints, *ep)
			}
		}

		inheritedEndpoints := p.extractInheritedEndpoints(class, typeResolver, typeBindings)
		endpoints = append(endpoints, inheritedEndpoints...)

		return &FeignClient{
			Name:        class.Name,
			Package:     class.Package,
			ServiceName: name,
			URL:         ann.Params["url"],
			Endpoints:   endpoints,
			FilePath:    class.FilePath,
		}
	}

	if class.IsInterface && p.hasRequestLineMethods(class) {
		typeBindings := buildTypeBindings(class, nil, typeResolver)

		var endpoints []Endpoint
		for _, method := range class.Methods {
			if ep := p.extractEndpoint(method, class, class, typeResolver, typeBindings); ep != nil {
				endpoints = append(endpoints, *ep)
			}
		}

		inheritedEndpoints := p.extractInheritedEndpoints(class, typeResolver, typeBindings)
		endpoints = append(endpoints, inheritedEndpoints...)

		if len(endpoints) > 0 {
			return &FeignClient{
				Name:      class.Name,
				Package:   class.Package,
				Endpoints: endpoints,
				FilePath:  class.FilePath,
			}
		}
	}

	return nil
}

// extractInheritedEndpoints extracts the endpoints class inherits. typeBindings
// binds the type parameters of class's superclass; the endpoints of that
// superclass resolve their types with it, and its own superclass is bound in
// turn from what the extends clause of the superclass says.
func (p *Parser) extractInheritedEndpoints(class parser.Class, typeResolver *resolver.TypeResolver, typeBindings map[string]string) []Endpoint {
	if class.SuperClass == "" {
		return nil
	}

	superClass, found := typeResolver.Supertype(class, class.SuperClass)
	if !found {
		return nil
	}

	var inherited []Endpoint
	for _, method := range superClass.Methods {
		if p.isMethodOverridden(method.Name, class) {
			continue
		}
		// The method is declared in the superclass's compilation unit, so its
		// parameter and return types resolve in that unit's scope.
		if ep := p.extractEndpoint(method, class, superClass, typeResolver, typeBindings); ep != nil {
			inherited = append(inherited, *ep)
		}
	}

	grandparentBindings := buildTypeBindings(superClass, typeBindings, typeResolver)
	grandparentEndpoints := p.extractInheritedEndpoints(superClass, typeResolver, grandparentBindings)
	inherited = append(inherited, grandparentEndpoints...)

	return inherited
}

func (p *Parser) isMethodOverridden(methodName string, class parser.Class) bool {
	for _, m := range class.Methods {
		if m.Name == methodName {
			return true
		}
	}
	return false
}

func (p *Parser) hasRequestLineMethods(class parser.Class) bool {
	for _, method := range class.Methods {
		if findAnnotation(method.Annotations, "RequestLine") != nil {
			return true
		}
	}
	return false
}

// extractEndpoint builds one endpoint. class names the owner of the endpoint;
// source is the class whose declaration carries the method, which is the
// superclass for inherited endpoints and supplies the scope its types resolve
// in.
func (p *Parser) extractEndpoint(method parser.Method, class, source parser.Class, typeResolver *resolver.TypeResolver, typeBindings map[string]string) *Endpoint {
	if ep := p.extractSpringStyleEndpoint(method, class, source, typeResolver, typeBindings); ep != nil {
		return ep
	}
	return p.extractRequestLineEndpoint(method, class, source, typeResolver, typeBindings)
}

func (p *Parser) extractSpringStyleEndpoint(method parser.Method, class, source parser.Class, typeResolver *resolver.TypeResolver, typeBindings map[string]string) *Endpoint {
	httpMethod, methodPath := p.extractSpringMappingInfo(method.Annotations)
	if httpMethod == "" {
		return nil
	}

	var params []EndpointParameter
	var requestBodyType string
	for _, param := range method.Parameters {
		if ep := p.extractSpringParameter(param, method.JavaDocParams, source, typeResolver); ep != nil {
			ep.File = typeResolver.IsMultipartFile(source, param.Type)
			params = append(params, *ep)
			if ep.ParamType == "body" {
				requestBodyType = param.Type
			}
		}
	}

	endpoint := &Endpoint{
		Path:        methodPath,
		Method:      httpMethod,
		MethodName:  method.Name,
		Description: javadoc.EndpointDescription(method.Annotations, method.JavaDoc),
		Parameters:  params,
		ReturnType:  method.ReturnType,
		ClassName:   class.Name,
		Package:     class.Package,
	}
	deprecation := javadoc.EndpointDeprecation(
		javadoc.DeprecationOf(method.Annotations, method.RawJavaDoc),
		javadoc.DeprecationOf(source.Annotations, source.RawJavaDoc),
		javadoc.DeprecationOf(class.Annotations, class.RawJavaDoc),
	)
	endpoint.Deprecated, endpoint.DeprecationNote = deprecation.Deprecated, deprecation.Note

	if requestBodyType != "" {
		endpoint.RequestBodySchema = typeResolver.ResolveFrom(source, requestBodyType, typeBindings)
	}

	if method.ReturnType != "" && !typeResolver.IsVoid(source, method.ReturnType) {
		// A ResponseEntity<T> wrapper is unwrapped by the type resolver, the
		// same way it handles a reactor publisher.
		endpoint.ResponseSchema = typeResolver.ResolveFrom(source, method.ReturnType, typeBindings)
	}

	return endpoint
}

func (p *Parser) extractSpringMappingInfo(annotations []parser.Annotation) (HTTPMethod, string) {
	for _, ann := range annotations {
		switch ann.Name {
		case "GetMapping":
			return GET, extractSpringPath(ann)
		case "PostMapping":
			return POST, extractSpringPath(ann)
		case "PutMapping":
			return PUT, extractSpringPath(ann)
		case "DeleteMapping":
			return DELETE, extractSpringPath(ann)
		case "PatchMapping":
			return PATCH, extractSpringPath(ann)
		case "RequestMapping":
			return extractSpringRequestMappingMethod(ann), extractSpringPath(ann)
		}
	}
	return "", ""
}

func extractSpringPath(ann parser.Annotation) string {
	if v, ok := ann.Params["value"]; ok {
		return normalizePath(v)
	}
	if v, ok := ann.Params["path"]; ok {
		return normalizePath(v)
	}
	return ""
}

func extractSpringRequestMappingMethod(ann parser.Annotation) HTTPMethod {
	if method, ok := ann.Params["method"]; ok {
		method = strings.TrimPrefix(method, "RequestMethod.")
		switch method {
		case "GET":
			return GET
		case "POST":
			return POST
		case "PUT":
			return PUT
		case "DELETE":
			return DELETE
		case "PATCH":
			return PATCH
		}
	}
	return GET
}

// extractSpringParameter resolves the Spring MVC binding of a Feign method
// parameter and layers any documented metadata on top of it.
func (p *Parser) extractSpringParameter(param parser.Parameter, methodJavaDocParams map[string]string, source parser.Class, typeResolver *resolver.TypeResolver) *EndpointParameter {
	paramType, required := detectSpringParameterType(param.Annotations)
	if paramType == "" {
		// SpringMvcContract binds a parameter with no Spring annotation as the
		// body, the same way the default contract does: a scalar payload is a
		// body too, and dropping it exported the endpoint without a request.
		if isRequestTarget(source, typeResolver, param.Type) {
			return nil
		}
		paramType, required = "body", true
	}
	ep := documentedParameter(param, methodJavaDocParams, paramType, required, "RequestParam")
	// The header name on the wire comes from the annotation, not the Java
	// parameter name: @RequestHeader("Authorization") String auth binds the
	// Authorization header.
	if ep.ParamType == "header" {
		if name := parser.ExplicitAnnotationName(param.Annotations, "RequestHeader"); name != "" {
			ep.Name = name
		}
	}
	return ep
}

// detectSpringParameterType maps Spring MVC binding annotations to a canonical
// location and the required flag the annotations imply. An empty location means
// the parameter carries no Spring binding annotation, which Feign reads as the
// request body rather than as nothing at all.
func detectSpringParameterType(annotations []parser.Annotation) (string, bool) {
	for _, ann := range annotations {
		switch ann.Name {
		case "PathVariable":
			return "path", true
		case "RequestParam":
			required := true
			if r, ok := ann.Params["required"]; ok {
				required = r != "false"
			}
			return "query", required
		case "RequestBody":
			return "body", true
		case "RequestHeader":
			return "header", true
		case "RequestPart":
			// A part of a multipart request is a form field, never a query
			// argument.
			return "form", true
		case "SpringQueryMap":
			return "body", true
		}
	}
	return "", false
}

// documentedParameter applies JavaDoc and Swagger metadata to a parameter
// already resolved to a location. defaultValueAnn names the annotation carrying
// a native default value, which also relaxes the required flag.
func documentedParameter(param parser.Parameter, methodJavaDocParams map[string]string, paramType string, required bool, defaultValueAnn string) *EndpointParameter {
	paramJavaDoc := param.JavaDoc
	if paramJavaDoc == "" && methodJavaDocParams != nil {
		paramJavaDoc = methodJavaDocParams[param.Name]
	}
	doc := javadoc.ParameterDocumentation(param.Annotations, paramJavaDoc)

	ep := &EndpointParameter{
		Name:        param.Name,
		Type:        param.Type,
		ParamType:   paramType,
		Required:    required,
		Description: doc.Description,
		Example:     doc.Example,
		Enum:        doc.Enum,
	}

	if defaultValueAnn != "" {
		if value := annotationValue(param.Annotations, defaultValueAnn, "defaultValue"); value != "" {
			ep.DefaultValue = value
			ep.Required = false
		}
	}
	if doc.Default != "" {
		ep.DefaultValue = doc.Default
	}
	if doc.Required != nil {
		ep.Required = *doc.Required
	}

	return ep
}

func annotationValue(annotations []parser.Annotation, annName, key string) string {
	for _, ann := range annotations {
		if ann.Name == annName {
			return strings.Trim(ann.Params[key], "\"'")
		}
	}
	return ""
}

func (p *Parser) extractRequestLineEndpoint(method parser.Method, class, source parser.Class, typeResolver *resolver.TypeResolver, typeBindings map[string]string) *Endpoint {
	ann := findAnnotation(method.Annotations, "RequestLine")
	if ann == nil {
		return nil
	}

	httpMethod, methodPath := parseRequestLine(ann.Params["value"])

	var params []EndpointParameter
	var requestBodyType string
	for _, param := range method.Parameters {
		if ep := p.extractFeignParam(param, methodPath, method.JavaDocParams, source, typeResolver); ep != nil {
			ep.File = typeResolver.IsMultipartFile(source, param.Type)
			params = append(params, *ep)
			if ep.ParamType == "body" {
				requestBodyType = param.Type
			}
		}
	}

	endpoint := &Endpoint{
		Path:        methodPath,
		Method:      httpMethod,
		MethodName:  method.Name,
		Description: javadoc.EndpointDescription(method.Annotations, method.JavaDoc),
		Parameters:  params,
		ReturnType:  method.ReturnType,
		ClassName:   class.Name,
		Package:     class.Package,
	}
	deprecation := javadoc.EndpointDeprecation(
		javadoc.DeprecationOf(method.Annotations, method.RawJavaDoc),
		javadoc.DeprecationOf(source.Annotations, source.RawJavaDoc),
		javadoc.DeprecationOf(class.Annotations, class.RawJavaDoc),
	)
	endpoint.Deprecated, endpoint.DeprecationNote = deprecation.Deprecated, deprecation.Note

	if requestBodyType != "" {
		endpoint.RequestBodySchema = typeResolver.ResolveFrom(source, requestBodyType, typeBindings)
	}

	if method.ReturnType != "" && !typeResolver.IsVoid(source, method.ReturnType) {
		endpoint.ResponseSchema = typeResolver.ResolveFrom(source, method.ReturnType, typeBindings)
	}

	return endpoint
}

// parseRequestLine parses a value like "GET /users/{id}" into method and path.
// Returns GET with empty path for malformed input.
func parseRequestLine(value string) (HTTPMethod, string) {
	value = strings.TrimSpace(value)
	parts := strings.SplitN(value, " ", 2)
	if len(parts) != 2 {
		return GET, ""
	}
	methodPath := normalizePath(parts[1])
	switch parts[0] {
	case "GET":
		return GET, methodPath
	case "POST":
		return POST, methodPath
	case "PUT":
		return PUT, methodPath
	case "DELETE":
		return DELETE, methodPath
	case "PATCH":
		return PATCH, methodPath
	default:
		return GET, methodPath
	}
}

func (p *Parser) extractFeignParam(param parser.Parameter, methodPath string, methodJavaDocParams map[string]string, source parser.Class, typeResolver *resolver.TypeResolver) *EndpointParameter {
	ann := findAnnotation(param.Annotations, "Param")
	if ann == nil {
		// Feign binds an unannotated parameter as the request body whatever its
		// type, not only when the type is a DTO: a String callback payload is a
		// body too, and dropping it exported the endpoint without a request at
		// all. Feign rejects a second unannotated parameter, so at most one
		// parameter reaches this branch as the body.
		if isRequestTarget(source, typeResolver, param.Type) {
			return nil
		}
		return documentedParameter(param, methodJavaDocParams, "body", true, "")
	}
	name := ann.Params["value"]
	if name == "" {
		name = param.Name
	}
	paramType := "query"
	pathPart := methodPath
	if idx := strings.Index(methodPath, "?"); idx >= 0 {
		pathPart = methodPath[:idx]
	}
	if strings.Contains(pathPart, "{"+name+"}") {
		paramType = "path"
	}
	// Documentation sources address the Java identifier, so resolve them with
	// param.Name and only then expose the @Param alias.
	ep := documentedParameter(param, methodJavaDocParams, paramType, paramType == "path", "")
	ep.Name = name
	return ep
}

// isRequestTarget reports whether a parameter supplies the target URI of the
// call rather than the body. Feign accepts an unannotated URI argument that
// overrides the client url, and that argument is not part of the payload.
func isRequestTarget(source parser.Class, typeResolver *resolver.TypeResolver, typ string) bool {
	if typ == "" {
		return true
	}
	return typeResolver.IsClass(source, typ, "java.net.URI")
}

func findAnnotation(annotations []parser.Annotation, name string) *parser.Annotation {
	for i := range annotations {
		if annotations[i].Name == name {
			return &annotations[i]
		}
	}
	return nil
}

func normalizePath(s string) string {
	s = strings.Trim(s, "\"'")
	if s != "" && !strings.HasPrefix(s, "/") {
		s = "/" + s
	}
	return s
}
