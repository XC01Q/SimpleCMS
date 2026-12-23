package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"sync"
)

// FS embeds all HTML templates and static assets into the single simplecms binary.
//
//go:embed all:templates all:static all:locales
var FS embed.FS

var (
	staticVersionOnce sync.Once
	staticVersion     string
)

// StaticVersion returns a deterministic 12-character lowercase SHA-256 hex digest
// of the embedded static subtree, computed once per process.
func StaticVersion() string {
	staticVersionOnce.Do(func() {
		h := sha256.New()
		if sub, err := fs.Sub(FS, "static"); err == nil {
			_ = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				_, _ = h.Write([]byte(p))
				_, _ = h.Write([]byte{0})
				if b, readErr := fs.ReadFile(sub, p); readErr == nil {
					_, _ = h.Write(b)
				}
				_, _ = h.Write([]byte{0})
				return nil
			})
		}
		staticVersion = hex.EncodeToString(h.Sum(nil)[:6])
	})
	return staticVersion
}

// StaticETag returns the weak ETag corresponding to StaticVersion().
func StaticETag() string {
	return `W/"` + StaticVersion() + `"`
}
