package rabbitmq

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

var errInvalidMessage = errors.New("invalid insurance-policy-created message")

type policyIssuedMessage struct {
	PolicyID int64
	QuoteID  int64
	IssuedAt time.Time
}

func decodePolicyIssued(body []byte) (policyIssuedMessage, error) {
	var message struct {
		PolicyID *int64     `json:"policy_id"`
		QuoteID  *int64     `json:"quote_id"`
		IssuedAt *time.Time `json:"issued_at"`
	}
	if err := json.Unmarshal(body, &message); err != nil {
		return policyIssuedMessage{}, fmt.Errorf("%w: %w", errInvalidMessage, err)
	}
	if message.PolicyID == nil || message.QuoteID == nil || message.IssuedAt == nil {
		return policyIssuedMessage{}, fmt.Errorf("%w: policy_id, quote_id and issued_at are required", errInvalidMessage)
	}
	if *message.PolicyID <= 0 || *message.QuoteID <= 0 {
		return policyIssuedMessage{}, fmt.Errorf("%w: policy_id and quote_id must be positive", errInvalidMessage)
	}
	return policyIssuedMessage{
		PolicyID: *message.PolicyID,
		QuoteID:  *message.QuoteID,
		IssuedAt: *message.IssuedAt,
	}, nil
}
