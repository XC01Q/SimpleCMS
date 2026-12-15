package comments

import (
	"embed"
	"io/fs"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// MigrationsFS returns the embedded SQLite migrations for the comments module.
func MigrationsFS() fs.FS {
	return migrationsFS
}
