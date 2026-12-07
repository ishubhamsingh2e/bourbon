package validation

import (
	"errors"
	"testing"
)

type signupRequest struct {
	Username string `json:"username" validate:"required,minlen=3,maxlen=20"`
	Email    string `json:"email" validate:"required,email"`
	Age      int    `json:"age" validate:"min=18,max=120"`
	Role     string `json:"role" validate:"in=member|admin"`
}

func TestValidateStructTags(t *testing.T) {
	valid := signupRequest{
		Username: "alice",
		Email:    "alice@example.com",
		Age:      25,
		Role:     "member",
	}
	if err := ValidateStruct(&valid); err != nil {
		t.Fatalf("expected valid struct to pass, got %v", err)
	}

	invalid := signupRequest{
		Username: "al",
		Email:    "not-an-email",
		Age:      15,
		Role:     "super",
	}
	err := ValidateStruct(invalid)
	if err == nil {
		t.Fatalf("expected validation error for invalid struct")
	}
	var errs Errors
	if !errors.As(err, &errs) {
		t.Fatalf("expected validation.Errors, got %T", err)
	}
	for _, field := range []string{"username", "email", "age", "role"} {
		if !errs.Has(field) {
			t.Errorf("expected error for field %q in %v", field, errs)
		}
	}
}
