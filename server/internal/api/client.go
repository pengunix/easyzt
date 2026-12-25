package api

import (
	"net/http"

	"easyzt-server/internal/model"
)

func (s *Server) handleClientSync(w http.ResponseWriter, r *http.Request) {
	var req model.ClientSyncRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	resp, err := s.store.SyncClient(req, remoteIPFromReq(r))
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleClientLeave(w http.ResponseWriter, r *http.Request) {
	var req model.ClientLeaveRequest
	if err := readJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if err := s.store.LeaveClient(req, remoteIPFromReq(r)); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "left"})
}
