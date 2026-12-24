package sqlite_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/simplecms/simplecms/internal/domain"
	"github.com/simplecms/simplecms/internal/repository/sqlite"
)

func openPhase11TestDB(t *testing.T, inMemory bool) *sqlite.DB {
	t.Helper()
	ctx := context.Background()
	dbPath := ":memory:"
	if !inMemory {
		dbPath = filepath.Join(t.TempDir(), "phase11.db")
	}
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate core: %v", err)
	}
	ddl, err := os.ReadFile(filepath.Join("..", "..", "modules", "core", "migrations", "0006_phase11_security.sql"))
	if err != nil {
		t.Fatalf("read 0006_phase11_security.sql: %v", err)
	}
	if _, err := db.SQL().ExecContext(ctx, string(ddl)); err != nil {
		t.Fatalf("apply 0006_phase11_security.sql: %v", err)
	}
	return db
}

func TestSecurityAuthRepoTOTPAndStepReplay(t *testing.T) {
	ctx := context.Background()
	db := openPhase11TestDB(t, true)
	repo := sqlite.NewSecurityAuthRepo(db)

	if _, err := repo.GetTOTP(ctx, 1); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	rec := &domain.UserTOTP{
		UserID:       1,
		SecretEnc:    "v1:encrypted",
		Enabled:      false,
		LastUsedStep: 100,
		CreatedAt:    now,
	}
	if err := repo.UpsertTOTP(ctx, rec); err != nil {
		t.Fatalf("UpsertTOTP: %v", err)
	}

	got, err := repo.GetTOTP(ctx, 1)
	if err != nil {
		t.Fatalf("GetTOTP: %v", err)
	}
	if got.Enabled || got.SecretEnc != "v1:encrypted" || got.LastUsedStep != 100 {
		t.Fatalf("unexpected totp record: %+v", got)
	}

	// Same or older step must be rejected with ErrConflict.
	if err := repo.UpdateTOTPLastUsedStep(ctx, 1, 100); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict for same step, got %v", err)
	}
	if err := repo.UpdateTOTPLastUsedStep(ctx, 1, 99); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict for older step, got %v", err)
	}
	if err := repo.UpdateTOTPLastUsedStep(ctx, 1, 101); err != nil {
		t.Fatalf("expected success for newer step, got %v", err)
	}
	if err := repo.UpdateTOTPLastUsedStep(ctx, 999, 101); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing user, got %v", err)
	}

	// Enable via upsert
	rec.Enabled = true
	rec.VerifiedAt = &now
	rec.LastUsedStep = 102
	if err := repo.UpsertTOTP(ctx, rec); err != nil {
		t.Fatalf("UpsertTOTP update: %v", err)
	}
	got, _ = repo.GetTOTP(ctx, 1)
	if !got.Enabled || got.VerifiedAt == nil || got.LastUsedStep != 102 {
		t.Fatalf("expected enabled totp, got %+v", got)
	}

	if err := repo.DeleteTOTP(ctx, 1); err != nil {
		t.Fatalf("DeleteTOTP: %v", err)
	}
	if _, err := repo.GetTOTP(ctx, 1); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestSecurityAuthRepoRecoveryCodesAtomicConcurrency(t *testing.T) {
	ctx := context.Background()
	db := openPhase11TestDB(t, false)
	repo := sqlite.NewSecurityAuthRepo(db)

	if err := repo.ReplaceRecoveryCodes(ctx, 7, []string{"hash-1", "hash-2", ""}); err != nil {
		t.Fatalf("ReplaceRecoveryCodes: %v", err)
	}
	unused, err := repo.ListUnusedRecoveryCodes(ctx, 7)
	if err != nil || len(unused) != 2 {
		t.Fatalf("expected 2 unused codes, got %d err=%v", len(unused), err)
	}
	count, err := repo.CountUnusedRecoveryCodes(ctx, 7)
	if err != nil || count != 2 {
		t.Fatalf("expected count=2, got %d err=%v", count, err)
	}

	// Race 12 goroutines attempting to consume the same recovery code simultaneously.
	const workers = 12
	start := make(chan struct{})
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			ok, err := repo.MarkRecoveryCodeUsed(ctx, 7, "hash-1")
			if err != nil {
				t.Errorf("MarkRecoveryCodeUsed error: %v", err)
				return
			}
			if ok {
				wins.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if wins.Load() != 1 {
		t.Fatalf("expected exactly 1 concurrent consumer to succeed, got %d", wins.Load())
	}

	// Reusing the same code must fail.
	ok, err := repo.MarkRecoveryCodeUsed(ctx, 7, "hash-1")
	if err != nil || ok {
		t.Fatalf("expected reuse to return false, got ok=%v err=%v", ok, err)
	}
	// Empty hash must return false.
	if ok, err := repo.MarkRecoveryCodeUsed(ctx, 7, ""); err != nil || ok {
		t.Fatalf("expected empty hash to return false, got ok=%v err=%v", ok, err)
	}
	// Wrong user must not consume another user's code.
	if ok, err := repo.MarkRecoveryCodeUsed(ctx, 8, "hash-2"); err != nil || ok {
		t.Fatalf("expected wrong user to fail, got ok=%v err=%v", ok, err)
	}
	if count, _ := repo.CountUnusedRecoveryCodes(ctx, 7); count != 1 {
		t.Fatalf("expected 1 remaining unused code, got %d", count)
	}
}

func TestSecurityAuthRepoAuthChallenges(t *testing.T) {
	ctx := context.Background()
	db := openPhase11TestDB(t, true)
	repo := sqlite.NewSecurityAuthRepo(db)

	now := time.Now().UTC()
	active := &domain.AuthChallenge{
		ID:        "ch-active",
		UserID:    1,
		Flow:      "password",
		Provider:  "",
		ExpiresAt: now.Add(5 * time.Minute),
		CreatedAt: now,
	}
	expired := &domain.AuthChallenge{
		ID:        "ch-expired",
		UserID:    1,
		Flow:      "oauth",
		Provider:  "github",
		ExpiresAt: now.Add(-1 * time.Minute),
		CreatedAt: now.Add(-6 * time.Minute),
	}
	if err := repo.CreateAuthChallenge(ctx, active); err != nil {
		t.Fatalf("CreateAuthChallenge active: %v", err)
	}
	if err := repo.CreateAuthChallenge(ctx, expired); err != nil {
		t.Fatalf("CreateAuthChallenge expired: %v", err)
	}

	if err := repo.IncrementAuthChallengeAttempts(ctx, "ch-active"); err != nil {
		t.Fatalf("IncrementAuthChallengeAttempts: %v", err)
	}
	if err := repo.IncrementAuthChallengeAttempts(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	got, err := repo.GetAuthChallenge(ctx, "ch-active")
	if err != nil || got.Attempts != 1 {
		t.Fatalf("expected attempts=1, got %+v err=%v", got, err)
	}

	n, err := repo.DeleteExpiredAuthChallenges(ctx, now)
	if err != nil || n != 1 {
		t.Fatalf("expected 1 expired deleted, got %d err=%v", n, err)
	}
	if _, err := repo.GetAuthChallenge(ctx, "ch-expired"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected expired deleted, got %v", err)
	}
	if err := repo.DeleteAuthChallenge(ctx, "ch-active"); err != nil {
		t.Fatalf("DeleteAuthChallenge: %v", err)
	}
}

func TestSecurityAuthRepoOAuthProvidersIdentitiesAndStates(t *testing.T) {
	ctx := context.Background()
	db := openPhase11TestDB(t, false)
	repo := sqlite.NewSecurityAuthRepo(db)

	// Providers CRUD
	p := &domain.OAuthProviderConfig{
		ID:              "oidc",
		DisplayName:     "Corp OIDC",
		Enabled:         true,
		ClientID:        "cid-1",
		ClientSecretEnc: "v1:secret",
		IssuerURL:       "https://idp.example.com",
		Scopes:          "openid email",
	}
	if err := repo.UpsertOAuthProvider(ctx, p); err != nil {
		t.Fatalf("UpsertOAuthProvider: %v", err)
	}
	providers, err := repo.ListOAuthProviders(ctx)
	if err != nil || len(providers) != 1 || providers[0].ID != "oidc" {
		t.Fatalf("ListOAuthProviders: %+v err=%v", providers, err)
	}
	gotP, err := repo.GetOAuthProvider(ctx, "oidc")
	if err != nil || !gotP.Enabled || gotP.ClientID != "cid-1" {
		t.Fatalf("GetOAuthProvider: %+v err=%v", gotP, err)
	}
	if err := repo.DeleteOAuthProvider(ctx, "oidc"); err != nil {
		t.Fatalf("DeleteOAuthProvider: %v", err)
	}
	if err := repo.DeleteOAuthProvider(ctx, "oidc"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on second delete, got %v", err)
	}

	// Identities CRUD + unique(provider, subject) + ownership on delete
	id1 := &domain.UserIdentity{
		UserID:        10,
		Provider:      "github",
		Subject:       "12345",
		Email:         "user@example.com",
		EmailVerified: true,
	}
	if err := repo.CreateUserIdentity(ctx, id1); err != nil {
		t.Fatalf("CreateUserIdentity: %v", err)
	}
	dup := &domain.UserIdentity{
		UserID:   20,
		Provider: "github",
		Subject:  "12345",
	}
	if err := repo.CreateUserIdentity(ctx, dup); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict on duplicate (provider, subject), got %v", err)
	}
	gotID, err := repo.GetUserIdentity(ctx, "github", "12345")
	if err != nil || gotID.UserID != 10 || !gotID.EmailVerified {
		t.Fatalf("GetUserIdentity: %+v err=%v", gotID, err)
	}
	listIDs, err := repo.ListUserIdentities(ctx, 10)
	if err != nil || len(listIDs) != 1 {
		t.Fatalf("ListUserIdentities: %+v err=%v", listIDs, err)
	}
	if c, _ := repo.CountUserIdentities(ctx, 10); c != 1 {
		t.Fatalf("expected count=1, got %d", c)
	}
	// Wrong userID must not delete
	if err := repo.DeleteUserIdentity(ctx, id1.ID, 999); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on wrong owner delete, got %v", err)
	}
	if err := repo.DeleteUserIdentity(ctx, id1.ID, 10); err != nil {
		t.Fatalf("DeleteUserIdentity: %v", err)
	}

	// OAuth state atomic single-use + concurrency + expiry
	now := time.Now().UTC()
	st := &domain.OAuthState{
		State:        "state-race-1",
		Provider:     "google",
		Purpose:      "login",
		UserID:       0,
		CodeVerifier: "verifier-1",
		Nonce:        "nonce-1",
		ReturnTo:     "/_sysadmin",
		ExpiresAt:    now.Add(10 * time.Minute),
	}
	if err := repo.CreateOAuthState(ctx, st); err != nil {
		t.Fatalf("CreateOAuthState: %v", err)
	}

	const workers = 10
	start := make(chan struct{})
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			got, err := repo.ConsumeOAuthState(ctx, "state-race-1", now)
			if err == nil && got != nil && got.CodeVerifier == "verifier-1" {
				wins.Add(1)
			} else if !errors.Is(err, domain.ErrNotFound) {
				t.Errorf("unexpected ConsumeOAuthState error: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("expected exactly 1 concurrent state consume win, got %d", wins.Load())
	}

	// Expired state is rejected and removed
	expSt := &domain.OAuthState{
		State:        "state-exp",
		Provider:     "google",
		Purpose:      "login",
		CodeVerifier: "v",
		ExpiresAt:    now.Add(-time.Second),
	}
	if err := repo.CreateOAuthState(ctx, expSt); err != nil {
		t.Fatalf("CreateOAuthState expired: %v", err)
	}
	if _, err := repo.ConsumeOAuthState(ctx, "state-exp", now); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for expired state, got %v", err)
	}

	expSt2 := &domain.OAuthState{
		State:        "state-exp-2",
		Provider:     "google",
		Purpose:      "login",
		CodeVerifier: "v",
		ExpiresAt:    now.Add(-time.Minute),
	}
	if err := repo.CreateOAuthState(ctx, expSt2); err != nil {
		t.Fatalf("CreateOAuthState expired2: %v", err)
	}
	deleted, err := repo.DeleteExpiredOAuthStates(ctx, now)
	if err != nil || deleted != 1 {
		t.Fatalf("expected 1 expired state deleted, got %d err=%v", deleted, err)
	}
}

func TestBackupRecordRepoCRUD(t *testing.T) {
	ctx := context.Background()
	db := openPhase11TestDB(t, true)
	repo := sqlite.NewBackupRecordRepo(db)

	if _, err := repo.Get(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	now := time.Now().UTC()
	r1 := &domain.BackupRecord{
		ID:              "bk-1",
		Filename:        "backup-1.tar.gz",
		Engine:          "sqlite",
		SizeBytes:       1024,
		SHA256:          "abc123",
		Status:          "ok",
		IncludedSummary: "db,media",
		CreatedAt:       now.Add(-time.Minute),
	}
	r2 := &domain.BackupRecord{
		ID:        "bk-2",
		Filename:  "backup-2.tar.gz",
		Engine:    "sqlite",
		SizeBytes: 2048,
		SHA256:    "def456",
		Status:    "ok",
		CreatedAt: now,
	}
	if err := repo.Create(ctx, r1); err != nil {
		t.Fatalf("Create r1: %v", err)
	}
	if err := repo.Create(ctx, r2); err != nil {
		t.Fatalf("Create r2: %v", err)
	}
	got, err := repo.Get(ctx, "bk-1")
	if err != nil || got.Filename != "backup-1.tar.gz" || got.SizeBytes != 1024 {
		t.Fatalf("Get r1: %+v err=%v", got, err)
	}
	list, err := repo.List(ctx)
	if err != nil || len(list) != 2 || list[0].ID != "bk-2" {
		t.Fatalf("List unexpected order/len: %+v err=%v", list, err)
	}
	if err := repo.Delete(ctx, "bk-1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := repo.Delete(ctx, "bk-1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on second delete, got %v", err)
	}
}
