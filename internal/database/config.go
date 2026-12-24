package database

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/simplecms/simplecms/internal/config"
)

// Engine identifies a supported SQL database engine.
type Engine string

const (
	EngineSQLite   Engine = "sqlite"
	EnginePostgres Engine = "postgres"
	EngineMySQL    Engine = "mysql"
)

const (
	defaultPostgresPort = 5432
	defaultMySQLPort    = 3306
)

// Config holds database connection and pooling configuration across supported engines.
type Config struct {
	Engine          Engine
	Path            string
	Host            string
	Port            int
	Name            string
	User            string
	Password        string
	TLS             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

// NormalizeEngine normalizes a raw engine string into a canonical Engine value.
func NormalizeEngine(raw string) Engine {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "sqlite", "sqlite3":
		return EngineSQLite
	case "postgres", "postgresql", "pg":
		return EnginePostgres
	case "mysql", "mariadb":
		return EngineMySQL
	default:
		return Engine(strings.ToLower(strings.TrimSpace(raw)))
	}
}

// ConfigFromAppConfig maps runtime application config into a database Config.
func ConfigFromAppConfig(c config.Config) Config {
	return Config{
		Engine:   NormalizeEngine(c.DBEngine),
		Path:     strings.TrimSpace(c.DBPath),
		Host:     strings.TrimSpace(c.DBHost),
		Port:     c.DBPort,
		Name:     strings.TrimSpace(c.DBName),
		User:     strings.TrimSpace(c.DBUser),
		Password: c.DBPassword,
		TLS:      strings.ToLower(strings.TrimSpace(c.DBTLS)),
	}
}

// Validate checks that cfg specifies a supported engine, required fields, and safe TLS settings.
func (c Config) Validate() error {
	engine := NormalizeEngine(string(c.Engine))
	switch engine {
	case EngineSQLite:
		path := strings.TrimSpace(c.Path)
		if path == "" {
			return errors.New("sqlite database path must not be empty")
		}
		if containsControlChars(path) {
			return errors.New("sqlite database path contains invalid control characters")
		}
		return nil

	case EnginePostgres, EngineMySQL:
		if strings.TrimSpace(c.Host) == "" {
			return fmt.Errorf("%s host must not be empty", engine)
		}
		if strings.TrimSpace(c.Name) == "" {
			return fmt.Errorf("%s database name must not be empty", engine)
		}
		if strings.TrimSpace(c.User) == "" {
			return fmt.Errorf("%s user must not be empty", engine)
		}
		if containsControlChars(c.Host) || containsControlChars(c.Name) || containsControlChars(c.User) || containsControlChars(c.TLS) {
			return fmt.Errorf("%s config contains invalid control characters", engine)
		}
		if c.Port != 0 && (c.Port < 1 || c.Port > 65535) {
			return fmt.Errorf("%s port %d must be between 1 and 65535", engine, c.Port)
		}
		if c.MaxOpenConns < 0 || c.MaxIdleConns < 0 || c.ConnMaxLifetime < 0 {
			return fmt.Errorf("%s pool settings must not be negative", engine)
		}
		if engine == EnginePostgres {
			if _, err := normalizePostgresTLS(c.TLS); err != nil {
				return err
			}
		} else {
			if _, err := normalizeMySQLTLS(c.TLS); err != nil {
				return err
			}
		}
		return nil

	default:
		return fmt.Errorf("unsupported database engine %q (expected sqlite, postgres, or mysql)", c.Engine)
	}
}

func (c Config) effectiveEngine() Engine {
	return NormalizeEngine(string(c.Engine))
}

func (c Config) effectivePort() int {
	if c.Port > 0 {
		return c.Port
	}
	switch c.effectiveEngine() {
	case EnginePostgres:
		return defaultPostgresPort
	case EngineMySQL:
		return defaultMySQLPort
	default:
		return 0
	}
}

func normalizePostgresTLS(raw string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(raw))
	switch mode {
	case "":
		return "prefer", nil
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
		return mode, nil
	default:
		return "", fmt.Errorf("invalid postgres TLS mode %q (allowed: disable, allow, prefer, require, verify-ca, verify-full)", raw)
	}
}

func normalizeMySQLTLS(raw string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(raw))
	switch mode {
	case "", "prefer", "preferred":
		return "preferred", nil
	case "disable", "false":
		return "false", nil
	case "require", "true", "verify-ca", "verify-full":
		return "true", nil
	default:
		return "", fmt.Errorf("invalid mysql TLS mode %q (allowed: disable, false, prefer, preferred, require, true, verify-ca, verify-full)", raw)
	}
}

// BuildDSN validates cfg and builds the database/sql driver name and DSN.
// Secrets in cfg are never included in returned error messages.
func BuildDSN(cfg Config) (driverName, dsn string, err error) {
	if err := cfg.Validate(); err != nil {
		return "", "", redactSecret(err, cfg.Password)
	}

	switch cfg.effectiveEngine() {
	case EngineSQLite:
		path := strings.TrimSpace(cfg.Path)
		return "sqlite", buildSQLiteDSN(path), nil

	case EnginePostgres:
		sslMode, err := normalizePostgresTLS(cfg.TLS)
		if err != nil {
			return "", "", err
		}
		q := url.Values{}
		q.Set("sslmode", sslMode)
		u := url.URL{
			Scheme:   "postgres",
			User:     url.UserPassword(strings.TrimSpace(cfg.User), cfg.Password),
			Host:     net.JoinHostPort(strings.TrimSpace(cfg.Host), strconv.Itoa(cfg.effectivePort())),
			Path:     "/" + strings.TrimSpace(cfg.Name),
			RawQuery: q.Encode(),
		}
		return "pgx", u.String(), nil

	case EngineMySQL:
		tlsMode, err := normalizeMySQLTLS(cfg.TLS)
		if err != nil {
			return "", "", err
		}
		mc := mysql.NewConfig()
		mc.Net = "tcp"
		mc.Addr = net.JoinHostPort(strings.TrimSpace(cfg.Host), strconv.Itoa(cfg.effectivePort()))
		mc.DBName = strings.TrimSpace(cfg.Name)
		mc.User = strings.TrimSpace(cfg.User)
		mc.Passwd = cfg.Password
		mc.ParseTime = true
		mc.Loc = time.UTC
		mc.TLSConfig = tlsMode
		mc.Params = map[string]string{
			"charset":  "utf8mb4",
			"sql_mode": "'ANSI_QUOTES,STRICT_TRANS_TABLES,NO_ZERO_IN_DATE,NO_ZERO_DATE,ERROR_FOR_DIVISION_BY_ZERO,NO_ENGINE_SUBSTITUTION'",
		}
		dsn := mc.FormatDSN()
		if !strings.Contains(dsn, "loc=UTC") {
			sep := "?"
			if strings.Contains(dsn, "?") {
				sep = "&"
			}
			dsn += sep + "loc=UTC"
		}
		return "mysql", dsn, nil

	default:
		return "", "", fmt.Errorf("unsupported database engine %q", cfg.Engine)
	}
}

func isSQLiteMemory(dbPath string) bool {
	return dbPath == ":memory:" || strings.HasPrefix(dbPath, "file::memory:")
}

func buildSQLiteDSN(dbPath string) string {
	isMemory := isSQLiteMemory(dbPath)
	params := url.Values{}
	params.Add("_pragma", "foreign_keys(1)")
	params.Add("_pragma", "busy_timeout(5000)")
	params.Add("_pragma", "synchronous(NORMAL)")
	params.Add("_pragma", "temp_store(MEMORY)")
	params.Add("_pragma", "cache_size(-16000)")
	if !isMemory {
		params.Add("_pragma", "journal_mode(WAL)")
		params.Add("_pragma", "journal_size_limit(67108864)")
	}
	params.Add("_time_format", "sqlite")

	sep := "?"
	if strings.Contains(dbPath, "?") {
		sep = "&"
	}
	return dbPath + sep + params.Encode()
}

// RedactedSummary returns a human-readable connection description that never includes passwords.
func RedactedSummary(cfg Config) string {
	switch cfg.effectiveEngine() {
	case EngineSQLite:
		return "sqlite:" + strings.TrimSpace(cfg.Path)
	case EnginePostgres:
		tlsMode, err := normalizePostgresTLS(cfg.TLS)
		if err != nil {
			tlsMode = "invalid"
		}
		host := net.JoinHostPort(strings.TrimSpace(cfg.Host), strconv.Itoa(cfg.effectivePort()))
		return fmt.Sprintf("postgres://%s@%s/%s?sslmode=%s", strings.TrimSpace(cfg.User), host, strings.TrimSpace(cfg.Name), tlsMode)
	case EngineMySQL:
		tlsMode, err := normalizeMySQLTLS(cfg.TLS)
		if err != nil {
			tlsMode = "invalid"
		}
		host := net.JoinHostPort(strings.TrimSpace(cfg.Host), strconv.Itoa(cfg.effectivePort()))
		return fmt.Sprintf("mysql://%s@%s/%s?tls=%s", strings.TrimSpace(cfg.User), host, strings.TrimSpace(cfg.Name), tlsMode)
	default:
		return fmt.Sprintf("unknown:%s", cfg.Engine)
	}
}

func containsControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func redactSecret(err error, secret string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if secret == "" {
		return err
	}
	replaced := false
	for _, variant := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret)} {
		if variant != "" && strings.Contains(msg, variant) {
			msg = strings.ReplaceAll(msg, variant, "[REDACTED]")
			replaced = true
		}
	}
	if !replaced {
		return err
	}
	return errors.New(msg)
}
