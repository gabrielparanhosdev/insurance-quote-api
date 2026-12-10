package observability

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const (
	PolicyAttached     = "attached"
	PolicyDeadLettered = "dead_lettered"
	PolicyRequeued     = "requeued"
	otherMethod        = "_OTHER"
)

var knownMethods = map[string]bool{
	http.MethodGet:     true,
	http.MethodHead:    true,
	http.MethodPost:    true,
	http.MethodPut:     true,
	http.MethodPatch:   true,
	http.MethodDelete:  true,
	http.MethodConnect: true,
	http.MethodOptions: true,
	http.MethodTrace:   true,
}

type Metrics struct {
	registry        *prometheus.Registry
	requestDuration *prometheus.HistogramVec
	policyMessages  *prometheus.CounterVec
}

func NewMetrics() *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		requestDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_server_request_duration_seconds",
			Help:    "Duration of the HTTP requests handled by the server.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route", "code"}),
		policyMessages: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "policy_issued_messages_total",
			Help: "insurance-policy-created messages handled by the consumer, by outcome.",
		}, []string{"outcome"}),
	}
	m.registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		m.requestDuration,
		m.policyMessages,
	)
	for _, outcome := range []string{PolicyAttached, PolicyDeadLettered, PolicyRequeued} {
		m.policyMessages.WithLabelValues(outcome)
	}
	return m
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{Registry: m.registry})
}

func (m *Metrics) ObserveRequest(method, route string, code int, duration time.Duration) {
	if !knownMethods[method] {
		method = otherMethod
	}
	m.requestDuration.WithLabelValues(method, route, strconv.Itoa(code)).Observe(duration.Seconds())
}

func (m *Metrics) CountPolicyMessage(outcome string) {
	m.policyMessages.WithLabelValues(outcome).Inc()
}
