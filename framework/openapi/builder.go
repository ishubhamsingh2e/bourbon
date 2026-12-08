// Package openapi provides a code-first OpenAPI 3.1 specification builder and Swagger UI renderer.
package openapi

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"reflect"
	"strings"
	"sync"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/router"
)

// Schema models a JSON Schema subset used by OpenAPI 3.1.
type Schema struct {
	Ref                  string             `json:"$ref,omitempty"`
	Type                 string             `json:"type,omitempty"`
	Format               string             `json:"format,omitempty"`
	Properties           map[string]*Schema `json:"properties,omitempty"`
	Required             []string           `json:"required,omitempty"`
	Items                *Schema            `json:"items,omitempty"`
	AdditionalProperties *Schema            `json:"additionalProperties,omitempty"`
}

// MediaType describes a request or response payload schema.
type MediaType struct {
	Schema *Schema `json:"schema,omitempty"`
}

// Parameter describes an OpenAPI path, query, or header parameter.
type Parameter struct {
	Name     string  `json:"name"`
	In       string  `json:"in"`
	Required bool    `json:"required"`
	Schema   *Schema `json:"schema"`
}

// RequestBody describes an OpenAPI operation request body.
type RequestBody struct {
	Required bool                 `json:"required,omitempty"`
	Content  map[string]MediaType `json:"content"`
}

// SecurityScheme describes an OpenAPI security scheme (e.g., bearerAuth, apiKey).
type SecurityScheme struct {
	Type         string `json:"type"`
	Scheme       string `json:"scheme,omitempty"`
	BearerFormat string `json:"bearerFormat,omitempty"`
	In           string `json:"in,omitempty"`
	Name         string `json:"name,omitempty"`
}

// Components holds reusable schemas and security schemes.
type Components struct {
	Schemas         map[string]*Schema        `json:"schemas,omitempty"`
	SecuritySchemes map[string]SecurityScheme `json:"securitySchemes,omitempty"`
}

// Operation describes an HTTP operation on an API path.
type Operation struct {
	Summary     string              `json:"summary,omitempty"`
	Description string              `json:"description,omitempty"`
	OperationID string              `json:"operationId,omitempty"`
	Tags        []string            `json:"tags,omitempty"`
	Parameters  []Parameter         `json:"parameters,omitempty"`
	RequestBody *RequestBody        `json:"requestBody,omitempty"`
	Responses   map[string]Response `json:"responses"`
}

// Response models an HTTP response definition in OpenAPI 3.1.
type Response struct {
	Description string               `json:"description"`
	Content     map[string]MediaType `json:"content,omitempty"`
}

// Spec represents the top-level OpenAPI 3.1 specification.
type Spec struct {
	OpenAPI    string                          `json:"openapi"`
	Info       Info                            `json:"info"`
	Paths      map[string]map[string]Operation `json:"paths"`
	Components *Components                     `json:"components,omitempty"`
}

// Info models OpenAPI info metadata.
type Info struct {
	Title       string `json:"title"`
	Version     string `json:"version"`
	Description string `json:"description,omitempty"`
}

// SwaggerUIOptions configures asset URLs for SwaggerUIHandler (for self-hosted or airgapped deployments).
type SwaggerUIOptions struct {
	CSSURL string
	JSURL  string
}

// Builder constructs OpenAPI 3.1 documents.
type Builder struct {
	mu   sync.RWMutex
	spec Spec
}

// NewBuilder initializes a new OpenAPI specification builder.
func NewBuilder(title, version, description string) *Builder {
	return &Builder{
		spec: Spec{
			OpenAPI: "3.1.0",
			Info: Info{
				Title:       title,
				Version:     version,
				Description: description,
			},
			Paths: make(map[string]map[string]Operation),
		},
	}
}

// SetVersion overrides the OpenAPI specification version string (e.g. "3.0.3" or "3.1.0").
func (b *Builder) SetVersion(version string) *Builder {
	b.mu.Lock()
	defer b.mu.Unlock()
	if version != "" {
		b.spec.OpenAPI = version
	}
	return b
}

// AddSecurityScheme registers a reusable security scheme under components.securitySchemes.
func (b *Builder) AddSecurityScheme(name string, scheme SecurityScheme) *Builder {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.spec.Components == nil {
		b.spec.Components = &Components{}
	}
	if b.spec.Components.SecuritySchemes == nil {
		b.spec.Components.SecuritySchemes = make(map[string]SecurityScheme)
	}
	b.spec.Components.SecuritySchemes[name] = scheme
	return b
}

// AddRoute registers an endpoint operation into the OpenAPI spec.
func (b *Builder) AddRoute(method, path, summary, description string, responses map[int]string) *Builder {
	b.mu.Lock()
	defer b.mu.Unlock()

	httpMethod := strings.ToLower(method)
	if _, exists := b.spec.Paths[path]; !exists {
		b.spec.Paths[path] = make(map[string]Operation)
	}

	respMap := make(map[string]Response)
	for code, desc := range responses {
		respMap[fmt.Sprintf("%d", code)] = Response{Description: desc}
	}
	if len(respMap) == 0 {
		respMap["200"] = Response{Description: "Successful operation"}
	}

	b.spec.Paths[path][httpMethod] = Operation{
		Summary:     summary,
		Description: description,
		Responses:   respMap,
	}

	return b
}

// RegisterRouter populates OpenAPI paths from any router exposing Routes() without overwriting custom AddRoute entries.
func (b *Builder) RegisterRouter(r any) *Builder {
	provider, ok := r.(interface{ Routes() []router.RouteInfo })
	if !ok {
		return b
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	for _, rt := range provider.Routes() {
		httpMethod := strings.ToLower(rt.Method)
		path := rt.Pattern
		if path == "" {
			path = "/"
		}
		if _, exists := b.spec.Paths[path]; !exists {
			b.spec.Paths[path] = make(map[string]Operation)
		}
		if _, exists := b.spec.Paths[path][httpMethod]; exists {
			continue
		}

		summary := rt.Summary
		if summary == "" {
			summary = fmt.Sprintf("%s %s", strings.ToUpper(rt.Method), path)
		}
		op := Operation{
			Summary:     summary,
			OperationID: rt.Name,
			Tags:        rt.Tags,
			Parameters:  extractPathParameters(path, rt.ParamTypes),
			Responses:   map[string]Response{"200": {Description: "Successful operation"}},
		}
		if rt.RequestType != nil {
			if ref := b.registerTypeSchemaLocked(rt.RequestType); ref != nil {
				op.RequestBody = &RequestBody{
					Required: true,
					Content:  map[string]MediaType{"application/json": {Schema: ref}},
				}
			}
		}
		if rt.ResultType != nil {
			if ref := b.registerTypeSchemaLocked(rt.ResultType); ref != nil {
				op.Responses["200"] = Response{
					Description: "Successful operation",
					Content:     map[string]MediaType{"application/json": {Schema: ref}},
				}
			}
		}
		b.spec.Paths[path][httpMethod] = op
	}
	return b
}

func extractPathParameters(pattern string, paramTypes map[string]string) []Parameter {
	var params []Parameter
	for seg := range strings.SplitSeq(pattern, "/") {
		if len(seg) < 3 || seg[0] != '{' || seg[len(seg)-1] != '}' {
			continue
		}
		name := strings.TrimSuffix(seg[1:len(seg)-1], "...")
		schema := &Schema{Type: "string"}
		if pt, ok := paramTypes[name]; ok {
			switch pt {
			case "int", "int64":
				schema = &Schema{Type: "integer"}
			case "uuid":
				schema = &Schema{Type: "string", Format: "uuid"}
			case "slug":
				schema = &Schema{Type: "string"}
			}
		}
		params = append(params, Parameter{
			Name:     name,
			In:       "path",
			Required: true,
			Schema:   schema,
		})
	}
	return params
}

func (b *Builder) registerTypeSchemaLocked(t reflect.Type) *Schema {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || t.Name() == "" {
		return b.schemaForTypeLocked(t)
	}
	if b.spec.Components == nil {
		b.spec.Components = &Components{}
	}
	if b.spec.Components.Schemas == nil {
		b.spec.Components.Schemas = make(map[string]*Schema)
	}
	name := t.Name()
	if _, exists := b.spec.Components.Schemas[name]; !exists {
		placeholder := &Schema{Type: "object", Properties: make(map[string]*Schema)}
		b.spec.Components.Schemas[name] = placeholder
		*placeholder = *b.structSchemaLocked(t)
	}
	return &Schema{Ref: "#/components/schemas/" + name}
}

func (b *Builder) structSchemaLocked(t reflect.Type) *Schema {
	s := &Schema{Type: "object", Properties: make(map[string]*Schema)}
	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		jsonName := f.Name
		if tag := f.Tag.Get("json"); tag != "" {
			if tag == "-" {
				continue
			}
			if name, _, _ := strings.Cut(tag, ","); name != "" {
				jsonName = name
			}
		}
		s.Properties[jsonName] = b.schemaForTypeLocked(f.Type)
		if vtag := f.Tag.Get("validate"); vtag == "required" || strings.Contains(vtag, "required,") || strings.Contains(vtag, ",required") {
			s.Required = append(s.Required, jsonName)
		}
	}
	return s
}

func (b *Builder) schemaForTypeLocked(t reflect.Type) *Schema {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return &Schema{Type: "string"}
	case reflect.Bool:
		return &Schema{Type: "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return &Schema{Type: "integer"}
	case reflect.Float32, reflect.Float64:
		return &Schema{Type: "number"}
	case reflect.Slice, reflect.Array:
		return &Schema{Type: "array", Items: b.schemaForTypeLocked(t.Elem())}
	case reflect.Map:
		return &Schema{Type: "object", AdditionalProperties: b.schemaForTypeLocked(t.Elem())}
	case reflect.Struct:
		if t.PkgPath() == "time" && t.Name() == "Time" {
			return &Schema{Type: "string", Format: "date-time"}
		}
		if t.Name() != "" {
			return b.registerTypeSchemaLocked(t)
		}
		return b.structSchemaLocked(t)
	default:
		return &Schema{Type: "object"}
	}
}

// BuildJSON exports the OpenAPI spec as formatted JSON.
func (b *Builder) BuildJSON() ([]byte, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return json.MarshalIndent(b.spec, "", "  ")
}

// OpenAPIJSONHandler returns a Bourbon handler func serving the raw openapi.json document.
func (b *Builder) OpenAPIJSONHandler() core.HandlerFunc {
	return func(c *core.Context) error {
		jsonBytes, err := b.BuildJSON()
		if err != nil {
			return err
		}
		return c.Blob(http.StatusOK, "application/json; charset=utf-8", jsonBytes)
	}
}

// SwaggerUIHandler returns an interactive Swagger UI HTML page pointed at specURL.
func (b *Builder) SwaggerUIHandler(specURL string, options ...SwaggerUIOptions) core.HandlerFunc {
	cssURL := "https://unpkg.com/swagger-ui-dist@5/swagger-ui.css"
	jsURL := "https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"
	if len(options) > 0 {
		if options[0].CSSURL != "" {
			cssURL = options[0].CSSURL
		}
		if options[0].JSURL != "" {
			jsURL = options[0].JSURL
		}
	}

	safeTitle := html.EscapeString(b.spec.Info.Title)
	safeCSS := html.EscapeString(cssURL)
	safeJS := html.EscapeString(jsURL)
	urlJSON, _ := json.Marshal(specURL)
	doc := fmt.Sprintf(`<!DOCTYPE html>
<html>
<head>
  <title>%s - Swagger UI</title>
  <link rel="stylesheet" href="%s">
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="%s"></script>
  <script>
    SwaggerUIBundle({
      url: %s,
      dom_id: '#swagger-ui'
    });
  </script>
</body>
</html>`, safeTitle, safeCSS, safeJS, string(urlJSON))

	return func(c *core.Context) error {
		return c.Blob(http.StatusOK, "text/html; charset=utf-8", []byte(doc))
	}
}
