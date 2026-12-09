package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/vniro/web-mvp/backend/internal/config"
	"github.com/vniro/web-mvp/backend/internal/dto"
	"github.com/vniro/web-mvp/backend/internal/service"
	"github.com/vniro/web-mvp/backend/internal/store"
)

type contextKey string

const userContextKey contextKey = "user"

type server struct {
	db             *pgxpool.Pool
	store          *store.Queries
	sessions       *service.SessionService
	aiURL          string
	aiTimeout      time.Duration
	llmModel       string
	nerModel       string
	embeddingModel string
	aiMaxChunks    int
	aiMaxTextBytes int
	logger         *slog.Logger
	sessionTTL     time.Duration
	secureCookie   bool
}

type currentUser = dto.UserResponse

// NewHandler wires the HTTP routes to the database and generated SQLC store.
// Existing route paths remain unchanged; the constructor is the composition
// boundary used by cmd/api and by httptest scenarios.
func NewHandler(db *pgxpool.Pool, cfg config.Config, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	queries := store.New(db)
	s := &server{
		db:             db,
		store:          queries,
		aiURL:          cfg.AIURL,
		aiTimeout:      cfg.LLMTimeout,
		llmModel:       cfg.LLMModel,
		nerModel:       cfg.NERModel,
		embeddingModel: cfg.EmbeddingModel,
		aiMaxChunks:    cfg.AIMaxChunks,
		aiMaxTextBytes: cfg.AIMaxTextBytes,
		logger:         logger,
		sessionTTL:     cfg.SessionTTL,
		secureCookie:   cfg.SecureCookie,
	}
	s.sessions = service.NewSessionService(queries)
	if s.sessionTTL < time.Hour {
		s.sessionTTL = 12 * time.Hour
	}

	r := chi.NewRouter()
	r.Use(s.correlationID)
	r.Get("/healthz", s.healthz)
	r.Get("/readyz", s.readyz)
	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/login", s.login)
		r.Post("/auth/logout", s.logout)
		r.Group(func(r chi.Router) {
			r.Use(s.requireUser)
			r.Post("/auth/password", s.changePassword)
			r.Get("/me", s.me)
			r.Get("/dictionaries", s.dictionaries)
			r.Route("/research-cards", func(r chi.Router) {
				r.Get("/", s.listCards)
				r.Post("/", s.createCard)
				r.Route("/{cardID}", func(r chi.Router) {
					r.Get("/", s.getCard)
					r.Patch("/", s.updateCard)
					r.Post("/submit", s.submitCard)
					r.Post("/return", s.returnCard)
					r.Post("/approve", s.approveCard)
					r.Post("/archive", s.archiveCard)
					r.Post("/revision", s.createRevision)
					r.Post("/methods", s.createMethod)
					r.Post("/samples", s.createSample)
					r.Post("/samples/{sampleID}/parasitology", s.createParasitologyFinding)
					r.Patch("/samples/{sampleID}", s.updateSample)
					r.Post("/samples/{sampleID}/measurements", s.createMeasurement)
					r.Post("/attachments", s.uploadAttachment)
					r.Post("/attachments/{attachmentID}/process", s.aiProcessAttachment)
				})
			})
			r.Get("/attachments/{attachmentID}", s.downloadAttachment)
			r.Get("/documents/{documentID}", s.downloadGeneratedDocument)
			r.Get("/templates", s.listTemplates)
			r.Post("/templates", s.uploadTemplate)
			r.Post("/research-cards/{cardID}/documents", s.generateDocument)
			r.Post("/imports", s.createImport)
			r.Get("/imports/{batchID}", s.getImport)
			r.Get("/audit", s.auditList)
			r.Get("/audit/{auditID}", s.auditDetail)
			r.Get("/admin/references", s.adminReferences)
			r.Get("/admin/references/{table}", s.listAdminReferences)
			r.Post("/admin/references/{table}", s.createAdminReference)
			r.Patch("/admin/references/{table}/{id}", s.updateAdminReference)
			r.Post("/admin/references/{table}/{id}/deactivate", s.deactivateAdminReference)
			r.Get("/admin/users", s.listUsers)
			r.Post("/admin/users", s.createUser)
			r.Post("/admin/users/{userID}/deactivate", s.deactivateUser)
			r.Post("/admin/backup", s.runBackup)
			r.Get("/admin/backups", s.listBackups)
			r.Get("/research-cards/export.csv", s.exportCardsCSV)
			r.Get("/research-cards/export.xlsx", s.exportCardsXLSX)
			r.Post("/ai/conclusion-draft", s.aiConclusionDraft)
			r.Post("/ai/nl-search", s.aiNLSearch)
			r.Post("/ai/retrieval", s.aiRetrieval)
			r.Post("/ai/rag-search", s.aiRAGSearch)
		})
	})
	return r
}

func (s *server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *server) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready", "dependency": "postgres"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (s *server) correlationID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("X-Correlation-ID"))
		if id == "" || len(id) > 100 {
			id = newCorrelationID()
		}
		ctx := context.WithValue(r.Context(), correlationContextKey, id)
		w.Header().Set("X-Correlation-ID", id)
		s.logger.Info("request", "method", r.Method, "path", r.URL.Path, "correlation_id", id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

const correlationContextKey contextKey = "correlation_id"

func newCorrelationID() string { return time.Now().UTC().Format("20060102T150405.000000000Z07:00") }

func (s *server) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := s.userFromRequest(r)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Требуется авторизация")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userContextKey, user)))
	})
}

func userFromContext(r *http.Request) currentUser {
	//nolint:forcetypeassert // Protected handlers require the user installed by requireUser.
	return r.Context().Value(userContextKey).(currentUser)
}

func int32Value(value int) int32 {
	if value < -1<<31 || value >= 1<<31 {
		return 0
	}
	return int32(value)
}

func (s *server) hasRole(r *http.Request, roles ...string) bool {
	user := userFromContext(r)
	for _, role := range roles {
		if user.Role == role {
			return true
		}
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Error("failed to write JSON response", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func decodeJSON(r *http.Request, target any) error {
	defer func() {
		if err := r.Body.Close(); err != nil {
			slog.Error("failed to close request body", "error", err)
		}
	}()
	decoder := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
