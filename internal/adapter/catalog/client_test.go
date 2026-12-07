package catalog_test

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/adapter/catalog"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain/domaintest"
)

func projectRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

func newMockServer(t *testing.T) *httptest.Server {
	t.Helper()
	return newServer(t, newMockHandler(t))
}

func newMockHandler(t *testing.T) http.Handler {
	t.Helper()
	files := os.DirFS(filepath.Join(projectRoot(t), "mocks", "catalog", "__files"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{kind}/{id}", func(w http.ResponseWriter, r *http.Request) {
		body, err := fs.ReadFile(files, r.PathValue("kind")+"/"+r.PathValue("id")+".json")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	})
	return mux
}

func newServer(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func newClient(server *httptest.Server) *catalog.Client {
	return catalog.NewClient(server.URL, &http.Client{Timeout: time.Second})
}

func TestClientGetProduct(t *testing.T) {
	client := newClient(newMockServer(t))
	_, want, _ := domaintest.ValidScenario()

	t.Run("found", func(t *testing.T) {
		product, err := client.GetProduct(context.Background(), want.ID)

		if err != nil {
			t.Fatalf("expected nil, got %v", err)
		}
		if !reflect.DeepEqual(product, want) {
			t.Fatalf("expected %+v, got %+v", want, product)
		}
	})

	t.Run("not found", func(t *testing.T) {
		_, err := client.GetProduct(context.Background(), "00000000-0000-0000-0000-000000000000")

		if !errors.Is(err, domain.ErrProductNotFound) {
			t.Fatalf("expected ErrProductNotFound, got %v", err)
		}
	})
}

func TestClientGetOffer(t *testing.T) {
	client := newClient(newMockServer(t))
	_, _, want := domaintest.ValidScenario()

	t.Run("found", func(t *testing.T) {
		offer, err := client.GetOffer(context.Background(), want.ID)

		if err != nil {
			t.Fatalf("expected nil, got %v", err)
		}
		if !reflect.DeepEqual(offer, want) {
			t.Fatalf("expected %+v, got %+v", want, offer)
		}
	})

	t.Run("not found", func(t *testing.T) {
		_, err := client.GetOffer(context.Background(), "cdc56d77-348c-4bf0-908f-22d402ee715c")

		if !errors.Is(err, domain.ErrOfferNotFound) {
			t.Fatalf("expected ErrOfferNotFound, got %v", err)
		}
	})
}

func TestClientFailures(t *testing.T) {
	serverError := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	invalidJSON := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id": `))
	})
	slow := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(time.Second):
		}
	})

	tests := []struct {
		name    string
		handler http.Handler
		timeout time.Duration
		get     func(*catalog.Client) error
	}{
		{name: "product server error", handler: serverError, get: getProduct},
		{name: "offer server error", handler: serverError, get: getOffer},
		{name: "invalid json", handler: invalidJSON, get: getProduct},
		{name: "timeout", handler: slow, timeout: 50 * time.Millisecond, get: getProduct},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newServer(t, tt.handler)
			client := catalog.NewClient(server.URL, &http.Client{Timeout: cmp.Or(tt.timeout, time.Second)})

			err := tt.get(client)

			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if errors.Is(err, domain.ErrProductNotFound) || errors.Is(err, domain.ErrOfferNotFound) {
				t.Fatalf("expected infra error, got not found: %v", err)
			}
		})
	}
}

func TestClientInvalidBaseURL(t *testing.T) {
	client := catalog.NewClient("http://bad host", &http.Client{Timeout: time.Second})

	if err := getProduct(client); err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestClientEscapesID(t *testing.T) {
	var requested string
	server := newServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested = r.URL.EscapedPath()
		http.NotFound(w, r)
	}))

	_, err := newClient(server).GetProduct(context.Background(), "../admin")

	if requested != "/products/..%2Fadmin" {
		t.Fatalf("expected escaped path, got %q", requested)
	}
	if !errors.Is(err, domain.ErrProductNotFound) {
		t.Fatalf("expected ErrProductNotFound, got %v", err)
	}
}

func getProduct(client *catalog.Client) error {
	_, err := client.GetProduct(context.Background(), "1b2da7cc-b367-4196-8a78-9cfeec21f587")
	return err
}

func getOffer(client *catalog.Client) error {
	_, err := client.GetOffer(context.Background(), "adc56d77-348c-4bf0-908f-22d402ee715c")
	return err
}

func TestClientReusesConnections(t *testing.T) {
	for _, tt := range []struct {
		name string
		id   string
	}{
		{name: "after success", id: "1b2da7cc-b367-4196-8a78-9cfeec21f587"},
		{name: "after not found", id: "00000000-0000-0000-0000-000000000000"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var connections atomic.Int32
			server := httptest.NewUnstartedServer(newMockHandler(t))
			server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
				if state == http.StateNew {
					connections.Add(1)
				}
			}
			server.Start()
			t.Cleanup(server.Close)
			client := newClient(server)

			for range 5 {
				_, _ = client.GetProduct(context.Background(), tt.id)
			}

			if got := connections.Load(); got != 1 {
				t.Fatalf("expected 1 connection for 5 sequential requests, got %d", got)
			}
		})
	}
}
