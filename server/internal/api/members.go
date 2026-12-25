package api

import (
	"net/http"

	"easyzt-server/internal/store"
)

func (s *Server) handleListMembers(w http.ResponseWriter, r *http.Request) {
	netID := r.PathValue("id")
	if _, err := s.store.GetNetwork(netID); err != nil {
		writeStoreError(w, err)
		return
	}
	members, err := s.store.ListMembers(netID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

func (s *Server) handleUpdateMember(w http.ResponseWriter, r *http.Request) {
	var patch store.MemberPatch
	if err := readJSON(r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	m, err := s.store.UpdateMember(r.PathValue("id"), r.PathValue("nodeId"), patch)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) handleDeleteMember(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteMember(r.PathValue("id"), r.PathValue("nodeId")); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleMemberConfigTOML(w http.ResponseWriter, r *http.Request) {
	tomlText, err := s.store.CompileMemberConfig(r.PathValue("id"), r.PathValue("nodeId"))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/toml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(tomlText))
}
