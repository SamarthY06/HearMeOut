package auth

import (
	"encoding/json"
	"errors"
	"net/http"
)

// Handler exposes auth HTTP endpoints.
type Handler struct {
	svc *Service
}

// NewHandler builds the auth HTTP handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// RegisterRoutes mounts auth routes on the mux. Protected routes are wrapped
// with the auth middleware.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/auth/otp/request", h.requestOTP)
	mux.HandleFunc("POST /v1/auth/otp/verify", h.verifyOTP)
	mux.HandleFunc("POST /v1/auth/refresh", h.refresh)
	mux.Handle("GET /v1/me", h.svc.Middleware()(http.HandlerFunc(h.me)))
	// Required by App Store Guideline 5.1.1(v): any app with account creation
	// must provide in-app account deletion.
	mux.Handle("DELETE /v1/me", h.svc.Middleware()(http.HandlerFunc(h.deleteMe)))
}

type otpRequestBody struct {
	Phone string `json:"phone"`
}

type otpVerifyBody struct {
	Phone string `json:"phone"`
	Role  string `json:"role"`
	Code  string `json:"code"`
}

type refreshBody struct {
	RefreshToken string `json:"refresh_token"`
}

type accountDTO struct {
	ID                 string  `json:"id"`
	Role               string  `json:"role"`
	Alias              string  `json:"alias"`
	Gender             *string `json:"gender,omitempty"`
	Onboarded          bool    `json:"onboarded"`
	IsListener         bool    `json:"is_listener"`
	ListenerVerified   bool    `json:"listener_verified"`
	VerificationStatus *string `json:"verification_status"`
}

func toDTO(a Account) accountDTO {
	return accountDTO{
		ID:                 a.ID.String(),
		Role:               a.Role,
		Alias:              a.Alias,
		Gender:             a.Gender,
		Onboarded:          a.Onboarded,
		IsListener:         a.IsListener,
		ListenerVerified:   a.ListenerVerified,
		VerificationStatus: a.VerificationStatus,
	}
}

func (h *Handler) requestOTP(w http.ResponseWriter, r *http.Request) {
	var body otpRequestBody
	if !decode(w, r, &body) {
		return
	}
	if err := h.svc.RequestOTP(r.Context(), body.Phone); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "otp_sent"})
}

func (h *Handler) verifyOTP(w http.ResponseWriter, r *http.Request) {
	var body otpVerifyBody
	if !decode(w, r, &body) {
		return
	}
	acc, tokens, err := h.svc.VerifyOTP(r.Context(), body.Phone, body.Role, body.Code)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": toDTO(acc), "tokens": tokens})
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	var body refreshBody
	if !decode(w, r, &body) {
		return
	}
	tokens, err := h.svc.Refresh(r.Context(), body.RefreshToken)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	p, ok := PrincipalFrom(r.Context())
	if !ok {
		writeError(w, ErrInvalidToken)
		return
	}
	acc, err := h.svc.Me(r.Context(), p.AccountID)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": toDTO(acc)})
}

func (h *Handler) deleteMe(w http.ResponseWriter, r *http.Request) {
	p, ok := PrincipalFrom(r.Context())
	if !ok {
		writeError(w, ErrInvalidToken)
		return
	}
	if err := h.svc.DeleteMe(r.Context(), p.AccountID); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// --- helpers ---

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, errorBody("bad_request", "invalid JSON body"))
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func errorBody(code, msg string) map[string]any {
	return map[string]any{"error": map[string]string{"code": code, "message": msg}}
}

// writeError maps domain errors to HTTP status codes without leaking internals.
func writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrInvalidInput):
		writeJSON(w, http.StatusBadRequest, errorBody("invalid_input", "invalid phone or role"))
	case errors.Is(err, ErrOTPTooSoon):
		writeJSON(w, http.StatusTooManyRequests, errorBody("otp_too_soon", "please wait before requesting another code"))
	case errors.Is(err, ErrOTPRateLimited):
		writeJSON(w, http.StatusTooManyRequests, errorBody("otp_rate_limited", "too many requests, try later"))
	case errors.Is(err, ErrOTPTooManyAttempt):
		writeJSON(w, http.StatusTooManyRequests, errorBody("otp_too_many_attempts", "too many attempts, request a new code"))
	case errors.Is(err, ErrOTPExpired):
		writeJSON(w, http.StatusBadRequest, errorBody("otp_expired", "code expired or not requested"))
	case errors.Is(err, ErrOTPInvalid):
		writeJSON(w, http.StatusUnauthorized, errorBody("otp_invalid", "incorrect code"))
	case errors.Is(err, ErrInvalidToken):
		writeJSON(w, http.StatusUnauthorized, errorBody("invalid_token", "invalid or expired token"))
	case errors.Is(err, ErrAccountNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("not_found", "account not found"))
	default:
		writeJSON(w, http.StatusInternalServerError, errorBody("internal", "something went wrong"))
	}
}
