package domain

import (
	"strings"
)

type Violation struct {
	Field   string
	Message string
}

type ValidationError struct {
	Violations []Violation
}

func (e *ValidationError) messages() []string {
	violations := make([]string, len(e.Violations))
	for i, v := range e.Violations {
		violations[i] = v.Field + ": " + v.Message
	}
	return violations
}

func (e *ValidationError) Error() string {
	return "validation error: " + strings.Join(e.messages(), "; ")
}
