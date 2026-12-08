package httpapi

import (
	"cmp"
	"errors"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
)

const (
	msgRequired     = "is required"
	msgInvalidEmail = "must be a valid email address"
	msgInvalidDate  = "must be a date in YYYY-MM-DD format"
)

var validationMessages = map[string]string{
	"required": msgRequired,
	"email":    msgInvalidEmail,
	"datetime": msgInvalidDate,
}

var requestValidator = newRequestValidator()

func newRequestValidator() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(func(field reflect.StructField) string {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		return name
	})
	return v
}

func validateRequest(request any) []violationDTO {
	var fieldErrs validator.ValidationErrors
	if err := requestValidator.Struct(request); !errors.As(err, &fieldErrs) {
		return nil
	}

	violations := make([]violationDTO, len(fieldErrs))
	for i, fieldErr := range fieldErrs {
		_, field, _ := strings.Cut(fieldErr.Namespace(), ".")
		message := cmp.Or(validationMessages[fieldErr.Tag()], "failed "+fieldErr.Tag()+" validation")
		violations[i] = violationDTO{Field: field, Message: message}
	}
	return violations
}
