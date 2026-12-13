package domain

import (
	"context"
	"io/fs"
)

// ModuleMigrator applies and inspects module-scoped SQL migrations in schema_migrations.
type ModuleMigrator interface {
	MigrateModule(ctx context.Context, moduleID string, fsys fs.FS) error
	ModuleSchemaVersion(ctx context.Context, moduleID string) (int, error)
}

// SecretVault encrypts and decrypts sensitive module settings at rest.
type SecretVault interface {
	Enabled() bool
	Encrypt(plaintext string) (string, error)
	Decrypt(encoded string) (string, error)
}
