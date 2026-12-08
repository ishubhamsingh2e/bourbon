package validation_test

import (
	"testing"

	"github.com/ishubhamsingh2e/bourbon/framework/core"
	"github.com/ishubhamsingh2e/bourbon/framework/validation"
)

type sampleUser struct {
	Email *string  `json:"email" validate:"required,email"`
	Tags  []string `json:"tags" validate:"required,min=1"`
	Role  string   `json:"role" validate:"oneof=admin member"`
}

func TestRequiredHandlesTypedNilAndSlices(t *testing.T) {
	var nilPtr *string
	u := sampleUser{
		Email: nilPtr,
		Tags:  []string{},
		Role:  "admin",
	}
	err := validation.ValidateStruct(&u)
	if err == nil {
		t.Fatalf("expected validation error for typed nil pointer and empty slice")
	}
	verrs, ok := err.(validation.Errors)
	if !ok || len(verrs) < 2 {
		t.Fatalf("expected >= 2 validation.Errors, got %#v", err)
	}
}

func TestForPointerBindingAndExportFieldSchemas(t *testing.T) {
	schema := validation.For(func(b *validation.StructBinder[sampleUser], m *sampleUser) {
		b.Field(&m.Role, validation.Required())
	})
	if err := schema.Validate(sampleUser{Role: ""}); err == nil {
		t.Fatalf("expected required error for empty Role via validation.For")
	}
	if err := schema.Validate(sampleUser{Role: "member"}); err != nil {
		t.Fatalf("unexpected error for valid Role: %v", err)
	}

	schemas := validation.ExportFieldSchemas(sampleUser{})
	if len(schemas) != 3 {
		t.Fatalf("expected 3 field schemas, got %d", len(schemas))
	}
	if schemas[0].Name != "email" || !schemas[0].Required || schemas[0].Format != "email" {
		t.Fatalf("unexpected email schema: %+v", schemas[0])
	}
	if schemas[2].Name != "role" || len(schemas[2].OneOf) != 2 {
		t.Fatalf("unexpected role schema: %+v", schemas[2])
	}

	// Verify core.WithStructValidator integration
	app := core.New(nil, core.WithStructValidator(validation.ValidateStruct))
	_ = app
}
