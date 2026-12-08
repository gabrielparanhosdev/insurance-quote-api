package testsupport

import (
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"

	collectortrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	"google.golang.org/protobuf/proto"
)

type Span struct {
	Service    string
	TraceID    string
	SpanID     string
	ParentID   string
	Name       string
	Kind       string
	Attributes map[string]string
}

type Collector struct {
	URL   string
	mu    sync.Mutex
	spans []Span
}

func StartCollector(t testing.TB) *Collector {
	t.Helper()
	collector := &Collector{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		var request collectortrace.ExportTraceServiceRequest
		if err == nil {
			err = proto.Unmarshal(body, &request)
		}
		if r.URL.Path != "/v1/traces" || err != nil {
			http.Error(w, "unexpected export", http.StatusBadRequest)
			return
		}
		collector.record(&request)
		response, _ := proto.Marshal(&collectortrace.ExportTraceServiceResponse{})
		w.Header().Set("Content-Type", "application/x-protobuf")
		_, _ = w.Write(response)
	}))
	t.Cleanup(server.Close)
	collector.URL = server.URL
	return collector
}

func (c *Collector) record(request *collectortrace.ExportTraceServiceRequest) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, resourceSpans := range request.GetResourceSpans() {
		service := attributes(resourceSpans.GetResource().GetAttributes())["service.name"]
		for _, scopeSpans := range resourceSpans.GetScopeSpans() {
			for _, span := range scopeSpans.GetSpans() {
				c.spans = append(c.spans, Span{
					Service:    service,
					TraceID:    hex.EncodeToString(span.GetTraceId()),
					SpanID:     hex.EncodeToString(span.GetSpanId()),
					ParentID:   hex.EncodeToString(span.GetParentSpanId()),
					Name:       span.GetName(),
					Kind:       span.GetKind().String(),
					Attributes: attributes(span.GetAttributes()),
				})
			}
		}
	}
}

func (c *Collector) Spans() []Span {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.spans)
}

func attributes(values []*commonpb.KeyValue) map[string]string {
	result := make(map[string]string, len(values))
	for _, value := range values {
		result[value.GetKey()] = text(value.GetValue())
	}
	return result
}

func text(value *commonpb.AnyValue) string {
	switch typed := value.GetValue().(type) {
	case *commonpb.AnyValue_StringValue:
		return typed.StringValue
	case *commonpb.AnyValue_IntValue:
		return strconv.FormatInt(typed.IntValue, 10)
	}
	return value.String()
}
