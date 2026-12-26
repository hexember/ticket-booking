package api

import (
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/hexember/ticket-booking/ticket-apis/internal/booking"
	"github.com/hexember/ticket-booking/ticket-apis/internal/hold"
)

func (s *Server) postBooking(w http.ResponseWriter, r *http.Request, userID int64) {
	key, err := uuid.Parse(r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeError(w, http.StatusBadRequest, codeInvalidRequest, "The Idempotency-Key header must be a UUID.")
		return
	}
	var body struct {
		HoldID string `json:"hold_id"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	holdID, err := uuid.Parse(body.HoldID)
	if err != nil {
		writeError(w, http.StatusBadRequest, codeInvalidRequest, "The hold_id must be a UUID.")
		return
	}
	b, created, err := s.Bookings.Confirm(r.Context(), userID, holdID.String(), key.String())
	switch {
	case errors.Is(err, booking.ErrKeyReused):
		writeError(w, http.StatusUnprocessableEntity, codeKeyReused, "This Idempotency-Key was already used for a different hold.")
	case errors.Is(err, hold.ErrExpired):
		writeError(w, http.StatusGone, codeHoldExpired, "Your time ran out, so the seats were given back.")
	case err != nil:
		s.holdError(w, r, err)
	case created:
		writeJSON(w, http.StatusCreated, b)
	default:
		writeJSON(w, http.StatusOK, b)
	}
}

func (s *Server) listBookings(w http.ResponseWriter, r *http.Request, userID int64) {
	bookings, err := s.Bookings.List(r.Context(), userID)
	if err != nil {
		s.unavailable(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bookings": bookings})
}
