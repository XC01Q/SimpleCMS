package database

import (
	"database/sql"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Dialect encapsulates engine-specific SQL parameter binding, DDL translation, metadata queries,
// and portable runtime query helpers.
type Dialect interface {
	Engine() Engine
	Rebind(query string) string
	TranslateDDL(sqliteSQL string) string
	TableExistsQuery() string
	ColumnExistsQuery() string
	SupportsReturningID() bool
	FormatTime(t time.Time) any
	FormatNullTime(t *time.Time) any
	InsertIgnorePrefix() string
	InsertIgnoreSuffix() string
	UpsertClause(conflictCols []string, updateCols []string) string
	DatePrefixExpr(col string) string
	BoolLiteral(v bool) string
}

// DialectFor returns the Dialect implementation for the given engine.
func DialectFor(engine Engine) Dialect {
	switch NormalizeEngine(string(engine)) {
	case EnginePostgres:
		return postgresDialect{}
	case EngineMySQL:
		return mysqlDialect{}
	default:
		return sqliteDialect{}
	}
}

type sqliteDialect struct{}

func (sqliteDialect) Engine() Engine                 { return EngineSQLite }
func (sqliteDialect) Rebind(query string) string     { return query }
func (sqliteDialect) TranslateDDL(sql string) string { return sql }
func (sqliteDialect) SupportsReturningID() bool      { return false }
func (sqliteDialect) TableExistsQuery() string {
	return "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?"
}
func (sqliteDialect) ColumnExistsQuery() string {
	return "SELECT COUNT(*) FROM pragma_table_info(?) WHERE LOWER(name) = LOWER(?)"
}
func (sqliteDialect) FormatTime(t time.Time) any {
	return t.UTC().Format(time.RFC3339Nano)
}
func (sqliteDialect) FormatNullTime(t *time.Time) any {
	if t == nil || t.IsZero() {
		return sql.NullString{}
	}
	return sql.NullString{String: t.UTC().Format(time.RFC3339Nano), Valid: true}
}
func (sqliteDialect) InsertIgnorePrefix() string { return "INSERT OR IGNORE INTO" }
func (sqliteDialect) InsertIgnoreSuffix() string { return "" }
func (sqliteDialect) UpsertClause(conflictCols []string, updateCols []string) string {
	return buildOnConflictUpsert(conflictCols, updateCols)
}
func (sqliteDialect) DatePrefixExpr(col string) string { return "substr(" + col + ", 1, 10)" }
func (sqliteDialect) BoolLiteral(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

type postgresDialect struct{}

func (postgresDialect) Engine() Engine                 { return EnginePostgres }
func (postgresDialect) Rebind(query string) string     { return rebindPostgres(query) }
func (postgresDialect) TranslateDDL(sql string) string { return translateDDLPostgres(sql) }
func (postgresDialect) SupportsReturningID() bool      { return true }
func (postgresDialect) TableExistsQuery() string {
	return "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = $1"
}
func (postgresDialect) ColumnExistsQuery() string {
	return "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = $1 AND LOWER(column_name) = LOWER($2)"
}
func (postgresDialect) FormatTime(t time.Time) any {
	return t.UTC()
}
func (postgresDialect) FormatNullTime(t *time.Time) any {
	if t == nil || t.IsZero() {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: t.UTC(), Valid: true}
}
func (postgresDialect) InsertIgnorePrefix() string { return "INSERT INTO" }
func (postgresDialect) InsertIgnoreSuffix() string { return "ON CONFLICT DO NOTHING" }
func (postgresDialect) UpsertClause(conflictCols []string, updateCols []string) string {
	return buildOnConflictUpsert(conflictCols, updateCols)
}
func (postgresDialect) DatePrefixExpr(col string) string {
	return "TO_CHAR(" + col + " AT TIME ZONE 'UTC', 'YYYY-MM-DD')"
}
func (postgresDialect) BoolLiteral(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

type mysqlDialect struct{}

func (mysqlDialect) Engine() Engine                 { return EngineMySQL }
func (mysqlDialect) Rebind(query string) string     { return query }
func (mysqlDialect) TranslateDDL(sql string) string { return translateDDLMySQL(sql) }
func (mysqlDialect) SupportsReturningID() bool      { return false }
func (mysqlDialect) TableExistsQuery() string {
	return "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = ?"
}
func (mysqlDialect) ColumnExistsQuery() string {
	return "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND LOWER(column_name) = LOWER(?)"
}
func (mysqlDialect) FormatTime(t time.Time) any {
	return t.UTC()
}
func (mysqlDialect) FormatNullTime(t *time.Time) any {
	if t == nil || t.IsZero() {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: t.UTC(), Valid: true}
}
func (mysqlDialect) InsertIgnorePrefix() string { return "INSERT IGNORE INTO" }
func (mysqlDialect) InsertIgnoreSuffix() string { return "" }
func (mysqlDialect) UpsertClause(_ []string, updateCols []string) string {
	return buildMySQLUpsert(updateCols)
}
func (mysqlDialect) DatePrefixExpr(col string) string {
	return "DATE_FORMAT(" + col + ", '%Y-%m-%d')"
}
func (mysqlDialect) BoolLiteral(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func buildOnConflictUpsert(conflictCols []string, updateCols []string) string {
	cols := strings.Join(conflictCols, ", ")
	if len(updateCols) == 0 {
		if cols == "" {
			return "ON CONFLICT DO NOTHING"
		}
		return "ON CONFLICT (" + cols + ") DO NOTHING"
	}
	assignments := make([]string, 0, len(updateCols))
	for _, col := range updateCols {
		assignments = append(assignments, col+" = excluded."+col)
	}
	return "ON CONFLICT (" + cols + ") DO UPDATE SET " + strings.Join(assignments, ", ")
}

func buildMySQLUpsert(updateCols []string) string {
	if len(updateCols) == 0 {
		return ""
	}
	assignments := make([]string, 0, len(updateCols))
	for _, col := range updateCols {
		assignments = append(assignments, col+" = VALUES("+col+")")
	}
	return "ON DUPLICATE KEY UPDATE " + strings.Join(assignments, ", ")
}

// rebindPostgres converts unquoted positional '?' placeholders to '$1, $2, ...'
// while preserving single-quoted literals, double-quoted identifiers, dollar-quoted
// strings, '--' line comments, and '/* */' block comments.
func rebindPostgres(query string) string {
	if !strings.ContainsRune(query, '?') {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 16)

	argNum := 1
	n := len(query)
	i := 0
	for i < n {
		c := query[i]

		// Line comment: -- ... \n
		if c == '-' && i+1 < n && query[i+1] == '-' {
			end := strings.IndexByte(query[i:], '\n')
			if end == -1 {
				b.WriteString(query[i:])
				return b.String()
			}
			b.WriteString(query[i : i+end+1])
			i += end + 1
			continue
		}

		// Block comment: /* ... */
		if c == '/' && i+1 < n && query[i+1] == '*' {
			end := strings.Index(query[i+2:], "*/")
			if end == -1 {
				b.WriteString(query[i:])
				return b.String()
			}
			b.WriteString(query[i : i+2+end+2])
			i += 2 + end + 2
			continue
		}

		// Postgres E'...' escape string literal
		if (c == 'E' || c == 'e') && i+1 < n && query[i+1] == '\'' && (i == 0 || !isIdentChar(query[i-1])) {
			b.WriteByte(c)
			b.WriteByte('\'')
			i += 2
			for i < n {
				ch := query[i]
				b.WriteByte(ch)
				i++
				if ch == '\\' && i < n {
					b.WriteByte(query[i])
					i++
					continue
				}
				if ch == '\'' {
					if i < n && query[i] == '\'' {
						b.WriteByte('\'')
						i++
						continue
					}
					break
				}
			}
			continue
		}

		// Single-quoted string literal: '...' with '' escape
		if c == '\'' {
			b.WriteByte(c)
			i++
			for i < n {
				ch := query[i]
				b.WriteByte(ch)
				i++
				if ch == '\'' {
					if i < n && query[i] == '\'' {
						b.WriteByte('\'')
						i++
						continue
					}
					break
				}
			}
			continue
		}

		// Double-quoted identifier: "..." with "" escape
		if c == '"' {
			b.WriteByte(c)
			i++
			for i < n {
				ch := query[i]
				b.WriteByte(ch)
				i++
				if ch == '"' {
					if i < n && query[i] == '"' {
						b.WriteByte('"')
						i++
						continue
					}
					break
				}
			}
			continue
		}

		// Dollar-quoted string: $tag$ ... $tag$
		if c == '$' {
			if tag, ok := matchDollarTag(query[i:]); ok {
				b.WriteString(tag)
				i += len(tag)
				end := strings.Index(query[i:], tag)
				if end == -1 {
					b.WriteString(query[i:])
					return b.String()
				}
				b.WriteString(query[i : i+end+len(tag)])
				i += end + len(tag)
				continue
			}
		}

		if c == '?' {
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(argNum))
			argNum++
			i++
			continue
		}

		b.WriteByte(c)
		i++
	}
	return b.String()
}

func matchDollarTag(s string) (string, bool) {
	if len(s) < 2 || s[0] != '$' {
		return "", false
	}
	for i := 1; i < len(s); i++ {
		ch := s[i]
		if ch == '$' {
			return s[:i+1], true
		}
		if i == 1 {
			if (ch < 'a' || ch > 'z') && (ch < 'A' || ch > 'Z') && ch != '_' {
				return "", false
			}
		} else if !isIdentChar(ch) {
			return "", false
		}
	}
	return "", false
}

func isIdentChar(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_'
}

var (
	rePragmaStmt        = regexp.MustCompile(`(?is)^\s*PRAGMA\b.*$`)
	reInsertOrIgnore    = regexp.MustCompile(`(?is)\bINSERT\s+OR\s+IGNORE\s+INTO\b`)
	reIntPKAutoInc      = regexp.MustCompile(`(?i)\bINTEGER\s+PRIMARY\s+KEY\s+AUTOINCREMENT\b`)
	reIntPK             = regexp.MustCompile(`(?i)\bINTEGER\s+PRIMARY\s+KEY\b`)
	reIntegerType       = regexp.MustCompile(`(?i)\bINTEGER\b`)
	reDatetimeType      = regexp.MustCompile(`(?i)\bDATETIME\b`)
	reDefaultCurTS      = regexp.MustCompile(`(?i)\bDEFAULT\s+CURRENT_TIMESTAMP(\s*\()?`)
	reBlobType          = regexp.MustCompile(`(?i)\bBLOB\b`)
	reRealType          = regexp.MustCompile(`(?i)\bREAL\b`)
	reCollateNocase     = regexp.MustCompile(`(?i)\s+COLLATE\s+NOCASE\b`)
	reCreateIdxIfNot    = regexp.MustCompile(`(?i)\b(CREATE\s+(?:UNIQUE\s+)?INDEX)\s+IF\s+NOT\s+EXISTS\b`)
	reCreateIdxOnHead   = regexp.MustCompile(`(?is)^\s*CREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:IF\s+NOT\s+EXISTS\s+)?\S+\s+ON\s+(?:"?[a-zA-Z_][a-zA-Z0-9_]*"?)\s*\(`)
	reFuncIndexExpr     = regexp.MustCompile(`(?is)^([a-zA-Z_][a-zA-Z0-9_]*)\s*\(.*\)$`)
	reKeyColDef         = regexp.MustCompile(`(?i)^(\s*)key(\s+)`)
	reKeyTableRef       = regexp.MustCompile(`(?i)\b([a-zA-Z_][a-zA-Z0-9_]*)\.key\b`)
	reKeyParenList      = regexp.MustCompile(`(?i)\b(permissions|settings)(\s*)\(\s*key\b`)
	reCreateTableHead   = regexp.MustCompile(`(?is)^\s*CREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?("?[a-zA-Z_][a-zA-Z0-9_]*"?)`)
	reCreateIndexCols   = regexp.MustCompile(`(?is)\bCREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:IF\s+NOT\s+EXISTS\s+)?\S+\s+ON\s+("?[a-zA-Z_][a-zA-Z0-9_]*"?)\s*\(([^;]+)\)`)
	reTablePKConstraint = regexp.MustCompile(`(?i)\bPRIMARY\s+KEY\s*\(([^)]+)\)`)
	reTableUQConstraint = regexp.MustCompile(`(?i)\bUNIQUE\s*\(([^)]+)\)`)
	reColName           = regexp.MustCompile(`[a-zA-Z_][a-zA-Z0-9_]*`)
	reAlterAddCol       = regexp.MustCompile(`(?is)^\s*ALTER\s+TABLE\s+("?[a-zA-Z_][a-zA-Z0-9_]*"?)\s+ADD\s+(?:COLUMN\s+)?(.*)$`)
	reTextDefaultLit    = regexp.MustCompile(`(?i)\bTEXT\b([^,\n;]*?)\bDEFAULT\s+('(?:''|[^'])*')`)
	reColumnTextDef     = regexp.MustCompile(`(?i)^(\s*)("?[a-zA-Z_][a-zA-Z0-9_]*"?)(\s+)TEXT\b(.*)$`)
	reWhereClause       = regexp.MustCompile(`(?i)\bWHERE\b`)
)

// knownIndexedTextColumns lists TEXT columns indexed in the same or later migrations so
// single-file ALTER TABLE / CREATE TABLE translations emit InnoDB-safe VARCHAR(255).
var knownIndexedTextColumns = map[string]map[string]bool{
	"users":       {"username": true, "email_hash": true},
	"posts":       {"slug": true, "status": true, "translation_group": true, "moderation_status": true},
	"constructs":  {"slug": true, "publish_status": true, "translation_group": true},
	"comments":    {"target_type": true, "body_hash": true, "status": true},
	"settings":    {"key": true},
	"permissions": {"key": true},
}

// SplitStatements splits SQL text on ';' outside quotes and comments.
func SplitStatements(sqlText string) []string {
	var stmts []string
	var cur strings.Builder
	n := len(sqlText)
	i := 0
	for i < n {
		c := sqlText[i]
		if c == '-' && i+1 < n && sqlText[i+1] == '-' {
			end := strings.IndexByte(sqlText[i:], '\n')
			if end == -1 {
				cur.WriteString(sqlText[i:])
				i = n
			} else {
				cur.WriteString(sqlText[i : i+end+1])
				i += end + 1
			}
			continue
		}
		if c == '/' && i+1 < n && sqlText[i+1] == '*' {
			end := strings.Index(sqlText[i+2:], "*/")
			if end == -1 {
				cur.WriteString(sqlText[i:])
				i = n
			} else {
				cur.WriteString(sqlText[i : i+2+end+2])
				i += 2 + end + 2
			}
			continue
		}
		if c == '\'' || c == '"' {
			quote := c
			cur.WriteByte(c)
			i++
			for i < n {
				ch := sqlText[i]
				cur.WriteByte(ch)
				i++
				if ch == quote {
					if i < n && sqlText[i] == quote {
						cur.WriteByte(quote)
						i++
						continue
					}
					break
				}
			}
			continue
		}
		if c == ';' {
			s := strings.TrimSpace(cur.String())
			if s != "" {
				stmts = append(stmts, s)
			}
			cur.Reset()
			i++
			continue
		}
		cur.WriteByte(c)
		i++
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		stmts = append(stmts, s)
	}
	return stmts
}

// transformCode applies fn only to SQL code segments outside comments and string literals.
func transformCode(stmt string, fn func(code string) string) string {
	var out strings.Builder
	var codeBuf strings.Builder
	flushCode := func() {
		if codeBuf.Len() > 0 {
			out.WriteString(fn(codeBuf.String()))
			codeBuf.Reset()
		}
	}

	n := len(stmt)
	i := 0
	for i < n {
		c := stmt[i]
		if c == '-' && i+1 < n && stmt[i+1] == '-' {
			flushCode()
			end := strings.IndexByte(stmt[i:], '\n')
			if end == -1 {
				out.WriteString(stmt[i:])
				return out.String()
			}
			out.WriteString(stmt[i : i+end+1])
			i += end + 1
			continue
		}
		if c == '/' && i+1 < n && stmt[i+1] == '*' {
			flushCode()
			end := strings.Index(stmt[i+2:], "*/")
			if end == -1 {
				out.WriteString(stmt[i:])
				return out.String()
			}
			out.WriteString(stmt[i : i+2+end+2])
			i += 2 + end + 2
			continue
		}
		if c == '\'' {
			flushCode()
			out.WriteByte(c)
			i++
			for i < n {
				ch := stmt[i]
				out.WriteByte(ch)
				i++
				if ch == '\'' {
					if i < n && stmt[i] == '\'' {
						out.WriteByte('\'')
						i++
						continue
					}
					break
				}
			}
			continue
		}
		codeBuf.WriteByte(c)
		i++
	}
	flushCode()
	return out.String()
}

func stripLeadingComments(stmt string) string {
	s := strings.TrimSpace(stmt)
	for {
		if strings.HasPrefix(s, "--") {
			idx := strings.IndexByte(s, '\n')
			if idx == -1 {
				return ""
			}
			s = strings.TrimSpace(s[idx+1:])
			continue
		}
		if strings.HasPrefix(s, "/*") {
			idx := strings.Index(s[2:], "*/")
			if idx == -1 {
				return ""
			}
			s = strings.TrimSpace(s[idx+4:])
			continue
		}
		return s
	}
}

func translateDDLPostgres(sqliteSQL string) string {
	stmts := SplitStatements(sqliteSQL)
	var out []string
	for _, raw := range stmts {
		head := stripLeadingComments(raw)
		if head == "" {
			continue
		}
		if rePragmaStmt.MatchString(head) {
			continue
		}

		translated := transformCode(head, func(code string) string {
			code = reIntPKAutoInc.ReplaceAllString(code, "BIGSERIAL PRIMARY KEY")
			code = reIntPK.ReplaceAllString(code, "BIGINT PRIMARY KEY")
			code = reIntegerType.ReplaceAllString(code, "BIGINT")
			code = reDatetimeType.ReplaceAllString(code, "TIMESTAMPTZ")
			code = reBlobType.ReplaceAllString(code, "BYTEA")
			code = reRealType.ReplaceAllString(code, "DOUBLE PRECISION")
			code = reCollateNocase.ReplaceAllString(code, "")
			return code
		})

		if reInsertOrIgnore.MatchString(translated) {
			translated = reInsertOrIgnore.ReplaceAllString(translated, "INSERT INTO")
			if !strings.Contains(strings.ToUpper(translated), "ON CONFLICT") {
				translated += " ON CONFLICT DO NOTHING"
			}
		}

		out = append(out, strings.TrimSpace(translated)+";")
	}
	return strings.Join(out, "\n")
}

// IsMySQLExistingIndex restores IF NOT EXISTS semantics lost in MySQL DDL.
// Only retry translation on a duplicate index name, and require the exact
// failing statement to come from a conditional CREATE INDEX.
func IsMySQLExistingIndex(source, statement string, err error) bool {
	var mysqlErr *mysql.MySQLError
	if !errors.As(err, &mysqlErr) || mysqlErr.Number != 1061 {
		return false
	}
	for _, raw := range SplitStatements(source) {
		head := stripLeadingComments(raw)
		if reCreateIdxOnHead.MatchString(head) && reCreateIdxIfNot.MatchString(head) &&
			strings.TrimSuffix(translateDDLMySQL(head), ";") == stripLeadingComments(statement) {
			return true
		}
	}
	return false
}

func translateDDLMySQL(sqliteSQL string) string {
	stmts := SplitStatements(sqliteSQL)
	indexedCols := collectIndexedColumns(stmts)

	var out []string
	for _, raw := range stmts {
		head := stripLeadingComments(raw)
		if head == "" {
			continue
		}
		if rePragmaStmt.MatchString(head) {
			continue
		}
		if isPartialCreateIndex(head) {
			comment := "-- partial index omitted on MySQL (enforced in application layer tx)"
			if len(out) > 0 {
				out[len(out)-1] = comment + "\n" + out[len(out)-1]
			} else {
				out = append(out, comment)
			}
			continue
		}

		if m := reCreateTableHead.FindStringSubmatch(head); m != nil {
			tableName := strings.ToLower(strings.Trim(m[1], `"`))
			translated := translateMySQLCreateTable(head, tableName, mergeIndexedCols(indexedCols[tableName], tableName))
			out = append(out, translated+";")
			continue
		}

		if m := reAlterAddCol.FindStringSubmatch(head); m != nil {
			tableName := strings.ToLower(strings.Trim(m[1], `"`))
			colDef := m[2]
			colDef = translateMySQLColumnDef(colDef, mergeIndexedCols(indexedCols[tableName], tableName), true)
			out = append(out, "ALTER TABLE "+strings.Trim(m[1], `"`)+" ADD COLUMN "+strings.TrimSpace(colDef)+";")
			continue
		}

		translated := transformCode(head, func(code string) string {
			code = reInsertOrIgnore.ReplaceAllString(code, "INSERT IGNORE INTO")
			code = reCreateIdxIfNot.ReplaceAllString(code, "$1")
			code = reCollateNocase.ReplaceAllString(code, " COLLATE utf8mb4_unicode_ci")
			code = reIntPKAutoInc.ReplaceAllString(code, "BIGINT AUTO_INCREMENT PRIMARY KEY")
			code = reIntPK.ReplaceAllString(code, "BIGINT PRIMARY KEY")
			code = reIntegerType.ReplaceAllString(code, "BIGINT")
			code = reDatetimeType.ReplaceAllString(code, "DATETIME(6)")
			code = replaceDefaultCurrentTimestamp(code)
			code = reBlobType.ReplaceAllString(code, "LONGBLOB")
			code = reRealType.ReplaceAllString(code, "DOUBLE")
			code = reKeyTableRef.ReplaceAllString(code, `${1}."key"`)
			code = reKeyParenList.ReplaceAllString(code, `${1}${2}("key"`)
			return code
		})
		translated = wrapMySQLFunctionalIndex(translated)
		out = append(out, strings.TrimSpace(translated)+";")
	}
	return strings.Join(out, "\n")
}

func replaceDefaultCurrentTimestamp(code string) string {
	return reDefaultCurTS.ReplaceAllStringFunc(code, func(m string) string {
		if strings.HasSuffix(m, "(") {
			return m
		}
		return "DEFAULT CURRENT_TIMESTAMP(6)"
	})
}

func mergeIndexedCols(local map[string]bool, tableName string) map[string]bool {
	known := knownIndexedTextColumns[strings.ToLower(strings.Trim(tableName, `"`))]
	if len(known) == 0 {
		return local
	}
	merged := make(map[string]bool, len(local)+len(known))
	for k, v := range local {
		merged[k] = v
	}
	for k, v := range known {
		merged[k] = v
	}
	return merged
}

func isPartialCreateIndex(stmt string) bool {
	loc := reCreateIdxOnHead.FindStringIndex(stmt)
	if loc == nil {
		return false
	}
	openIdx := loc[1] - 1
	closeIdx := findMatchingParen(stmt, openIdx)
	if closeIdx == -1 || closeIdx+1 >= len(stmt) {
		return false
	}
	tail := stmt[closeIdx+1:]
	hasWhere := false
	transformCode(tail, func(code string) string {
		if reWhereClause.MatchString(code) {
			hasWhere = true
		}
		return code
	})
	return hasWhere
}

// wrapMySQLFunctionalIndex wraps functional index expressions like ON users(LOWER(username))
// in an extra pair of parentheses as required by MySQL 8.4: ON users((LOWER(username))).
func wrapMySQLFunctionalIndex(stmt string) string {
	loc := reCreateIdxOnHead.FindStringIndex(stmt)
	if loc == nil {
		return stmt
	}
	openIdx := loc[1] - 1
	closeIdx := findMatchingParen(stmt, openIdx)
	if closeIdx == -1 || closeIdx <= openIdx {
		return stmt
	}
	exprList := stmt[openIdx+1 : closeIdx]
	parts := splitTopLevelCommas(exprList)
	changed := false
	for i, part := range parts {
		trimmed := strings.TrimSpace(part)
		if strings.HasPrefix(trimmed, "(") && strings.HasSuffix(trimmed, ")") {
			continue
		}
		if reFuncIndexExpr.MatchString(trimmed) {
			leadWS := part[:len(part)-len(strings.TrimLeft(part, " \t\r\n"))]
			trailWS := part[len(strings.TrimRight(part, " \t\r\n")):]
			parts[i] = leadWS + "(" + trimmed + ")" + trailWS
			changed = true
		}
	}
	if !changed {
		return stmt
	}
	return stmt[:openIdx+1] + strings.Join(parts, ",") + stmt[closeIdx:]
}

func findMatchingParen(s string, openIdx int) int {
	depth := 0
	n := len(s)
	for i := openIdx; i < n; i++ {
		switch s[i] {
		case '\'', '"':
			q := s[i]
			i++
			for i < n {
				if s[i] == q {
					if i+1 < n && s[i+1] == q {
						i++
					} else {
						break
					}
				}
				i++
			}
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func splitTopLevelCommas(s string) []string {
	var parts []string
	depth := 0
	start := 0
	n := len(s)
	for i := 0; i < n; i++ {
		switch s[i] {
		case '\'', '"':
			q := s[i]
			i++
			for i < n {
				if s[i] == q {
					if i+1 < n && s[i+1] == q {
						i++
					} else {
						break
					}
				}
				i++
			}
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func collectIndexedColumns(stmts []string) map[string]map[string]bool {
	result := make(map[string]map[string]bool)
	add := func(table, col string) {
		t := strings.ToLower(strings.Trim(table, `"`))
		c := strings.ToLower(strings.Trim(col, `"`))
		if t == "" || c == "" {
			return
		}
		if result[t] == nil {
			result[t] = make(map[string]bool)
		}
		result[t][c] = true
	}

	for _, raw := range stmts {
		head := stripLeadingComments(raw)
		if m := reCreateIndexCols.FindStringSubmatch(head); m != nil {
			table := m[1]
			for _, part := range strings.Split(m[2], ",") {
				col := strings.TrimSpace(part)
				col = stripSQLFuncWrapper(col)
				fields := strings.Fields(col)
				if len(fields) > 0 {
					add(table, fields[0])
				}
			}
		}
		if m := reCreateTableHead.FindStringSubmatch(head); m != nil {
			table := m[1]
			for _, pm := range reTablePKConstraint.FindAllStringSubmatch(head, -1) {
				for _, col := range reColName.FindAllString(pm[1], -1) {
					add(table, col)
				}
			}
			for _, um := range reTableUQConstraint.FindAllStringSubmatch(head, -1) {
				for _, col := range reColName.FindAllString(um[1], -1) {
					add(table, col)
				}
			}
		}
	}
	return result
}

func stripSQLFuncWrapper(expr string) string {
	expr = strings.TrimSpace(expr)
	upper := strings.ToUpper(expr)
	for _, fn := range []string{"LOWER(", "UPPER("} {
		if strings.HasPrefix(upper, fn) && strings.HasSuffix(expr, ")") {
			return strings.TrimSpace(expr[len(fn) : len(expr)-1])
		}
	}
	return expr
}

func translateMySQLCreateTable(stmt, tableName string, tableIdxCols map[string]bool) string {
	_ = tableName
	openIdx := strings.IndexByte(stmt, '(')
	closeIdx := strings.LastIndexByte(stmt, ')')
	if openIdx == -1 || closeIdx == -1 || closeIdx <= openIdx {
		return stmt
	}
	prefix := strings.TrimSpace(stmt[:openIdx])
	body := stmt[openIdx+1 : closeIdx]
	suffix := strings.TrimSpace(stmt[closeIdx+1:])

	lines := strings.Split(body, "\n")
	for i, line := range lines {
		lines[i] = translateMySQLColumnDef(line, tableIdxCols, false)
	}

	rebuilt := prefix + " (\n" + strings.Join(lines, "\n") + "\n)"
	if suffix != "" {
		rebuilt += " " + suffix
	}
	if !strings.Contains(strings.ToUpper(rebuilt), "ENGINE=") {
		rebuilt += " ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci"
	}
	return rebuilt
}

func translateMySQLColumnDef(line string, indexedCols map[string]bool, isAlter bool) string {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "--") || strings.HasPrefix(trimmed, "/*") {
		return line
	}

	upper := strings.ToUpper(trimmed)
	isConstraint := strings.HasPrefix(upper, "PRIMARY KEY") ||
		strings.HasPrefix(upper, "UNIQUE ") ||
		strings.HasPrefix(upper, "UNIQUE(") ||
		strings.HasPrefix(upper, "FOREIGN KEY") ||
		strings.HasPrefix(upper, "CHECK ") ||
		strings.HasPrefix(upper, "CHECK(") ||
		strings.HasPrefix(upper, "CONSTRAINT ")

	// Convert indexed / PK / UNIQUE TEXT columns to VARCHAR(255) for MySQL InnoDB compatibility.
	if !isConstraint {
		if m := reColumnTextDef.FindStringSubmatch(line); m != nil {
			colName := strings.ToLower(strings.Trim(m[2], `"`))
			restUpper := strings.ToUpper(m[4])
			needsVarchar := indexedCols[colName] ||
				strings.Contains(restUpper, "PRIMARY KEY") ||
				strings.Contains(restUpper, "UNIQUE")
			if needsVarchar {
				line = m[1] + m[2] + m[3] + "VARCHAR(255)" + m[4]
			} else if isAlter && strings.Contains(restUpper, "DEFAULT ") {
				// Use expression default valid in MySQL 8+ for TEXT columns.
				line = reTextDefaultLit.ReplaceAllString(line, "TEXT${1}DEFAULT ($2)")
			} else if strings.Contains(restUpper, "DEFAULT ") {
				line = reTextDefaultLit.ReplaceAllString(line, "TEXT${1}DEFAULT ($2)")
			}
		}
		line = reKeyColDef.ReplaceAllString(line, `${1}"key"${2}`)
	}

	return transformCode(line, func(code string) string {
		code = reIntPKAutoInc.ReplaceAllString(code, "BIGINT AUTO_INCREMENT PRIMARY KEY")
		code = reIntPK.ReplaceAllString(code, "BIGINT PRIMARY KEY")
		code = reIntegerType.ReplaceAllString(code, "BIGINT")
		code = reDatetimeType.ReplaceAllString(code, "DATETIME(6)")
		code = replaceDefaultCurrentTimestamp(code)
		code = reBlobType.ReplaceAllString(code, "LONGBLOB")
		code = reRealType.ReplaceAllString(code, "DOUBLE")
		code = reCollateNocase.ReplaceAllString(code, " COLLATE utf8mb4_unicode_ci")
		code = reKeyParenList.ReplaceAllString(code, `${1}${2}("key"`)
		return code
	})
}
