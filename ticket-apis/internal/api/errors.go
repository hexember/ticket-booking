package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// Codes from section 8 of the plan, then three it does not list (DECISIONS.md).
const (
	codeInvalidRequest    = "invalid_request"
	codeLoginRequired     = "login_required"
	codeSeatsTaken        = "seats_taken"
	codeBookingInProgress = "booking_in_progress"
	codeHoldExpired       = "hold_expired"
	codeKeyReused         = "key_reused"
	codeTooManyRequests   = "too_many_requests"
	codeTryAgain          = "try_again"

	codeNotFound         = "not_found"
	codeInternal         = "internal_error"
	codeOriginNotAllowed = "origin_not_allowed"
)

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string   `json:"code"`
	Message string   `json:"message"`
	SeatIDs []string `json:"seat_ids,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Debug("response not sent", "err", err) // the client left
	}
}

func writeError(w http.ResponseWriter, status int, code, message string, seatIDs ...string) {
	writeJSON(w, status, errorBody{errorDetail{Code: code, Message: message, SeatIDs: seatIDs}})
}

// unavailable answers 503 and logs why. The reason never goes to the client.
func (s *Server) unavailable(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("backend failed", "method", r.Method, "path", r.URL.Path, "err", err)
	writeError(w, http.StatusServiceUnavailable, codeTryAgain, "Something is slow right now. Please try again.")
}
