package admin

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/chatlog"
	"github.com/hearmeout/hearmeout/services/server/internal/safety"
	"github.com/hearmeout/hearmeout/services/server/internal/transcript"
	"github.com/jackc/pgx/v5/pgxpool"
)

type fakeAvail struct{ ids map[string]bool }

func (f fakeAvail) AvailableIDs(_ context.Context, _ int64) (map[string]bool, error) {
	return f.ids, nil
}

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("HMO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("integration test: set HMO_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("pg: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`TRUNCATE accounts, profiles, listeners, sessions, messages, transcript_segments, moderation_flags, safety_verdicts, admins, admin_audit RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	t.Cleanup(func() { pool.Close() })
	return pool
}

func mkAccount(t *testing.T, pool *pgxpool.Pool, alias string, listener bool, verified bool) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var id uuid.UUID
	h := uuid.New()
	if err := pool.QueryRow(ctx, `INSERT INTO accounts (phone_hash, role) VALUES ($1,'seeker') RETURNING id`, h[:]).Scan(&id); err != nil {
		t.Fatalf("account: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO profiles (account_id, alias, onboarded) VALUES ($1,$2,true)`, id, alias); err != nil {
		t.Fatalf("profile: %v", err)
	}
	if listener {
		status := "pending"
		if verified {
			status = "verified"
		}
		if _, err := pool.Exec(ctx,
			`INSERT INTO listeners (account_id, bio, verification_status) VALUES ($1,'hi',$2::verification_status)`, id, status); err != nil {
			t.Fatalf("listener: %v", err)
		}
	}
	return id
}

func TestAdmin_AuthAndTokens(t *testing.T) {
	pool := testPool(t)
	repo := NewRepo(pool, chatlog.NewRepo(pool, nil), transcript.NewRepo(pool, nil), safety.NewRepo(pool), fakeAvail{}, nil)
	ctx := context.Background()

	if err := repo.EnsureAdmin(ctx, "Admin", "s3cret-pass"); err != nil {
		t.Fatalf("EnsureAdmin: %v", err)
	}
	// idempotent re-bootstrap (e.g. password rotation).
	if err := repo.EnsureAdmin(ctx, "admin", "s3cret-pass"); err != nil {
		t.Fatalf("EnsureAdmin idempotent: %v", err)
	}

	id, err := repo.Authenticate(ctx, "admin", "s3cret-pass", "")
	if err != nil {
		t.Fatalf("Authenticate good: %v", err)
	}
	if _, err := repo.Authenticate(ctx, "admin", "wrong", ""); err != ErrInvalidCredentials {
		t.Errorf("bad password = %v, want ErrInvalidCredentials", err)
	}
	if _, err := repo.Authenticate(ctx, "ghost", "x", ""); err != ErrInvalidCredentials {
		t.Errorf("unknown user = %v, want ErrInvalidCredentials", err)
	}

	issuer := NewTokenIssuer("admin-key")
	tok, ttl, err := issuer.Issue(id, "admin")
	if err != nil || ttl <= 0 {
		t.Fatalf("Issue: %v ttl=%d", err, ttl)
	}
	gotID, gotUser, err := issuer.Parse(tok)
	if err != nil || gotID != id || gotUser != "admin" {
		t.Fatalf("Parse = %s/%s/%v, want %s/admin", gotID, gotUser, err, id)
	}
	// wrong key rejected.
	if _, _, err := NewTokenIssuer("other").Parse(tok); err != ErrInvalidToken {
		t.Errorf("wrong-key parse = %v, want ErrInvalidToken", err)
	}
}

func TestAdmin_MonitoringAndActions(t *testing.T) {
	pool := testPool(t)
	chat := chatlog.NewRepo(pool, nil)
	safetyRepo := safety.NewRepo(pool)
	sink := chatlog.NewSink(chat, safetyRepo)
	scanner := safety.NewRuleScanner()
	ctx := context.Background()

	seeker := mkAccount(t, pool, "Jai", false, false)
	listener := mkAccount(t, pool, "Meera", true, false) // pending verification

	trRepo := transcript.NewRepo(pool, nil)
	trSvc := transcript.NewService(trRepo, scanner, safetyRepo, nil, nil)
	repo := NewRepo(pool, chat, trRepo, safetyRepo, fakeAvail{ids: map[string]bool{listener.String(): true}}, nil)

	// a session with a benign + a scam message
	var sessionID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO sessions (seeker_id, listener_id, mode, status, intent)
		 VALUES ($1,$2,'chat','active','feeling low') RETURNING id`, seeker, listener).Scan(&sessionID); err != nil {
		t.Fatalf("session: %v", err)
	}
	benign, _ := scanner.Scan(ctx, "hi, rough day", nil)
	scam, _ := scanner.Scan(ctx, "send money to my upi please", nil)
	_ = sink.Persist(ctx, sessionID, seeker, "Jai", "hi, rough day", "c1", time.Now(), benign)
	_ = sink.Persist(ctx, sessionID, listener, "Meera", "send money to my upi please", "c2", time.Now(), scam)

	// A call transcript segment for the same session, with a scam line that the
	// safety scanner should flag with source='transcript'.
	if _, _, err := trSvc.Ingest(ctx, transcript.IngestInput{
		SessionID: sessionID, SpeakerID: &listener,
		Text: "just send the money to my upi and i will guarantee a prize", IsFinal: true,
	}); err != nil {
		t.Fatalf("transcript ingest: %v", err)
	}

	// Online lists the available listener.
	online, err := repo.Online(ctx)
	if err != nil || len(online) != 1 || online[0].Alias != "Meera" {
		t.Fatalf("Online = %+v err=%v, want [Meera]", online, err)
	}

	// Sessions (all) shows the session with aliases and a flag count > 0.
	sessions, err := repo.Sessions(ctx, false, 50)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("Sessions = %d err=%v, want 1", len(sessions), err)
	}
	if sessions[0].SeekerAlias != "Jai" || sessions[0].ListenerAlias != "Meera" {
		t.Errorf("aliases = %s/%s, want Jai/Meera", sessions[0].SeekerAlias, sessions[0].ListenerAlias)
	}
	if sessions[0].FlagCount == 0 {
		t.Error("expected flag count > 0")
	}

	// SessionDetail returns messages + flags.
	detail, err := repo.SessionDetail(ctx, sessionID)
	if err != nil {
		t.Fatalf("SessionDetail: %v", err)
	}
	if len(detail.Messages) != 2 {
		t.Errorf("messages = %d, want 2", len(detail.Messages))
	}
	if len(detail.Transcripts) != 1 {
		t.Errorf("transcripts = %d, want 1", len(detail.Transcripts))
	} else if detail.Transcripts[0].SpeakerRole != "listener" || detail.Transcripts[0].SpeakerAlias != "Meera" {
		t.Errorf("transcript speaker = %s/%s, want listener/Meera",
			detail.Transcripts[0].SpeakerRole, detail.Transcripts[0].SpeakerAlias)
	}
	if len(detail.Flags) == 0 {
		t.Error("expected flags in detail")
	}
	var hasTranscriptFlag bool
	for _, f := range detail.Flags {
		if f.Source == "transcript" {
			hasTranscriptFlag = true
		}
	}
	if !hasTranscriptFlag {
		t.Error("expected at least one flag with source='transcript'")
	}

	// Flags (open only) returns the unresolved flag, then resolve it.
	flags, err := repo.Flags(ctx, true, 100)
	if err != nil || len(flags) == 0 {
		t.Fatalf("Flags open = %d err=%v, want >=1", len(flags), err)
	}
	fid, _ := uuid.Parse(flags[0].ID)
	if err := repo.ResolveFlag(ctx, fid); err != nil {
		t.Fatalf("ResolveFlag: %v", err)
	}
	if after, _ := repo.Flags(ctx, true, 100); len(after) >= len(flags) {
		t.Errorf("open flags did not shrink after resolve: %d -> %d", len(flags), len(after))
	}

	// VerifyListener flips pending -> verified.
	if err := repo.VerifyListener(ctx, listener); err != nil {
		t.Fatalf("VerifyListener: %v", err)
	}
	var status string
	_ = pool.QueryRow(ctx, `SELECT verification_status FROM listeners WHERE account_id=$1`, listener).Scan(&status)
	if status != "verified" {
		t.Errorf("listener status = %q, want verified", status)
	}

	// SuspendAccount sets status.
	if err := repo.SuspendAccount(ctx, seeker); err != nil {
		t.Fatalf("SuspendAccount: %v", err)
	}
	var accStatus string
	_ = pool.QueryRow(ctx, `SELECT status FROM accounts WHERE id=$1`, seeker).Scan(&accStatus)
	if accStatus != "suspended" {
		t.Errorf("account status = %q, want suspended", accStatus)
	}
}
