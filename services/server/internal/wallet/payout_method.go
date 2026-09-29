package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/auth"
	"github.com/jackc/pgx/v5"
)

// minWithdrawPaise is the floor for an on-demand "Withdraw now" (keeps per-payout
// fees sensible). Weekly auto-batch pays out any positive balance.
const minWithdrawPaise int64 = 10000 // ₹100

// PayoutMethod is where a listener receives their earnings + how often.
type PayoutMethod struct {
	Method   string `json:"method"` // "upi" | "bank"
	UPIID    string `json:"upi_id,omitempty"`
	BankName string `json:"bank_name,omitempty"`
	Cadence  string `json:"cadence"` // "weekly" | "instant"
	Verified bool   `json:"verified"`
	Set      bool   `json:"set"` // whether a method exists at all
}

// upiRe matches a UPI VPA: handle@psp (e.g. name.surname@oksbi, 9876543210@ybl).
var upiRe = regexp.MustCompile(`^[a-zA-Z0-9.\-_]{2,256}@[a-zA-Z][a-zA-Z0-9.\-]{1,64}$`)

// ErrInvalidUPI is returned for a malformed UPI id.
var ErrInvalidUPI = errors.New("wallet: invalid UPI id")

// Withdrawal errors.
var (
	ErrNoPayoutMethod  = errors.New("wallet: no payout method set")
	ErrBelowMinPayout  = errors.New("wallet: below minimum withdrawal")
	ErrNothingToPayout = errors.New("wallet: no balance to withdraw")
)

// SetCadence updates how a listener is paid out (weekly batch vs instant).
func (r *Repo) SetCadence(ctx context.Context, accountID uuid.UUID, cadence string) error {
	if cadence != "weekly" && cadence != "instant" {
		cadence = "weekly"
	}
	_, err := r.pool.Exec(ctx,
		`UPDATE listener_payout_methods SET cadence=$2, updated_at=now() WHERE account_id=$1`,
		accountID, cadence)
	return err
}

// Withdraw moves the listener's withdrawable earnings into a pending payout
// that an operator settles manually (see payout_admin.go: PendingPayouts /
// MarkPayoutPaid / RefundPayout). It is ONE transaction: the wallet row is
// locked, the withdrawable amount is recomputed under that lock, and the debit
// plus the listener_payouts row commit together. So a crash or DB fault can
// never debit the wallet without leaving a payout row to pay or refund, and two
// concurrent withdrawals (or a withdrawal racing an admin PayEarnings) serialize
// on the lock: the second sees nothing left and returns ErrNothingToPayout.
// kind="instant" (on-demand, enforces the min) or "weekly" (batch, any balance).
func (r *Repo) Withdraw(ctx context.Context, accountID uuid.UUID, kind string) (int64, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)

	net, err := withdrawableTx(ctx, tx, accountID)
	if err != nil {
		return 0, err
	}
	var upi *string
	err = tx.QueryRow(ctx, `SELECT upi_id FROM listener_payout_methods WHERE account_id=$1`, accountID).Scan(&upi)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (upi == nil || *upi == "")) {
		return 0, ErrNoPayoutMethod
	}
	if err != nil {
		return 0, err
	}
	if net <= 0 {
		return 0, ErrNothingToPayout
	}
	if kind == "instant" && net < minWithdrawPaise {
		return 0, ErrBelowMinPayout
	}
	payoutID := uuid.New()
	idem := "payout:" + payoutID.String()
	if _, err := moveTx(ctx, tx, accountID, kindPayout, -net, "payout", payoutID.String(), idem); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO listener_payouts (id, listener_id, amount_paise, status, upi_id, kind)
		 VALUES ($1,$2,$3,'pending',$4,$5)`, payoutID, accountID, net, *upi, kind); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return net, nil
}

// PendingWeeklyPayouts queues a weekly batch: every listener with cadence='weekly'
// and a positive balance gets their balance moved into a pending payout. Returns
// the count queued. Driven by a scheduled worker.
func (r *Repo) RunWeeklyPayouts(ctx context.Context) (int, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT pm.account_id FROM listener_payout_methods pm
		   JOIN wallets w ON w.account_id = pm.account_id
		  WHERE pm.cadence='weekly' AND pm.upi_id IS NOT NULL AND w.balance_paise > 0`)
	if err != nil {
		return 0, err
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	n := 0
	for _, id := range ids {
		if _, err := r.Withdraw(ctx, id, "weekly"); err == nil {
			n++
		}
	}
	return n, nil
}

// SetUPI upserts a listener's UPI payout id (validated). Setting a new method
// clears the prior verified flag (it must be re-verified by a test payout).
func (r *Repo) SetUPI(ctx context.Context, accountID uuid.UUID, upi string) error {
	upi = strings.TrimSpace(upi)
	if !upiRe.MatchString(upi) {
		return ErrInvalidUPI
	}
	_, err := r.pool.Exec(ctx,
		`INSERT INTO listener_payout_methods (account_id, method, upi_id, verified, updated_at)
		 VALUES ($1,'upi',$2,false,now())
		 ON CONFLICT (account_id) DO UPDATE
		   SET method='upi', upi_id=EXCLUDED.upi_id, bank_account=NULL, bank_ifsc=NULL,
		       bank_name=NULL, verified=false, updated_at=now()`,
		accountID, upi)
	return err
}

// GetPayoutMethod returns the listener's payout method (Set=false if none).
func (r *Repo) GetPayoutMethod(ctx context.Context, accountID uuid.UUID) (PayoutMethod, error) {
	var m PayoutMethod
	var upi, bankName *string
	err := r.pool.QueryRow(ctx,
		`SELECT method, upi_id, bank_name, cadence, verified FROM listener_payout_methods WHERE account_id=$1`,
		accountID).Scan(&m.Method, &upi, &bankName, &m.Cadence, &m.Verified)
	if errors.Is(err, pgx.ErrNoRows) {
		return PayoutMethod{Set: false, Cadence: "weekly"}, nil
	}
	if err != nil {
		return PayoutMethod{}, err
	}
	m.Set = true
	if upi != nil {
		// Mask for display: show only the @psp part + first 2 chars.
		m.UPIID = maskUPI(*upi)
	}
	if bankName != nil {
		m.BankName = *bankName
	}
	return m, nil
}

func maskUPI(upi string) string {
	at := strings.IndexByte(upi, '@')
	if at <= 2 {
		return upi
	}
	return upi[:2] + strings.Repeat("•", at-2) + upi[at:]
}

// ListenerCap reports whether an account is a verified listener. Only verified
// listeners may register a payout method, change cadence, or withdraw earnings.
// Implemented by profile.Repo — the SAME capability check that gates going
// available (see session.Handler.setAvailability).
type ListenerCap interface {
	IsVerifiedListener(ctx context.Context, id uuid.UUID) (bool, error)
}

// PayoutHandler exposes the listener payout-method endpoints.
type PayoutHandler struct {
	repo   *Repo
	authMW func(http.Handler) http.Handler
	cap    ListenerCap
}

// NewPayoutHandler builds the payout handler. cap gates the money-movement
// endpoints (register method, cadence, withdraw) to verified listeners only —
// without it any authenticated account could register a UPI and withdraw.
func NewPayoutHandler(repo *Repo, authMW func(http.Handler) http.Handler, cap ListenerCap) *PayoutHandler {
	return &PayoutHandler{repo: repo, authMW: authMW, cap: cap}
}

// requireListener enforces that the caller is a verified listener before any
// payout mutation. On success it returns the principal and true; on failure it
// has already written the error response (403 not_a_listener for non-listeners).
func (h *PayoutHandler) requireListener(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, _ := auth.PrincipalFrom(r.Context())
	if h.cap != nil {
		ok, err := h.cap.IsVerifiedListener(r.Context(), p.AccountID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "internal", "could not check listener status")
			return p, false
		}
		if !ok {
			writeErr(w, http.StatusForbidden, "not_a_listener", "become a verified listener first")
			return p, false
		}
	}
	return p, true
}

// RegisterRoutes mounts the payout-method routes.
func (h *PayoutHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("GET /v1/me/payout", h.authMW(http.HandlerFunc(h.get)))
	mux.Handle("POST /v1/me/payout", h.authMW(http.HandlerFunc(h.setUPI)))
	mux.Handle("POST /v1/me/payout/cadence", h.authMW(http.HandlerFunc(h.setCadence)))
	mux.Handle("POST /v1/me/payout/withdraw", h.authMW(http.HandlerFunc(h.withdraw)))
}

func (h *PayoutHandler) setCadence(w http.ResponseWriter, r *http.Request) {
	p, ok := h.requireListener(w, r)
	if !ok {
		return
	}
	var body struct {
		Cadence string `json:"cadence"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body)
	if err := h.repo.SetCadence(r.Context(), p.AccountID, body.Cadence); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not update preference")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"cadence": body.Cadence})
}

func (h *PayoutHandler) withdraw(w http.ResponseWriter, r *http.Request) {
	p, ok := h.requireListener(w, r)
	if !ok {
		return
	}
	amount, err := h.repo.Withdraw(r.Context(), p.AccountID, "instant")
	if err != nil {
		switch {
		case errors.Is(err, ErrNoPayoutMethod):
			writeErr(w, http.StatusBadRequest, "no_payout_method", "add your UPI ID first")
		case errors.Is(err, ErrBelowMinPayout):
			writeErr(w, http.StatusBadRequest, "below_min", "you can withdraw once you've earned at least ₹100")
		case errors.Is(err, ErrNothingToPayout):
			writeErr(w, http.StatusBadRequest, "nothing_to_withdraw", "no balance to withdraw yet")
		default:
			writeErr(w, http.StatusInternalServerError, "internal", "could not start withdrawal")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"withdrawn_paise": amount, "status": "processing"})
}

func (h *PayoutHandler) get(w http.ResponseWriter, r *http.Request) {
	p, _ := auth.PrincipalFrom(r.Context())
	m, err := h.repo.GetPayoutMethod(r.Context(), p.AccountID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "could not load payout details")
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (h *PayoutHandler) setUPI(w http.ResponseWriter, r *http.Request) {
	p, ok := h.requireListener(w, r)
	if !ok {
		return
	}
	var body struct {
		UPIID string `json:"upi_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_input", "invalid body")
		return
	}
	if err := h.repo.SetUPI(r.Context(), p.AccountID, body.UPIID); err != nil {
		if errors.Is(err, ErrInvalidUPI) {
			writeErr(w, http.StatusBadRequest, "invalid_upi", "enter a valid UPI ID like name@bank")
			return
		}
		writeErr(w, http.StatusInternalServerError, "internal", "could not save payout details")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"saved": true})
}
