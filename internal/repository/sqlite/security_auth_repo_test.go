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

func TestSecurityAuthRepoReserveAuthChallengeAttempt(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "challenge-atomic.db")
	db, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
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
	repo := sqlite.NewSecurityAuthRepo(db)

	now := time.Now().UTC()

	// Empty and nonexistent IDs return ErrNotFound.
	if _, err := repo.ReserveAuthChallengeAttempt(ctx, "", 3, now); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for empty id, got %v", err)
	}
	if _, err := repo.ReserveAuthChallengeAttempt(ctx, "does-not-exist", 3, now); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing id, got %v", err)
	}

	// Happy path increments attempts and returns updated challenge.
	ch := &domain.AuthChallenge{
		ID:        "ch-happy",
		UserID:    42,
		Flow:      "password",
		ExpiresAt: now.Add(5 * time.Minute),
		CreatedAt: now,
	}
	if err := repo.CreateAuthChallenge(ctx, ch); err != nil {
		t.Fatalf("CreateAuthChallenge happy: %v", err)
	}
	r1, err := repo.ReserveAuthChallengeAttempt(ctx, "ch-happy", 2, now)
	if err != nil || r1.Attempts != 1 || r1.UserID != 42 {
		t.Fatalf("attempt 1 failed: %+v err=%v", r1, err)
	}
	r2, err := repo.ReserveAuthChallengeAttempt(ctx, "ch-happy", 2, now)
	if err != nil || r2.Attempts != 2 {
		t.Fatalf("attempt 2 failed: %+v err=%v", r2, err)
	}
	// Lockout once attempts >= maxAttempts returns ErrConflict consistently.
	if _, err := repo.ReserveAuthChallengeAttempt(ctx, "ch-happy", 2, now); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict on lockout (3rd call), got %v", err)
	}
	if _, err := repo.ReserveAuthChallengeAttempt(ctx, "ch-happy", 2, now); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict on repeated lockout check (4th call), got %v", err)
	}

	// Expired and boundary-expired challenges return ErrNotFound and are deleted.
	exp := &domain.AuthChallenge{
		ID:        "ch-exp",
		UserID:    42,
		Flow:      "password",
		ExpiresAt: now.Add(-time.Second),
		CreatedAt: now.Add(-5 * time.Minute),
	}
	boundary := &domain.AuthChallenge{
		ID:        "ch-boundary",
		UserID:    42,
		Flow:      "password",
		ExpiresAt: now,
		CreatedAt: now.Add(-5 * time.Minute),
	}
	if err := repo.CreateAuthChallenge(ctx, exp); err != nil {
		t.Fatalf("CreateAuthChallenge exp: %v", err)
	}
	if err := repo.CreateAuthChallenge(ctx, boundary); err != nil {
		t.Fatalf("CreateAuthChallenge boundary: %v", err)
	}
	if _, err := repo.ReserveAuthChallengeAttempt(ctx, "ch-exp", 5, now); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for expired challenge, got %v", err)
	}
	if _, err := repo.GetAuthChallenge(ctx, "ch-exp"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected expired challenge to be deleted, got %v", err)
	}
	if _, err := repo.ReserveAuthChallengeAttempt(ctx, "ch-boundary", 5, now); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for boundary-expired challenge, got %v", err)
	}
	if _, err := repo.GetAuthChallenge(ctx, "ch-boundary"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected boundary-expired challenge to be deleted, got %v", err)
	}

	// Concurrent reservation across two independent DB handles sharing the same file.
	db2, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open second db handle: %v", err)
	}
	defer func() { _ = db2.Close() }()
	repo2 := sqlite.NewSecurityAuthRepo(db2)

	const maxAttempts = 3
	const workers = 18
	race := &domain.AuthChallenge{
		ID:        "ch-race",
		UserID:    99,
		Flow:      "oauth",
		Provider:  "oidc",
		ExpiresAt: now.Add(5 * time.Minute),
		CreatedAt: now,
	}
	if err := repo.CreateAuthChallenge(ctx, race); err != nil {
		t.Fatalf("CreateAuthChallenge race: %v", err)
	}

	start := make(chan struct{})
	var okCount, conflictCount atomic.Int32
	var seenMu sync.Mutex
	seenAttempts := make(map[int]bool)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		target := repo
		if i%2 == 1 {
			target = repo2
		}
		go func(r *sqlite.SecurityAuthRepo) {
			defer wg.Done()
			<-start
			got, err := r.ReserveAuthChallengeAttempt(ctx, "ch-race", maxAttempts, now)
			switch {
			case err == nil && got != nil:
				okCount.Add(1)
				seenMu.Lock()
				if seenAttempts[got.Attempts] {
					t.Errorf("duplicate reserved attempt number %d", got.Attempts)
				}
				seenAttempts[got.Attempts] = true
				seenMu.Unlock()
			case errors.Is(err, domain.ErrConflict):
				conflictCount.Add(1)
			default:
				t.Errorf("unexpected ReserveAuthChallengeAttempt error: %v", err)
			}
		}(target)
	}
	close(start)
	wg.Wait()

	if okCount.Load() != maxAttempts {
		t.Fatalf("expected exactly %d allowed attempts, got %d", maxAttempts, okCount.Load())
	}
	if conflictCount.Load() != workers-maxAttempts {
		t.Fatalf("expected exactly %d conflict rejections, got %d", workers-maxAttempts, conflictCount.Load())
	}
	for a := 1; a <= maxAttempts; a++ {
		if !seenAttempts[a] {
			t.Fatalf("missing reserved attempt number %d (seen=%v)", a, seenAttempts)
		}
	}
	final, err := repo.GetAuthChallenge(ctx, "ch-race")
	if err != nil || final.Attempts != maxAttempts {
		t.Fatalf("expected persisted attempts=%d, got %+v err=%v", maxAttempts, final, err)
	}
}

func TestSecurityAuthRepoPruneExpiredAuthChallenges(t *testing.T) {
	ctx := context.Background()
	db := openPhase11TestDB(t, true)
	repo := sqlite.NewSecurityAuthRepo(db)

	now := time.Now().UTC()
	for _, ch := range []*domain.AuthChallenge{
		{ID: "p-past", UserID: 1, Flow: "password", ExpiresAt: now.Add(-time.Minute), CreatedAt: now.Add(-6 * time.Minute)},
		{ID: "p-exact", UserID: 1, Flow: "password", ExpiresAt: now, CreatedAt: now.Add(-5 * time.Minute)},
		{ID: "p-future", UserID: 1, Flow: "password", ExpiresAt: now.Add(time.Minute), CreatedAt: now},
	} {
		if err := repo.CreateAuthChallenge(ctx, ch); err != nil {
			t.Fatalf("CreateAuthChallenge %s: %v", ch.ID, err)
		}
	}

	pruned, err := repo.PruneExpiredAuthChallenges(ctx, now)
	if err != nil || pruned != 2 {
		t.Fatalf("expected 2 pruned challenges, got %d err=%v", pruned, err)
	}
	if _, err := repo.GetAuthChallenge(ctx, "p-past"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected p-past deleted, got %v", err)
	}
	if _, err := repo.GetAuthChallenge(ctx, "p-exact"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected p-exact deleted, got %v", err)
	}
	if got, err := repo.GetAuthChallenge(ctx, "p-future"); err != nil || got.ID != "p-future" {
		t.Fatalf("expected p-future preserved, got %+v err=%v", got, err)
	}
}

func TestDeleteUserIdentityIfNotLastConcurrent(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "unlink.db")
	db1, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db1: %v", err)
	}
	defer func() { _ = db1.Close() }()
	if err := db1.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	ddl, err := os.ReadFile(filepath.Join("..", "..", "modules", "core", "migrations", "0006_phase11_security.sql"))
	if err != nil {
		t.Fatalf("read 0006_phase11_security.sql: %v", err)
	}
	if _, err := db1.SQL().ExecContext(ctx, string(ddl)); err != nil {
		t.Fatalf("apply 0006_phase11_security.sql: %v", err)
	}
	db2, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db2: %v", err)
	}
	defer func() { _ = db2.Close() }()

	// Seed a passwordless user with 2 linked external identities.
	uRepo := sqlite.NewUserRepo(db1)
	u := &domain.User{Username: "pwless", PasswordHash: "", Role: "admin", Status: "active"}
	if err := uRepo.Create(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	r1 := sqlite.NewSecurityAuthRepo(db1)
	r2 := sqlite.NewSecurityAuthRepo(db2)
	id1 := &domain.UserIdentity{UserID: u.ID, Provider: "google", Subject: "sub-1", Email: "pwless@example.com", EmailVerified: true}
	id2 := &domain.UserIdentity{UserID: u.ID, Provider: "github", Subject: "sub-2", Email: "pwless@example.com", EmailVerified: true}
	if err := r1.CreateUserIdentity(ctx, id1); err != nil {
		t.Fatalf("create id1: %v", err)
	}
	if err := r1.CreateUserIdentity(ctx, id2); err != nil {
		t.Fatalf("create id2: %v", err)
	}

	var (
		wg       sync.WaitGroup
		okCount  atomic.Int32
		errCount atomic.Int32
		start    = make(chan struct{})
	)
	for _, pair := range []struct {
		repo *sqlite.SecurityAuthRepo
		id   int64
	}{
		{r1, id1.ID},
		{r2, id2.ID},
	} {
		wg.Add(1)
		go func(rep *sqlite.SecurityAuthRepo, identID int64) {
			defer wg.Done()
			<-start
			err := rep.DeleteUserIdentityIfNotLast(ctx, identID, u.ID, false)
			if err == nil {
				okCount.Add(1)
			} else if errors.Is(err, domain.ErrConflict) {
				errCount.Add(1)
			} else {
				t.Errorf("unexpected error: %v", err)
			}
		}(pair.repo, pair.id)
	}
	close(start)
	wg.Wait()

	if okCount.Load() != 1 || errCount.Load() != 1 {
		t.Fatalf("expected 1 unlink ok and 1 ErrConflict, got ok=%d conflict=%d", okCount.Load(), errCount.Load())
	}
	rem, err := r1.CountUserIdentities(ctx, u.ID)
	if err != nil || rem != 1 {
		t.Fatalf("expected exactly 1 remaining identity, got %d err=%v", rem, err)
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
