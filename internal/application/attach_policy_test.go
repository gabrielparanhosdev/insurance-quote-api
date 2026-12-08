package application_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/application"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

func TestAttachPolicy(t *testing.T) {
	t.Run("attaches the policy to the quote", func(t *testing.T) {
		attacher := &fakePolicyAttacher{}

		err := application.NewAttachPolicy(attacher).Execute(context.Background(), 22345, 756969)

		if err != nil || !slices.Equal(attacher.attached, []attachment{{quoteID: 22345, policyID: 756969}}) {
			t.Fatalf("expected policy 756969 attached to quote 22345, got %v (%v)", attacher.attached, err)
		}
	})

	for _, tc := range []struct {
		name string
		err  error
	}{
		{"quote not found", domain.ErrQuoteNotFound},
		{"quote already has another policy", domain.ErrPolicyAlreadyAttached},
		{"repository fails", errInfra},
	} {
		t.Run(tc.name, func(t *testing.T) {
			attacher := &fakePolicyAttacher{err: tc.err}

			err := application.NewAttachPolicy(attacher).Execute(context.Background(), 22345, 756969)

			if !errors.Is(err, tc.err) || !strings.Contains(err.Error(), "attach policy 756969 to quote 22345") {
				t.Fatalf("expected %v with the ids in the message, got %v", tc.err, err)
			}
		})
	}
}
