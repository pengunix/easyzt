package api

import (
	"net/http"

	"easyzt-server/internal/store"
)

func (s *Server) handleListRelays(w http.ResponseWriter, r *http.Request) {
	relays, err := s.store.ListRelays()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"relays": relays})
}

func (s *Server) handleCreateRelay(w http.ResponseWriter, r *http.Request) {
	var in store.RelayInput
	if err := readJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	relay, err := s.store.CreateRelay(in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, relay)
}

func (s *Server) handleUpdateRelay(w http.ResponseWriter, r *http.Request) {
	var patch store.RelayPatch
	if err := readJSON(r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	relay, err := s.store.UpdateRelay(r.PathValue("id"), patch)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, relay)
}

func (s *Server) handleDeleteRelay(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteRelay(r.PathValue("id")); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
