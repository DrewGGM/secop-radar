package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"secop-radar/internal/embed"
	"secop-radar/internal/search"
)

// Stable error codes of the envelope. api/openapi.yaml publishes the whole
// catalog of architecture.md §7; these are the ones the endpoints return so
// far, and each task adds the ones its endpoints need.
const (
	codeInvalidArgument     = "INVALID_ARGUMENT"
	codeUpstreamUnavailable = "UPSTREAM_UNAVAILABLE"
	codeInternal            = "INTERNAL"
)

// internalMessage is all a client learns about a failure on our side; the
// cause goes to the log under the request id (TH-08).
const internalMessage = "Error interno. Si persiste, informe el identificador de la petición (X-Request-Id)."

// denseUnavailableMessage answers a dense search when the embedding provider
// is missing or failed.
const denseUnavailableMessage = "La búsqueda semántica no está disponible en este momento; la búsqueda léxica (variant=fts) sigue funcionando."

// timeoutMessage answers a request that ran out of its time budget.
const timeoutMessage = "La búsqueda tardó demasiado. Intente de nuevo en unos segundos o acote la consulta."

// statusClientClosed is the status a request gets in the request log and the
// metrics when its client left before the answer, as nginx's 499. Nobody
// receives it, and it stays out of the 5xx that SLO-1 counts.
const statusClientClosed = 499

// argumentError is a request parameter that is missing or not valid. Its
// message is shown to the user, so it is written in Spanish.
type argumentError struct {
	field   string
	message string
}

func (e *argumentError) Error() string { return e.message }

func invalidArgument(field, message string) error {
	return &argumentError{field: field, message: message}
}

type errorBody struct {
	Error errorPayload `json:"error"`
}

type errorPayload struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Details map[string]string `json:"details,omitempty"`
}

// WriteError writes err as the single error envelope. Errors it does not
// recognize become INTERNAL with a fixed message, and only the log, keyed by
// the X-Request-Id of the response, keeps what went wrong. A request whose
// client already left gets no body: whatever failed, failed because of that.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) {
		slog.DebugContext(r.Context(), "request abandoned by the client",
			slog.String("request_id", w.Header().Get("X-Request-Id")),
			slog.String("error", err.Error()),
		)
		w.WriteHeader(statusClientClosed)
		return
	}
	status, payload := translate(err)
	if status >= http.StatusInternalServerError {
		slog.ErrorContext(r.Context(), "request failed",
			slog.String("request_id", w.Header().Get("X-Request-Id")),
			slog.String("route", routeOf(r)),
			slog.String("error", err.Error()),
		)
	}
	writeJSON(w, r, status, errorBody{Error: payload})
}

func translate(err error) (int, errorPayload) {
	var arg *argumentError
	switch {
	case errors.As(err, &arg):
		return http.StatusBadRequest, invalid(arg.field, arg.message)
	case errors.Is(err, search.ErrInvalidVariant):
		// The search error already lists the valid variants.
		return http.StatusBadRequest, invalid("variant", err.Error())
	case errors.Is(err, search.ErrInvalidCursor):
		return http.StatusBadRequest, invalid("cursor", "El cursor no es válido; repita la búsqueda desde la primera página.")
	case errors.Is(err, embed.ErrUnavailable):
		return http.StatusServiceUnavailable, errorPayload{Code: codeUpstreamUnavailable, Message: denseUnavailableMessage}
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusServiceUnavailable, errorPayload{Code: codeUpstreamUnavailable, Message: timeoutMessage}
	default:
		return http.StatusInternalServerError, errorPayload{Code: codeInternal, Message: internalMessage}
	}
}

func invalid(field, message string) errorPayload {
	return errorPayload{Code: codeInvalidArgument, Message: message, Details: map[string]string{"field": field}}
}

// writeJSON encodes v before writing anything, so a value that cannot be
// encoded (a NaN number read from the database) still gets the envelope.
func writeJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		WriteError(w, r, fmt.Errorf("encode response: %w", err))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
