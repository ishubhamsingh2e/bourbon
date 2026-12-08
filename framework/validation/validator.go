package validation

import (
	"context"
	"reflect"
	"sync"
)

// Rule defines a single field validation constraint.
type Rule interface {
	Validate(ctx context.Context, field string, value any) error
}

// Validator validates input fields and domain models.
type Validator interface {
	Validate(v any) error
}

// SchemaValidator executes declarative validation rules on structured inputs.
type SchemaValidator struct {
	rules map[string][]Rule
}

// New constructs an empty SchemaValidator.
func New() *SchemaValidator {
	return &SchemaValidator{
		rules: make(map[string][]Rule),
	}
}

// Field registers validation rules for a specific field name.
func (v *SchemaValidator) Field(name string, rules ...Rule) *SchemaValidator {
	if _, exists := v.rules[name]; !exists {
		v.rules[name] = make([]Rule, 0, len(rules))
	}
	v.rules[name] = append(v.rules[name], rules...)
	return v
}

// ValidateMap applies all schema rules against a key-value data map.
func (v *SchemaValidator) ValidateMap(ctx context.Context, data map[string]any) error {
	var errs Errors

	for field, rules := range v.rules {
		val := data[field]
		for _, r := range rules {
			if err := r.Validate(ctx, field, val); err != nil {
				if fe, ok := err.(FieldError); ok {
					errs = append(errs, fe)
				} else {
					errs = append(errs, FieldError{
						Field:   field,
						Tag:     "custom",
						Message: err.Error(),
					})
				}
			}
		}
	}

	if len(errs) > 0 {
		return errs
	}
	return nil
}

// Validate converts structs or maps and executes the schema rules.
func (v *SchemaValidator) Validate(target any) error {
	if target == nil {
		return v.ValidateMap(context.Background(), nil)
	}

	if m, ok := target.(map[string]any); ok {
		return v.ValidateMap(context.Background(), m)
	}

	data := structToMap(target)
	return v.ValidateMap(context.Background(), data)
}

type cachedFieldInfo struct {
	index int
	name  string
}

var structFieldCache sync.Map // map[reflect.Type][]cachedFieldInfo

func cachedStructFields(typ reflect.Type) []cachedFieldInfo {
	if cached, ok := structFieldCache.Load(typ); ok {
		return cached.([]cachedFieldInfo)
	}
	fields := make([]cachedFieldInfo, 0, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}
		fields = append(fields, cachedFieldInfo{
			index: i,
			name:  resolvedFieldName(field),
		})
	}
	actual, _ := structFieldCache.LoadOrStore(typ, fields)
	return actual.([]cachedFieldInfo)
}

func structToMap(target any) map[string]any {
	val := reflect.ValueOf(target)
	if val.Kind() == reflect.Pointer {
		if val.IsNil() {
			return map[string]any{}
		}
		val = val.Elem()
	}
	if val.Kind() != reflect.Struct {
		return map[string]any{}
	}

	fields := cachedStructFields(val.Type())
	res := make(map[string]any, len(fields))
	for _, f := range fields {
		res[f.name] = val.Field(f.index).Interface()
	}
	return res
}
