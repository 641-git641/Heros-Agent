package agentruntime

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/641-git641/Hero-Agent/internal/task"
)

// NewHTTPHandler returns the adapter's internal HTTP API. The token is a
// shared secret between the worker and adapter; an empty token disables auth
// and is only acceptable for local development.
func NewHTTPHandler(svc *Service, token string, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	h := &httpAPI{svc: svc, token: token, logger: logger}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.health)
	mux.HandleFunc("POST /v1/tasks", h.submit)
	mux.HandleFunc("GET /v1/tasks/{id}", h.get)
	mux.HandleFunc("DELETE /v1/tasks/{id}", h.cancel)
	return h.withAuth(mux)
}

type httpAPI struct {
	svc    *Service
	token  string
	logger *slog.Logger
}

func (h *httpAPI) withAuth(next http.Handler) http.Handler {
	if h.token == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(h.token)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *httpAPI) health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "ok\n")
}

func (h *httpAPI) submit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	defer r.Body.Close()

	var in task.TaskEnvelope
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}

	accepted, err := h.svc.Submit(r.Context(), in)
	if err != nil {
		var validation ValidationError
		if errors.As(err, &validation) {
			writeError(w, http.StatusBadRequest, validation.Error())
			return
		}
		h.logger.Error("submit task failed", "error", err)
		writeError(w, http.StatusInternalServerError, "submit task failed")
		return
	}
	writeJSON(w, http.StatusAccepted, accepted)
}

func (h *httpAPI) get(w http.ResponseWriter, r *http.Request) {
	job, err := h.svc.Get(r.PathValue("id"))
	if err != nil {
		if errors.Is(err, ErrTaskNotFound) {
			writeError(w, http.StatusNotFound, "task not found")
			return
		}
		h.logger.Error("get task failed", "error", err)
		writeError(w, http.StatusInternalServerError, "get task failed")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (h *httpAPI) cancel(w http.ResponseWriter, r *http.Request) {
	job, err := h.svc.Cancel(r.Context(), r.PathValue("id"))
	if err != nil {
		if errors.Is(err, ErrTaskNotFound) {
			writeError(w, http.StatusNotFound, "task not found")
			return
		}
		h.logger.Error("cancel task failed", "error", err)
		writeError(w, http.StatusInternalServerError, "cancel task failed")
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(body)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
