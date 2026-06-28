package wallet

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
)

// Handler exposes wallet HTTP endpoints (all authenticated).
type Handler struct {
	repo   *Repo
	authMW func(http.Handler) http.Handler
	dev    bool // enables the dev-only top-up (no real payment) for testing
}

// NewHandler builds the wallet handler. dev enables /v1/wallet/dev-topup.
func NewHandler(repo *Repo, authMW func(http.Handler) http.Handler, dev bool) *Handler {
	return &Handler{repo: repo, authMW: authMW, dev: dev}
}

// RegisterRoutes mounts wallet routes.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/wallet", h.authMW(http.HandlerFunc(h.balance)))
	mux.Handle("GET /v1/listener/earnings", h.authMW(http.HandlerFunc(h.earnings)))
	if h.dev {
		mux.Handle("POST /v1/wallet/dev-topup", h.authMW(http.HandlerFunc(h.devTopup)))
	}
}

func (h *Handler) earnings(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	e, err := h.repo.ListenerEarnings(r.Context(), p.AccountID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load earnings")
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (h *Handler) balance(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	bal, err := h.repo.Balance(r.Context(), p.AccountID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load balance")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"balance_paise": bal})
}

type devTopupBody struct {
	AmountPaise int64 `json:"amount_paise"`
}

// devTopup credits the wallet without a real payment — dev/test only.
func (h *Handler) devTopup(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	var body devTopupBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&body); err != nil || body.AmountPaise <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid_input", "amount_paise must be positive")
		return
	}
	bal, err := h.repo.Topup(r.Context(), p.AccountID, body.AmountPaise, "dev:"+uuid.NewString())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "topup failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"balance_paise": bal})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}
