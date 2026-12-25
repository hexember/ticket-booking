package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/hexember/ticket-booking/ticket-apis/internal/catalog"
)

type venueShows struct {
	ID       int64       `json:"id,string"`
	Name     string      `json:"name"`
	City     string      `json:"city"`
	Timezone string      `json:"timezone"`
	Shows    []venueShow `json:"shows"`
}

type venueShow struct {
	ID         int64     `json:"id,string"`
	LayoutName string    `json:"layout_name"`
	StartsAt   time.Time `json:"starts_at"`
}

type seatStatus struct {
	catalog.Seat
	Status string `json:"status"`
}

type seatMap struct {
	Show  catalog.Show `json:"show"`
	Seq   int64        `json:"seq"`
	Seats []seatStatus `json:"seats"`
}

func (s *Server) listEvents(w http.ResponseWriter, r *http.Request, _ int64) {
	events, err := s.Catalog.Events(r.Context(), r.URL.Query().Get("category"))
	if err != nil {
		s.unavailable(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (s *Server) listEventShows(w http.ResponseWriter, r *http.Request, _ int64) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	filter := catalog.ShowFilter{City: q.Get("city"), Date: q.Get("date")}
	if filter.Date != "" {
		if _, err := time.Parse(time.DateOnly, filter.Date); err != nil {
			writeError(w, http.StatusBadRequest, codeInvalidRequest, "The date must look like 2026-01-31.")
			return
		}
	}
	shows, err := s.Catalog.EventShows(r.Context(), id, filter, time.Now())
	if err != nil {
		s.catalogError(w, r, err, "There is no such event.")
		return
	}

	// Group by venue, in the order of each venue's first show.
	venues := []*venueShows{}
	byID := map[int64]*venueShows{}
	for _, sh := range shows {
		v := byID[sh.VenueID]
		if v == nil {
			v = &venueShows{ID: sh.VenueID, Name: sh.VenueName, City: sh.City, Timezone: sh.Timezone}
			byID[sh.VenueID] = v
			venues = append(venues, v)
		}
		v.Shows = append(v.Shows, venueShow{ID: sh.ID, LayoutName: sh.LayoutName, StartsAt: sh.StartsAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"venues": venues})
}

func (s *Server) getSeats(w http.ResponseWriter, r *http.Request, _ int64) {
	show, layout, ok := s.showAndLayout(w, r)
	if !ok {
		return
	}
	status, err := s.Holds.SeatStatus(r.Context(), show, layout)
	if err != nil {
		s.unavailable(w, r, err)
		return
	}
	seats := make([]seatStatus, len(layout.Seats))
	for i, seat := range layout.Seats {
		id := strconv.FormatInt(seat.ID, 10)
		seats[i] = seatStatus{Seat: seat, Status: "free"}
		if status.Booked[id] {
			seats[i].Status = "booked"
		} else if status.Held[id] {
			seats[i].Status = "held"
		}
	}
	writeJSON(w, http.StatusOK, seatMap{Show: show, Seq: status.Seq, Seats: seats})
}

// showAndLayout loads the show named in the path. If it cannot, it has
// already answered and ok is false.
func (s *Server) showAndLayout(w http.ResponseWriter, r *http.Request) (show catalog.Show, layout *catalog.Layout, ok bool) {
	id, ok := pathID(w, r)
	if !ok {
		return show, nil, false
	}
	show, err := s.Catalog.Show(r.Context(), id)
	if err == nil {
		layout, err = s.Catalog.Layout(r.Context(), show.LayoutID)
	}
	if err != nil {
		s.catalogError(w, r, err, "There is no such show.")
		return show, nil, false
	}
	return show, layout, true
}

func (s *Server) catalogError(w http.ResponseWriter, r *http.Request, err error, notFound string) {
	if errors.Is(err, catalog.ErrNotFound) {
		writeError(w, http.StatusNotFound, codeNotFound, notFound)
		return
	}
	s.unavailable(w, r, err)
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, codeInvalidRequest, "The ID in the address is not valid.")
		return 0, false
	}
	return id, true
}
