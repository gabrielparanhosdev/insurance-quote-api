package observability_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
)

func scrape(t *testing.T, metrics *observability.Metrics) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", recorder.Code)
	}
	return recorder.Body.String()
}

func assertExposes(t *testing.T, exposition string, lines ...string) {
	t.Helper()
	for _, line := range lines {
		if !strings.Contains(exposition, line+"\n") {
			t.Errorf("expected %q in:\n%s", line, exposition)
		}
	}
}

func TestMetricsRequestDuration(t *testing.T) {
	metrics := observability.NewMetrics()

	metrics.ObserveRequest(http.MethodGet, "/quotes/{id}", http.StatusOK, 30*time.Millisecond)
	metrics.ObserveRequest(http.MethodGet, "/quotes/{id}", http.StatusOK, 2*time.Second)
	metrics.ObserveRequest(http.MethodPost, "/quotes", http.StatusUnprocessableEntity, 5*time.Millisecond)

	assertExposes(t, scrape(t, metrics),
		"# TYPE http_server_request_duration_seconds histogram",
		`http_server_request_duration_seconds_count{code="200",method="GET",route="/quotes/{id}"} 2`,
		`http_server_request_duration_seconds_sum{code="200",method="GET",route="/quotes/{id}"} 2.03`,
		`http_server_request_duration_seconds_bucket{code="200",method="GET",route="/quotes/{id}",le="0.05"} 1`,
		`http_server_request_duration_seconds_bucket{code="200",method="GET",route="/quotes/{id}",le="2.5"} 2`,
		`http_server_request_duration_seconds_bucket{code="200",method="GET",route="/quotes/{id}",le="10"} 2`,
		`http_server_request_duration_seconds_count{code="422",method="POST",route="/quotes"} 1`,
	)
}

func TestMetricsBoundMethodsToKnownOnes(t *testing.T) {
	metrics := observability.NewMetrics()

	for _, method := range []string{"FOO", "BAR", "get"} {
		metrics.ObserveRequest(method, "", http.StatusMethodNotAllowed, time.Millisecond)
	}
	metrics.ObserveRequest(http.MethodPatch, "", http.StatusMethodNotAllowed, time.Millisecond)

	exposition := scrape(t, metrics)
	assertExposes(t, exposition,
		`http_server_request_duration_seconds_count{code="405",method="_OTHER",route=""} 3`,
		`http_server_request_duration_seconds_count{code="405",method="PATCH",route=""} 1`,
	)
	if strings.Contains(exposition, `method="FOO"`) {
		t.Fatalf("expected unknown methods folded into _OTHER, got:\n%s", exposition)
	}
}

func TestMetricsPolicyMessages(t *testing.T) {
	metrics := observability.NewMetrics()

	assertExposes(t, scrape(t, metrics),
		"# TYPE policy_issued_messages_total counter",
		`policy_issued_messages_total{outcome="attached"} 0`,
		`policy_issued_messages_total{outcome="dead_lettered"} 0`,
		`policy_issued_messages_total{outcome="requeued"} 0`,
	)

	metrics.CountPolicyMessage(observability.PolicyAttached)
	metrics.CountPolicyMessage(observability.PolicyAttached)
	metrics.CountPolicyMessage(observability.PolicyRequeued)

	assertExposes(t, scrape(t, metrics),
		`policy_issued_messages_total{outcome="attached"} 2`,
		`policy_issued_messages_total{outcome="dead_lettered"} 0`,
		`policy_issued_messages_total{outcome="requeued"} 1`,
	)
}

func TestMetricsRuntime(t *testing.T) {
	assertExposes(t, scrape(t, observability.NewMetrics()),
		"# TYPE go_goroutines gauge",
		"# TYPE process_start_time_seconds gauge",
		`promhttp_metric_handler_errors_total{cause="encoding"} 0`,
	)
}

func TestMetricsAreIsolated(t *testing.T) {
	first, second := observability.NewMetrics(), observability.NewMetrics()

	first.CountPolicyMessage(observability.PolicyAttached)

	assertExposes(t, scrape(t, second), `policy_issued_messages_total{outcome="attached"} 0`)
}
