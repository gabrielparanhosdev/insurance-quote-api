package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

const (
	maxResponseBytes = 1 << 20
	maxDrainBytes    = 64 << 10
)

var errNotFound = errors.New("resource not found")

type Client struct {
	baseURL    string
	httpClient *http.Client
}

func NewClient(baseURL string, httpClient *http.Client) *Client {
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), httpClient: httpClient}
}

func (c *Client) GetProduct(ctx context.Context, id string) (domain.Product, error) {
	var product productDTO
	err := c.get(ctx, "/products/"+url.PathEscape(id), &product)
	if errors.Is(err, errNotFound) {
		return domain.Product{}, fmt.Errorf("product %s: %w", id, domain.ErrProductNotFound)
	}
	if err != nil {
		return domain.Product{}, fmt.Errorf("get product %s: %w", id, err)
	}
	return product.toDomain(), nil
}

func (c *Client) GetOffer(ctx context.Context, id string) (domain.Offer, error) {
	var offer offerDTO
	err := c.get(ctx, "/offers/"+url.PathEscape(id), &offer)
	if errors.Is(err, errNotFound) {
		return domain.Offer{}, fmt.Errorf("offer %s: %w", id, domain.ErrOfferNotFound)
	}
	if err != nil {
		return domain.Offer{}, fmt.Errorf("get offer %s: %w", id, err)
	}
	return offer.toDomain(), nil
}

func (c *Client) get(ctx context.Context, path string, target any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Accept", "application/json")

	response, err := c.httpClient.Do(request)
	if err != nil {
		return err
	}
	defer closeBody(response.Body)

	switch response.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(io.LimitReader(response.Body, maxResponseBytes)).Decode(target); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
		return nil
	case http.StatusNotFound:
		return errNotFound
	default:
		return fmt.Errorf("unexpected status %d", response.StatusCode)
	}
}

func closeBody(body io.ReadCloser) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxDrainBytes))
	_ = body.Close()
}
