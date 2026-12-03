package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/domain"
)

const maxRequestBodyBytes = 1 << 20

type QuoteCreator interface {
	Execute(ctx context.Context, quote domain.Quote) (domain.Quote, error)
}

type quoteHandler struct {
	creator QuoteCreator
	logger  *slog.Logger
}

func newQuoteHandler(creator QuoteCreator, logger *slog.Logger) *quoteHandler {
	return &quoteHandler{creator: creator, logger: logger}
}

func (h *quoteHandler) create(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)

	var request quoteRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeProblem(w, http.StatusBadRequest, "request body is not a valid quote JSON", nil)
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

func (h *quoteHandler) writeCreateError(w http.ResponseWriter, r *http.Request, err error) {
	var validationErr *domain.ValidationError
	if errors.As(err, &validationErr) {
		violations := make([]violationDTO, len(validationErr.Violations))
		for i, v := range validationErr.Violations {
			violations[i] = violationDTO(v)
		}
		writeProblem(w, http.StatusUnprocessableEntity, "quote does not match the catalog offer", violations)
		return
	}

	h.logger.ErrorContext(r.Context(), "create quote failed", "error", err)
	writeProblem(w, http.StatusInternalServerError, "unexpected error while creating the quote", nil)
}
