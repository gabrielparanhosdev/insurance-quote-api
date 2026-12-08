package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
)

const maxRequestBodyBytes = 1 << 20

type QuoteCreator interface {
	Execute(ctx context.Context, quote domain.Quote) (domain.Quote, error)
}

type QuoteGetter interface {
	Execute(ctx context.Context, id int64) (domain.Quote, error)
}

type quoteHandler struct {
	creator QuoteCreator
	getter  QuoteGetter
	logger  *slog.Logger
}

func newQuoteHandler(creator QuoteCreator, getter QuoteGetter, logger *slog.Logger) *quoteHandler {
	return &quoteHandler{creator: creator, getter: getter, logger: logger}
}

func (h *quoteHandler) create(w http.ResponseWriter, r *http.Request) {
	if !isJSON(r.Header.Get("Content-Type")) {
		writeProblem(w, http.StatusUnsupportedMediaType, "request body must be application/json", nil)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)

	var request quoteRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeProblem(w, http.StatusBadRequest, "request body is not a valid quote JSON", nil)
		return
	}
	if violations := validateRequest(request); len(violations) > 0 {
		writeProblem(w, http.StatusBadRequest, "request body has missing or invalid fields", violations)
		return
	}

	created, err := h.creator.Execute(r.Context(), request.toDomain())
	if err != nil {
		h.writeCreateError(w, r, err)
		return
	}

	w.Header().Set("Location", "/quotes/"+strconv.FormatInt(created.ID, 10))
	writeJSON(w, http.StatusCreated, newQuoteResponse(created))
}

func isJSON(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	return err == nil && mediaType == "application/json"
}

func (h *quoteHandler) writeCreateError(w http.ResponseWriter, r *http.Request, err error) {
	var validationErr *domain.ValidationError
	if errors.As(err, &validationErr) {
		violations := make([]violationDTO, len(validationErr.Violations))
		for i, v := range validationErr.Violations {
			violations[i] = violationDTO(v)
		}
		writeProblem(w, http.StatusUnprocessableEntity, "quote breaks one or more catalog rules", violations)
		return
	}

	h.logger.ErrorContext(r.Context(), "create quote failed", observability.MsgID("quote.create_failed"), "error", err)
	writeProblem(w, http.StatusInternalServerError, "unexpected error while creating the quote", nil)
}

func (h *quoteHandler) get(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeProblem(w, http.StatusBadRequest, "quote id must be a positive integer", nil)
		return
	}

	quote, err := h.getter.Execute(r.Context(), id)
	if errors.Is(err, domain.ErrQuoteNotFound) {
		writeProblem(w, http.StatusNotFound, "quote not found", nil)
		return
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "get quote failed", observability.MsgID("quote.get_failed"), "quote_id", id, "error", err)
		writeProblem(w, http.StatusInternalServerError, "unexpected error while reading the quote", nil)
		return
	}

	writeJSON(w, http.StatusOK, newQuoteResponse(quote))
}
