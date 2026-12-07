// Package api is the HTTP surface. Handlers decode, call the otp service and
// encode; every rule lives in the service.
package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/orshih6/otpgate/internal/otp"
	"github.com/orshih6/otpgate/internal/wire"
)

// HeaderAPIKey carries the key. Authorization is deliberately not read.
const HeaderAPIKey = "X-API-Key"

// Handler serves the API.
type Handler struct {
	svc     *otp.Service
	keys    [][32]byte
	timeout time.Duration
	log     *slog.Logger
}

// NewHandler builds the API handler. Keys are kept as hashes so comparing
// them takes the same time whatever their length.
func NewHandler(svc *otp.Service, apiKeys []string, timeout time.Duration, log *slog.Logger) *Handler {
	h := &Handler{svc: svc, timeout: timeout, log: log}
	for _, k := range apiKeys {
		h.keys = append(h.keys, sha256.Sum256([]byte(k)))
	}
	return h
}

// Routes builds the router.
func (h *Handler) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(requestID, middleware.RealIP, recoverPanics(h.log), requestLogger(h.log))
	if h.timeout > 0 {
		r.Use(middleware.Timeout(h.timeout))
	}

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Get("/readyz", h.ready)

	r.Group(func(r chi.Router) {
		r.Use(h.authenticate)
		r.Get("/channels", h.channels)
		r.Post("/otp/send", h.send)
		r.Post("/otp/verify", h.verify)
	})
	return r
}

func (h *Handler) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := sha256.Sum256([]byte(strings.TrimSpace(r.Header.Get(HeaderAPIKey))))
		ok := 0
		for _, k := range h.keys {
			ok |= subtle.ConstantTimeCompare(got[:], k[:])
		}
		if ok != 1 {
			respondError(w, r, http.StatusUnauthorized, wire.ErrorBody{Code: "unauthorized", Message: "missing or unknown " + HeaderAPIKey})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	sqlDB, err := h.svc.DB.DB()
	if err == nil {
		err = sqlDB.PingContext(ctx)
	}
	if err != nil {
		respondJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "database unavailable"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) channels(w http.ResponseWriter, _ *http.Request) {
	respondJSON(w, http.StatusOK, wire.ChannelsResponse{Channels: h.svc.Channels.Configured()})
}

func (h *Handler) send(w http.ResponseWriter, r *http.Request) {
	var req wire.SendRequest
	if !decode(w, r, &req) {
		return
	}
	v, err := h.svc.Send(r.Context(), otp.SendInput{Phone: req.Phone, Channel: req.Channel, Locale: req.Locale})
	if err != nil {
		h.respondServiceError(w, r, err)
		return
	}
	respondJSON(w, http.StatusCreated, wire.Sent(v, h.svc.Limits.Cooldown))
}

func (h *Handler) verify(w http.ResponseWriter, r *http.Request) {
	var req wire.VerifyRequest
	if !decode(w, r, &req) {
		return
	}
	v, err := h.svc.Verify(r.Context(), req.Phone, req.Code)
	if err != nil {
		h.respondServiceError(w, r, err)
		return
	}
	respondJSON(w, http.StatusOK, wire.Verified(v))
}

// respondServiceError maps a service refusal to its status; anything else is
// a 500 whose details stay in the log.
func (h *Handler) respondServiceError(w http.ResponseWriter, r *http.Request, err error) {
	if e, ok := otp.AsError(err); ok {
		if e.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(e.RetryAfter))
		}
		respondError(w, r, e.Status, wire.ErrorBody{
			Code: e.Code, Message: e.Message, RetryAfter: e.RetryAfter, AttemptsLeft: e.AttemptsLeft,
		})
		return
	}
	h.log.Error("request failed", "error", err, "path", r.URL.Path, "request_id", RequestIDFrom(r.Context()))
	respondError(w, r, http.StatusInternalServerError, wire.ErrorBody{Code: "internal_error", Message: "internal server error"})
}
