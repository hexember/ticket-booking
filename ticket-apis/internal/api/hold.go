package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/hexember/ticket-booking/ticket-apis/internal/hold"
)

func (s *Server) putHold(w http.ResponseWriter, r *http.Request, userID int64) {
	var body struct {
		SeatIDs []string `json:"seat_ids"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	show, layout, ok := s.showAndLayout(w, r)
	if !ok {
		return
	}
	if len(body.SeatIDs) == 0 || len(body.SeatIDs) > hold.MaxSeats {
		writeError(w, http.StatusBadRequest, codeInvalidRequest, "Choose between 1 and 6 seats.")
		return
	}
	seen := map[string]bool{}
	for _, id := range body.SeatIDs {
		if _, ok := layout.Seat(id); !ok {
			writeError(w, http.StatusBadRequest, codeInvalidRequest, "One of the seats is not in this show.", id)
			return
		}
		if seen[id] {
			writeError(w, http.StatusBadRequest, codeInvalidRequest, "The same seat is listed twice.", id)
			return
		}
		seen[id] = true
	}
	if !show.StartsAt.After(time.Now()) {
		writeError(w, http.StatusBadRequest, codeInvalidRequest, "This show has already started.")
		return
	}
	h, err := s.Holds.Hold(r.Context(), show, userID, body.SeatIDs)
	if err != nil {
		s.holdError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

func (s *Server) getHold(w http.ResponseWriter, r *http.Request, userID int64) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	h, err := s.Holds.Current(r.Context(), id, userID)
	if err != nil {
		s.holdError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

func (s *Server) deleteHold(w http.ResponseWriter, r *http.Request, userID int64) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.Holds.Release(r.Context(), id, userID); err != nil {
		s.holdError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) holdError(w http.ResponseWriter, r *http.Request, err error) {
	var taken *hold.TakenError
	switch {
	case errors.As(err, &taken):
		writeError(w, http.StatusConflict, codeSeatsTaken, "Sorry, those just went. Please choose again.", taken.SeatIDs...)
	case errors.Is(err, hold.ErrConfirming):
		writeError(w, http.StatusConflict, codeBookingInProgress, "Your booking is being confirmed, so its seats cannot change.")
	case errors.Is(err, hold.ErrNoHold):
		writeError(w, http.StatusNotFound, codeNotFound, "You hold no seats for this show.")
	default:
		s.unavailable(w, r, err)
	}
}
