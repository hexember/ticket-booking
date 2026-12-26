package api

import "net/http"

// live is the WebSocket. Guests may watch too. With a session, the server
// also learns whose hold this is, so it can free the seats early.
func (s *Server) live(w http.ResponseWriter, r *http.Request, userID int64) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := s.Catalog.Show(r.Context(), id); err != nil {
		s.catalogError(w, r, err, "There is no such show.")
		return
	}
	if err := s.Live.Serve(w, r, id, userID); err != nil {
		s.unavailable(w, r, err)
	}
}
