package rabbitmq

import (
	"slices"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
)

func TestHeaderCarrier(t *testing.T) {
	carrier := headerCarrier(amqp.Table{"x-delivery-count": int64(2)})

	carrier.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")

	keys := carrier.Keys()
	slices.Sort(keys)
	if want := []string{"traceparent", "x-delivery-count"}; !slices.Equal(keys, want) {
		t.Fatalf("expected keys %v, got %v", want, keys)
	}
	if got := carrier.Get("traceparent"); got != "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01" {
		t.Fatalf("expected the traceparent back, got %q", got)
	}
	if got := carrier.Get("x-delivery-count"); got != "" {
		t.Fatalf("expected a header that is not text read as empty, got %q", got)
	}
}
