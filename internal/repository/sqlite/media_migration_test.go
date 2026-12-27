package sqlite

import (
	"github.com/simplecms/simplecms/internal/domain"
	"testing"
)

func TestMediaUploaderMigration(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	repo := NewMediaRepo(db)
	legacy := &domain.Media{ID: "existing", OriginalName: "existing.png", StoredName: "existing.png", MimeType: "image/png"}
	if err := repo.Create(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	if err := db.RollbackModule(ctx, "core", migrationsFS, 6); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL().ExecContext(ctx, "SELECT uploader_id FROM media"); err == nil {
		t.Fatal("rollback retained uploader_id")
	}
	for range 2 {
		if err := db.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	restored, err := repo.GetByID(ctx, legacy.ID)
	if err != nil || restored.StoredName != legacy.StoredName || restored.UploaderID != 0 {
		t.Fatalf("legacy file after upgrade: %+v, %v", restored, err)
	}
	files, err := repo.ListByUploader(ctx, 1)
	if err != nil || len(files) != 0 {
		t.Fatalf("unowned files in picker: %+v, %v", files, err)
	}
}
