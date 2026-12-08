package application

import (
	"context"
	"fmt"
)

type AttachPolicy struct {
	attacher PolicyAttacher
}

func NewAttachPolicy(attacher PolicyAttacher) *AttachPolicy {
	return &AttachPolicy{attacher: attacher}
}

func (uc *AttachPolicy) Execute(ctx context.Context, quoteID, policyID int64) error {
	if err := uc.attacher.AttachPolicy(ctx, quoteID, policyID); err != nil {
		return fmt.Errorf("attach policy %d to quote %d: %w", policyID, quoteID, err)
	}
	return nil
}
