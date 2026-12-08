package validation

import (
	"reflect"
	"strconv"
	"strings"
)

// FieldSchema describes portable validation constraints for a struct field,
// suitable for OpenAPI or client-side form generation.
type FieldSchema struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Required bool     `json:"required,omitempty"`
	Format   string   `json:"format,omitempty"`
	MinLen   *int     `json:"minLen,omitempty"`
	MaxLen   *int     `json:"maxLen,omitempty"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	OneOf    []string `json:"oneOf,omitempty"`
}

// ExportFieldSchemas extracts FieldSchema metadata from a struct or pointer to struct.
func ExportFieldSchemas(target any) []FieldSchema {
	if target == nil {
		return nil
	}
	t := reflect.TypeOf(target)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}

	out := make([]FieldSchema, 0, t.NumField())
	for i := range t.NumField() {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		name := resolvedFieldName(sf)
		if name == "-" {
			continue
		}
		fs := FieldSchema{
			Name: name,
			Type: schemaTypeName(sf.Type),
		}
		if tag := strings.TrimSpace(sf.Tag.Get("validate")); tag != "" && tag != "-" {
			applyTagToSchema(&fs, tag)
		}
		out = append(out, fs)
	}
	return out
}

func schemaTypeName(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "integer"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Slice, reflect.Array:
		return "array"
	default:
		return "object"
	}
}

func applyTagToSchema(fs *FieldSchema, tag string) {
	for part := range strings.SplitSeq(tag, ",") {
		part = strings.TrimSpace(part)
		key, arg, hasArg := strings.Cut(part, "=")
		switch key {
		case "required":
			fs.Required = true
		case "email", "uuid", "url":
			fs.Format = key
		case "min":
			if !hasArg {
				continue
			}
			if fs.Type == "string" || fs.Type == "array" {
				if n, err := strconv.Atoi(arg); err == nil {
					fs.MinLen = &n
				}
			} else if f, err := strconv.ParseFloat(arg, 64); err == nil {
				fs.Min = &f
			}
		case "max":
			if !hasArg {
				continue
			}
			if fs.Type == "string" || fs.Type == "array" {
				if n, err := strconv.Atoi(arg); err == nil {
					fs.MaxLen = &n
				}
			} else if f, err := strconv.ParseFloat(arg, 64); err == nil {
				fs.Max = &f
			}
		case "oneof":
			if hasArg {
				fs.OneOf = strings.Fields(arg)
			}
		}
	}
}

// StructBinder binds type-safe struct field pointers to SchemaValidator rules.
type StructBinder[T any] struct {
	schema *SchemaValidator
	addrs  map[uintptr]string
}

// Field registers validation rules using a pointer to a field on the prototype struct T.
func (b *StructBinder[T]) Field(fieldPtr any, rules ...Rule) *StructBinder[T] {
	ptr := reflect.ValueOf(fieldPtr).Pointer()
	if name, ok := b.addrs[ptr]; ok {
		b.schema.Field(name, rules...)
	}
	return b
}

// For constructs a SchemaValidator for struct type T using compile-time checked field pointers.
func For[T any](configure func(b *StructBinder[T], m *T)) *SchemaValidator {
	var proto T
	rv := reflect.ValueOf(&proto).Elem()
	typ := rv.Type()
	addrs := make(map[uintptr]string, typ.NumField())
	for i := range typ.NumField() {
		sf := typ.Field(i)
		if !sf.IsExported() {
			continue
		}
		addrs[rv.Field(i).Addr().Pointer()] = resolvedFieldName(sf)
	}
	binder := &StructBinder[T]{
		schema: New(),
		addrs:  addrs,
	}
	configure(binder, &proto)
	return binder.schema
}
