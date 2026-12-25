package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"time"

	"easyzt-server/internal/model"
	"easyzt-server/internal/store"
	"easyzt-server/web"
)

type ctxKey int

const userCtxKey ctxKey = 1

const sessionCookieName = "easyzt_session"

// Server exposes the EasyZT REST API and embedded admin console.
type Server struct {
	store     *store.Store
	publicURL string
	handler   http.Handler
}

// NewServer constructs an HTTP server ready to serve EasyZT API + Web UI.
func NewServer(st *store.Store, publicURL string) *Server {
	s := &Server{
		store:     st,
		publicURL: strings.TrimRight(strings.TrimSpace(publicURL), "/"),
	}
	mux := http.NewServeMux()

	// Public endpoints
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/controller/info", s.handleControllerInfo)
	mux.HandleFunc("GET /api/v1/controller/profile", s.handleControllerProfile)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)

	// Device-authenticated client endpoints
	mux.HandleFunc("POST /api/v1/client/sync", s.handleClientSync)
	mux.HandleFunc("POST /api/v1/client/leave", s.handleClientLeave)

	// Admin-authenticated endpoints
	mux.HandleFunc("POST /api/v1/auth/logout", s.requireAdmin(s.handleLogout))
	mux.HandleFunc("GET /api/v1/auth/me", s.requireAdmin(s.handleMe))
	mux.HandleFunc("POST /api/v1/auth/change-password", s.requireAdmin(s.handleChangePassword))
	mux.HandleFunc("GET /api/v1/stats", s.requireAdmin(s.handleStats))

	mux.HandleFunc("GET /api/v1/networks", s.requireAdmin(s.handleListNetworks))
	mux.HandleFunc("POST /api/v1/networks", s.requireAdmin(s.handleCreateNetwork))
	mux.HandleFunc("GET /api/v1/networks/{id}", s.requireAdmin(s.handleGetNetwork))
	mux.HandleFunc("PATCH /api/v1/networks/{id}", s.requireAdmin(s.handleUpdateNetwork))
	mux.HandleFunc("DELETE /api/v1/networks/{id}", s.requireAdmin(s.handleDeleteNetwork))
	mux.HandleFunc("POST /api/v1/networks/{id}/rotate-secret", s.requireAdmin(s.handleRotateSecret))

	mux.HandleFunc("GET /api/v1/networks/{id}/members", s.requireAdmin(s.handleListMembers))
	mux.HandleFunc("PATCH /api/v1/networks/{id}/members/{nodeId}", s.requireAdmin(s.handleUpdateMember))
	mux.HandleFunc("DELETE /api/v1/networks/{id}/members/{nodeId}", s.requireAdmin(s.handleDeleteMember))
	mux.HandleFunc("GET /api/v1/networks/{id}/members/{nodeId}/config.toml", s.requireAdmin(s.handleMemberConfigTOML))

	mux.HandleFunc("GET /api/v1/relays", s.requireAdmin(s.handleListRelays))
	mux.HandleFunc("POST /api/v1/relays", s.requireAdmin(s.handleCreateRelay))
	mux.HandleFunc("PATCH /api/v1/relays/{id}", s.requireAdmin(s.handleUpdateRelay))
	mux.HandleFunc("DELETE /api/v1/relays/{id}", s.requireAdmin(s.handleDeleteRelay))

	mux.HandleFunc("GET /api/v1/nodes", s.requireAdmin(s.handleListNodes))

	// Embedded Web Console SPA
	fileServer := http.FileServer(http.FS(mustSubFS(web.Assets)))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusNotFound, "api endpoint not found")
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			data, err := fs.ReadFile(web.Assets, "index.html")
			if err != nil {
				http.Error(w, "missing index.html", http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}
		fileServer.ServeHTTP(w, r)
	})

	s.handler = withCORS(mux)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func mustSubFS(assets fs.FS) fs.FS {
	return assets
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := extractToken(r)
		user, err := s.store.GetSessionUser(token)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		ctx := context.WithValue(r.Context(), userCtxKey, user)
		next(w, r.WithContext(ctx))
	}
}

func currentUser(r *http.Request) model.User {
	u, _ := r.Context().Value(userCtxKey).(model.User)
	return u
}

func extractToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if c, err := r.Cookie(sessionCookieName); err == nil {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

func (s *Server) resolvePublicURL(r *http.Request) string {
	if s.publicURL != "" {
		return s.publicURL
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": model.ServerVersion,
		"time":    time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleControllerInfo(w http.ResponseWriter, r *http.Request) {
	ctrlID, _ := s.store.ControllerID()
	name, _ := s.store.ControllerName()
	st, _ := s.store.Stats()
	writeJSON(w, http.StatusOK, model.ControllerInfo{
		Version:      model.ServerVersion,
		ControllerID: ctrlID,
		Name:         name,
		PublicURL:    s.resolvePublicURL(r),
		RelayCount:   st.RelayCount,
	})
}

func (s *Server) handleControllerProfile(w http.ResponseWriter, r *http.Request) {
	ctrlID, _ := s.store.ControllerID()
	name, _ := s.store.ControllerName()
	relays, err := s.store.DefaultRelayURIs()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if relays == nil {
		relays = []string{}
	}
	w.Header().Set("Content-Disposition", `attachment; filename="easyzt-profile.json"`)
	writeJSON(w, http.StatusOK, model.ControllerProfile{
		Version:       "1",
		ControllerID:  ctrlID,
		ControllerURL: s.resolvePublicURL(r),
		Name:          name,
		DefaultRelays: relays,
		ExportedAt:    time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.Stats()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.store.ListNodes()
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrUnauthorized), errors.Is(err, store.ErrInvalidDeviceSecret):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, store.ErrInvalidInput), errors.Is(err, store.ErrIPOutOfRange):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrIPConflict), errors.Is(err, store.ErrCIDRExhausted):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func readJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	return dec.Decode(dst)
}

func remoteIPFromReq(r *http.Request) string {
	if fwd := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); fwd != "" {
		parts := strings.Split(fwd, ",")
		return strings.TrimSpace(parts[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
