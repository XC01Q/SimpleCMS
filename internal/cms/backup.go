package cms

import (
	"archive/zip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/simplecms/simplecms/internal/domain"
)

// BackupService exports full SQLite+media archives and YAML-frontmatter Markdown bundles.
type BackupService struct {
	backup   domain.BackupStore
	posts    domain.PostRepository
	media    domain.MediaRepository
	mediaDir string
}

// NewBackupService creates a BackupService.
func NewBackupService(backup domain.BackupStore, posts domain.PostRepository, media domain.MediaRepository, mediaDir string) *BackupService {
	return &BackupService{
		backup:   backup,
		posts:    posts,
		media:    media,
		mediaDir: mediaDir,
	}
}

// WriteFullBackupZip creates a consistent SQLite VACUUM INTO snapshot (scrubbing plaintext signing
// secrets and active sessions) and bundles all media files into a zip stream.
func (s *BackupService) WriteFullBackupZip(ctx context.Context, w io.Writer) error {
	mediaList, err := s.media.List(ctx)
	if err != nil {
		return err
	}

	tmpFile, err := os.CreateTemp("", "simplecms-backup-*.db")
	if err != nil {
		return fmt.Errorf("create temp backup file: %w", err)
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer func() {
		_ = os.Remove(tmpPath)
	}()

	if err := s.backup.VacuumInto(ctx, tmpPath); err != nil {
		return err
	}
	if err := scrubBackupSnapshot(ctx, tmpPath); err != nil {
		return fmt.Errorf("scrub backup snapshot: %w", err)
	}

	zw := zip.NewWriter(w)

	if err := addFileToZip(zw, tmpPath, "simplecms.db"); err != nil {
		return err
	}

	added := make(map[string]struct{})
	for _, m := range mediaList {
		for _, fname := range []string{m.StoredName, m.DitheredName} {
			if fname == "" {
				continue
			}
			base := filepath.Base(fname)
			if _, ok := added[base]; ok {
				continue
			}
			fullPath := filepath.Join(s.mediaDir, base)
			if _, statErr := os.Stat(fullPath); statErr == nil {
				if err := addFileToZip(zw, fullPath, "media/"+base); err != nil {
					return err
				}
				added[base] = struct{}{}
			}
		}
	}

	return zw.Close()
}

func scrubBackupSnapshot(ctx context.Context, dbPath string) error {
	snap, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = snap.Close() }()

	if _, err := snap.ExecContext(ctx, `DELETE FROM settings WHERE key IN ('session_secret', 'user_session_secret', 'csrf_secret', 'challenge_secret', 'analytics_salt')`); err != nil {
		return err
	}
	if _, err := snap.ExecContext(ctx, `DELETE FROM sessions`); err != nil {
		return err
	}
	optionalScrub := []struct {
		table string
		query string
	}{
		{table: "user_sessions", query: `DELETE FROM user_sessions`},
		{table: "auth_challenges", query: `DELETE FROM auth_challenges`},
		{table: "oauth_states", query: `DELETE FROM oauth_states`},
	}
	for _, target := range optionalScrub {
		var found string
		if err := snap.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, target.table).Scan(&found); err == nil && found == target.table {
			if _, err := snap.ExecContext(ctx, target.query); err != nil {
				return err
			}
		}
	}
	if _, err := snap.ExecContext(ctx, `VACUUM`); err != nil {
		return err
	}
	return snap.Close()
}

// WriteMarkdownExportZip exports all posts as .md files with YAML frontmatter into a zip archive.
func (s *BackupService) WriteMarkdownExportZip(ctx context.Context, w io.Writer) error {
	posts, err := s.posts.List(ctx, domain.PostFilter{})
	if err != nil {
		return err
	}

	zw := zip.NewWriter(w)

	usedNames := make(map[string]bool)
	for _, p := range posts {
		name := p.Slug + ".md"
		if usedNames[name] {
			name = fmt.Sprintf("%s-%d.md", p.Slug, p.ID)
		}
		usedNames[name] = true

		fw, err := zw.Create(name)
		if err != nil {
			return err
		}
		content := formatMarkdownFrontmatter(p)
		if _, err := io.WriteString(fw, content); err != nil {
			return err
		}
	}

	return zw.Close()
}

func formatMarkdownFrontmatter(p domain.Post) string {
	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "title: %q\n", p.Title)
	fmt.Fprintf(&b, "slug: %q\n", p.Slug)
	fmt.Fprintf(&b, "status: %q\n", string(p.Status))
	if p.Summary != "" {
		fmt.Fprintf(&b, "summary: %q\n", p.Summary)
	}
	if len(p.Tags) > 0 {
		b.WriteString("tags:\n")
		for _, t := range p.Tags {
			fmt.Fprintf(&b, "  - %q\n", t)
		}
	}
	if p.PublishedAt != nil {
		fmt.Fprintf(&b, "published_at: %q\n", p.PublishedAt.UTC().Format(time.RFC3339))
	}
	fmt.Fprintf(&b, "revision_sha: %q\n", p.RevisionSHA)
	fmt.Fprintf(&b, "reading_time_min: %d\n", p.ReadingTimeMin)
	b.WriteString("---\n\n")
	b.WriteString(p.BodyMD)
	if !strings.HasSuffix(p.BodyMD, "\n") {
		b.WriteByte('\n')
	}
	return b.String()
}

func addFileToZip(zw *zip.Writer, srcPath, zipName string) error {
	root, err := os.OpenRoot(filepath.Dir(srcPath))
	if err != nil {
		return err
	}
	defer root.Close()

	f, err := root.Open(filepath.Base(srcPath))
	if err != nil {
		return err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return err
	}

	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = zipName
	hdr.Method = zip.Deflate

	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, f)
	return err
}
