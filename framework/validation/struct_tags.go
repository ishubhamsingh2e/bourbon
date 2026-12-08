package validation

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// ValidateStruct inspects `validate:"..."` tags on target (struct or pointer to struct)
// and returns validation.Errors for any violated rules.
func ValidateStruct(target any) error {
	if target == nil {
		return nil
	}

	val := reflect.ValueOf(target)
	if val.Kind() == reflect.Pointer {
		if val.IsNil() {
			return nil
		}
		val = val.Elem()
	}
	if val.Kind() != reflect.Struct {
		return nil
	}

	var errs Errors
	ctx := context.Background()
	validateValueStruct(ctx, val, &errs)
	if len(errs) > 0 {
		return errs
	}
	return nil
}

func validateValueStruct(ctx context.Context, val reflect.Value, errs *Errors) {
	typ := val.Type()
	for i := 0; i < val.NumField(); i++ {
		sf := typ.Field(i)
		fv := val.Field(i)
		if !sf.IsExported() {
			continue
		}
		if sf.Anonymous && fv.Kind() == reflect.Struct {
			validateValueStruct(ctx, fv, errs)
			continue
		}

		tag := strings.TrimSpace(sf.Tag.Get("validate"))
		if tag == "" || tag == "-" {
			continue
		}

		fieldName := resolvedFieldName(sf)
		rules := parseTagRules(tag)
		valAny := fv.Interface()
		for _, rule := range rules {
			if err := rule.Validate(ctx, fieldName, valAny); err != nil {
				if fe, ok := err.(FieldError); ok {
					*errs = append(*errs, fe)
				} else {
					*errs = append(*errs, FieldError{
						Field:   fieldName,
						Tag:     "validate",
						Message: err.Error(),
					})
				}
			}
		}
	}
}

func resolvedFieldName(sf reflect.StructField) string {
	for _, key := range []string{"json", "form", "query", "path", "header"} {
		if raw := sf.Tag.Get(key); raw != "" && raw != "-" {
			if name := strings.Split(raw, ",")[0]; name != "" {
				return name
			}
		}
	}
	return strings.ToLower(sf.Name)
}

func parseTagRules(tag string) []Rule {
	parts := strings.Split(tag, ",")
	rules := make([]Rule, 0, len(parts))
	for _, part := range parts {
		token := strings.TrimSpace(part)
		if token == "" {
			continue
		}
		name, arg, hasArg := strings.Cut(token, "=")
		name = strings.ToLower(strings.TrimSpace(name))
		arg = strings.TrimSpace(arg)

		switch name {
		case "required":
			rules = append(rules, Required())
		case "email":
			rules = append(rules, Email())
		case "min":
			if hasArg {
				if n, err := strconv.ParseFloat(arg, 64); err == nil {
					rules = append(rules, Min(n))
				}
			}
		case "max":
			if hasArg {
				if n, err := strconv.ParseFloat(arg, 64); err == nil {
					rules = append(rules, Max(n))
				}
			}
		case "minlen", "min_len":
			if hasArg {
				if n, err := strconv.Atoi(arg); err == nil {
					rules = append(rules, MinLength(n))
				}
			}
		case "maxlen", "max_len":
			if hasArg {
				if n, err := strconv.Atoi(arg); err == nil {
					rules = append(rules, MaxLength(n))
				}
			}
		case "len":
			if hasArg {
				if n, err := strconv.Atoi(arg); err == nil {
					rules = append(rules, Length(n))
				}
			}
		case "in", "oneof":
			if hasArg {
				sep := "|"
				if !strings.Contains(arg, "|") && strings.Contains(arg, " ") {
					sep = " "
				}
				allowed := strings.Split(arg, sep)
				rules = append(rules, In(allowed...))
			}
		case "regex":
			if hasArg {
				rules = append(rules, Regex(arg))
			}
		default:
			rules = append(rules, unsupportedRule{tag: name})
		}
	}
	return rules
}

type unsupportedRule struct {
	tag string
}

func (u unsupportedRule) Validate(_ context.Context, field string, _ any) error {
	return FieldError{
		Field:   field,
		Tag:     u.tag,
		Message: fmt.Sprintf("unknown validation rule %q", u.tag),
	}
}
