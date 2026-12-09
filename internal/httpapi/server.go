package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/bryu234/pentaract-v2/internal/config"
	"github.com/bryu234/pentaract-v2/internal/telegram"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Server struct {
	DB         *pgxpool.Pool
	Config     config.Config
	MasterKey  []byte
	LoginGuard *loginGuard
	Telegram   *telegram.Client
	Logger     *slog.Logger
}

func (s *Server) Handler() http.Handler {
	if s.LoginGuard == nil {
		s.LoginGuard = newLoginGuard()
	}
	g := s.LoginGuard
	r := chi.NewRouter()
	r.Use(recoverer(s.Logger), securityHeaders)
	r.Get("/health/live", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]any{"status": "ok"}) })
	r.Get("/health/ready", s.ready)
	r.Route("/api/v1", func(api chi.Router) {
		api.Get("/setup/status", s.setupStatus)
		api.Post("/setup", s.protectLogin(g, s.setup))
		api.Post("/setup/verify", s.protectLogin(g, s.verifySetup))
		api.Post("/auth/login", s.protectLogin(g, s.login))
		api.Post("/auth/password", s.protectLogin(g, s.verifyPassword))
		api.Get("/public/shares/info", s.publicShare)
		api.Post("/public/shares/download", s.publicShare)
		api.Group(func(private chi.Router) {
			private.Use(s.authenticate, s.csrf, s.guardRecoveryWrites)
			private.Get("/auth/session", s.currentSession)
			private.Delete("/auth/session", s.logout)
			private.Get("/recovery/status", s.recoveryStatus)
			private.Post("/settings/password", s.protectLogin(g, s.changePassword))
			private.Get("/settings/2fa", s.totpStatus)
			private.Post("/settings/2fa/enrollment", s.protectLogin(g, s.startTOTPEnrollment))
			private.Post("/settings/2fa/enable", s.protectLogin(g, s.enableTOTP))
			private.Post("/settings/2fa/disable/password", s.protectLogin(g, s.verifyDisableTOTPPassword))
			private.Post("/settings/2fa/disable", s.protectLogin(g, s.disableTOTP))
			private.Get("/settings/telegram", s.getTelegramSettings)
			private.Put("/settings/telegram", s.putTelegramSettings)
			private.Post("/files/{id}/shares", s.createShare)
			private.Get("/files/{id}/shares", s.listShares)
			private.Delete("/shares/{id}", s.revokeShare)
			private.Get("/files", s.listFiles)
			private.Get("/folders", s.listFolders)
			private.Post("/folders", s.createFolder)
			private.Patch("/files/{id}", s.renameNode)
			private.Post("/files/{id}/move", s.moveFile)
			private.Delete("/files/{id}", s.trashNode)
			private.Post("/files/{id}/restore", s.restoreNode)
			private.Get("/files/{id}/download", s.download)
			private.Get("/trash", s.listTrash)
			private.Post("/uploads", s.createUpload)
			private.Head("/uploads/{id}", s.uploadStatus)
			private.Patch("/uploads/{id}", s.appendUpload)
			private.Post("/uploads/{id}/complete", s.completeUpload)
			private.Post("/uploads/{id}/retry", s.retryUpload)
		})
	})
	return r
}

func (s *Server) guardRecoveryWrites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !strings.HasPrefix(r.URL.Path, "/api/v1/auth/") {
			var paused bool
			if err := s.DB.QueryRow(r.Context(), `SELECT paused FROM recovery_status WHERE id=1`).Scan(&paused); err != nil {
				problem(w, 503, "recovery status unavailable")
				return
			}
			if paused {
				problem(w, 409, "Recovered storage is read-only; run recovery-resume to enable writes")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoveryStatus(w http.ResponseWriter, r *http.Request) {
	var data []byte
	err := s.DB.QueryRow(r.Context(), `SELECT row_to_json(r) FROM recovery_status r WHERE id=1`).Scan(&data)
	if err != nil {
		problem(w, 500, "cannot read recovery status")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(data)
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.DB.Ping(ctx); err != nil {
		problem(w, 503, "database unavailable")
		return
	}
	writeJSON(w, 200, map[string]any{"status": "ready"})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		problem(w, 400, "invalid JSON body")
		return false
	}
	return true
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func problem(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": message, "status": status})
}
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'")
		next.ServeHTTP(w, r)
	})
}
func recoverer(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if value := recover(); value != nil {
					if value == http.ErrAbortHandler {
						panic(value)
					}
					logger.Error("HTTP panic", "panic", value)
					problem(w, 500, "internal server error")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
