package auth

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/hearmeout/hearmeout/services/server/internal/auth/social"
)

// Handler exposes auth HTTP endpoints.
type Handler struct {
	svc      *Service
	devLogin bool // when true, mounts the /v1/auth/dev backdoor (demo/QA only)
}

// NewHandler builds the auth HTTP handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// SetDevLogin enables the email-only dev login backdoor (off by default).
func (h *Handler) SetDevLogin(on bool) { h.devLogin = on }

// RegisterRoutes mounts auth routes on the mux. Protected routes are wrapped
// with the auth middleware.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	// Social sign-in (identity). Phone-OTP has been retired.
	mux.HandleFunc("POST /v1/auth/google", h.google)
	mux.HandleFunc("POST /v1/auth/apple", h.apple)
	if h.devLogin {
		mux.HandleFunc("POST /v1/auth/dev", h.dev)
	}
	mux.HandleFunc("POST /v1/auth/refresh", h.refresh)
	mux.Handle("GET /v1/me", h.svc.Middleware()(http.HandlerFunc(h.me)))
	// Required by App Store Guideline 5.1.1(v): any app with account creation
	// must provide in-app account deletion.
	mux.Handle("DELETE /v1/me", h.svc.Middleware()(http.HandlerFunc(h.deleteMe)))
	// Collect + validate the member's phone as a contact attribute (not identity,
	// not OTP-verified).
	mux.Handle("POST /v1/me/phone", h.svc.Middleware()(http.HandlerFunc(h.setPhone)))
	// Record per-role agreement acceptance (seeker at onboarding, listener at
	// verification). Idempotent.
	mux.Handle("POST /v1/me/agreements", h.svc.Middleware()(http.HandlerFunc(h.acceptAgreement)))
}

type googleBody struct {
	IDToken string `json:"id_token"`
}

type appleBody struct {
	IdentityToken string `json:"identity_token"`
}

type phoneBody struct {
	Phone string `json:"phone"`
}

type refreshBody struct {
	RefreshToken string `json:"refresh_token"`
}

type agreementBody struct {
	Role string `json:"role"`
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
	// Per-role agreement acceptance, so the client knows whether to show each
	// agreement (seeker at onboarding, listener at verification).
	SeekerAgreementAccepted   bool `json:"seeker_agreement_accepted"`
	ListenerAgreementAccepted bool `json:"listener_agreement_accepted"`
}

func toDTO(a Account) accountDTO {
	return accountDTO{
		ID:                        a.ID.String(),
		Role:                      a.Role,
		Alias:                     a.Alias,
		Gender:                    a.Gender,
		Onboarded:                 a.Onboarded,
		IsListener:                a.IsListener,
		ListenerVerified:          a.ListenerVerified,
		VerificationStatus:        a.VerificationStatus,
		SeekerAgreementAccepted:   a.SeekerAgreementAccepted,
		ListenerAgreementAccepted: a.ListenerAgreementAccepted,
	}
}

func (h *Handler) google(w http.ResponseWriter, r *http.Request) {
	var body googleBody
	if !decode(w, r, &body) {
		return
	}
	acc, tokens, err := h.svc.LoginWithGoogle(r.Context(), body.IDToken)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": toDTO(acc), "tokens": tokens})
}

func (h *Handler) apple(w http.ResponseWriter, r *http.Request) {
	var body appleBody
	if !decode(w, r, &body) {
		return
	}
	acc, tokens, err := h.svc.LoginWithApple(r.Context(), body.IdentityToken)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": toDTO(acc), "tokens": tokens})
}

func (h *Handler) dev(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email string `json:"email"`
	}
	if !decode(w, r, &body) {
		return
	}
	acc, tokens, err := h.svc.LoginDev(r.Context(), body.Email)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": toDTO(acc), "tokens": tokens})
}

func (h *Handler) setPhone(w http.ResponseWriter, r *http.Request) {
	p, ok := PrincipalFrom(r.Context())
	if !ok {
		writeError(w, ErrInvalidToken)
		return
	}
	var body phoneBody
	if !decode(w, r, &body) {
		return
	}
	e164, err := h.svc.SetPhone(r.Context(), p.AccountID, body.Phone)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"phone": e164})
}

func (h *Handler) acceptAgreement(w http.ResponseWriter, r *http.Request) {
	p, ok := PrincipalFrom(r.Context())
	if !ok {
		writeError(w, ErrInvalidToken)
		return
	}
	var body agreementBody
	if !decode(w, r, &body) {
		return
	}
	acc, err := h.svc.AcceptAgreement(r.Context(), p.AccountID, body.Role)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"seeker_agreement_accepted":   acc.SeekerAgreementAccepted,
		"listener_agreement_accepted": acc.ListenerAgreementAccepted,
	})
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
		writeJSON(w, http.StatusBadRequest, errorBody("invalid_input", "invalid input"))
	case errors.Is(err, ErrProviderDisabled):
		writeJSON(w, http.StatusServiceUnavailable, errorBody("provider_disabled", "this sign-in method is unavailable"))
	case errors.Is(err, social.ErrInvalidToken):
		writeJSON(w, http.StatusUnauthorized, errorBody("invalid_token", "sign-in could not be verified"))
	case errors.Is(err, ErrInvalidPhone):
		writeJSON(w, http.StatusBadRequest, errorBody("invalid_phone", "enter a valid phone number"))
	case errors.Is(err, ErrPhoneNotLive):
		writeJSON(w, http.StatusBadRequest, errorBody("phone_unreachable", "this number could not be verified"))
	case errors.Is(err, ErrInvalidToken):
		writeJSON(w, http.StatusUnauthorized, errorBody("invalid_token", "invalid or expired token"))
	case errors.Is(err, ErrAccountNotFound):
		writeJSON(w, http.StatusNotFound, errorBody("not_found", "account not found"))
	default:
		writeJSON(w, http.StatusInternalServerError, errorBody("internal", "something went wrong"))
	}
}
