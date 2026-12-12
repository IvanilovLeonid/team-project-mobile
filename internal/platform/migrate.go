package platform

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgxpool"
)

// migrationLockID serialises migration runners across API instances that share
// one database.
const migrationLockID int64 = 7241001

// RunMigrations applies every *.sql file from files in lexical order exactly
// once and records applied versions in schema_migrations. Each file is applied
// in its own transaction. It returns the versions applied during this call.
func RunMigrations(ctx context.Context, pool *pgxpool.Pool, files fs.FS, logger *slog.Logger) ([]string, error) {
	if pool == nil {
		return nil, fmt.Errorf("migrations: nil pool")
	}
	if logger == nil {
		logger = slog.Default()
	}
	// Hold one dedicated connection and a session-level advisory lock so two
	// instances starting at the same time cannot apply the same file twice.
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("migrations: acquire connection: %w", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrationLockID); err != nil {
		return nil, fmt.Errorf("migrations: acquire advisory lock: %w", err)
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = conn.Exec(unlockCtx, `SELECT pg_advisory_unlock($1)`, migrationLockID)
	}()

	if _, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version text PRIMARY KEY,
			applied_at timestamptz NOT NULL DEFAULT now()
		)`); err != nil {
		return nil, fmt.Errorf("migrations: create schema_migrations: %w", err)
	}

	versions, err := fs.Glob(files, "*.sql")
	if err != nil {
		return nil, fmt.Errorf("migrations: list files: %w", err)
	}
	sort.Strings(versions)

	applied := make(map[string]bool)
	rows, err := conn.Query(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("migrations: read applied versions: %w", err)
	}
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			rows.Close()
			return nil, fmt.Errorf("migrations: scan applied version: %w", err)
		}
		applied[version] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("migrations: iterate applied versions: %w", err)
	}

	var newlyApplied []string
	for _, version := range versions {
		if applied[version] {
			continue
		}
		body, err := fs.ReadFile(files, version)
		if err != nil {
			return newlyApplied, fmt.Errorf("migrations: read %s: %w", version, err)
		}
		statements, err := SplitStatements(string(body))
		if err != nil {
			return newlyApplied, fmt.Errorf("migrations: parse %s: %w", version, err)
		}
		tx, err := conn.Begin(ctx)
		if err != nil {
			return newlyApplied, fmt.Errorf("migrations: begin %s: %w", version, err)
		}
		for _, statement := range statements {
			if _, err := tx.Exec(ctx, statement); err != nil {
				_ = tx.Rollback(ctx)
				return newlyApplied, fmt.Errorf("migrations: execute %s: %w", version, err)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version); err != nil {
			_ = tx.Rollback(ctx)
			return newlyApplied, fmt.Errorf("migrations: record %s: %w", version, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return newlyApplied, fmt.Errorf("migrations: commit %s: %w", version, err)
		}
		newlyApplied = append(newlyApplied, version)
		logger.Info("migration_applied", "version", version, "statements", len(statements))
	}
	return newlyApplied, nil
}

// SplitStatements splits a SQL file on semicolons while ignoring semicolons
// inside line comments, block comments, quoted strings, quoted identifiers and
// dollar-quoted bodies. It is deliberately small: it supports the SQL used by
// this project (including future EXCLUDE constraints and DO blocks), not the
// full PostgreSQL grammar.
func SplitStatements(sql string) ([]string, error) {
	var statements []string
	start := 0
	i := 0
	n := len(sql)

	flush := func(end int) {
		statement := strings.TrimSpace(sql[start:end])
		if statement != "" && hasSQLContent(statement) {
			statements = append(statements, statement)
		}
		start = end + 1
	}

	for i < n {
		switch {
		case sql[i] == '-' && i+1 < n && sql[i+1] == '-':
			i += 2
			for i < n && sql[i] != '\n' {
				i++
			}
		case sql[i] == '/' && i+1 < n && sql[i+1] == '*':
			end := strings.Index(sql[i+2:], "*/")
			if end < 0 {
				return nil, fmt.Errorf("unterminated block comment")
			}
			i += 2 + end + 2
		case sql[i] == '\'':
			closed, next := scanQuoted(sql, i, '\'')
			if !closed {
				return nil, fmt.Errorf("unterminated single-quoted string")
			}
			i = next
		case sql[i] == '"':
			closed, next := scanQuoted(sql, i, '"')
			if !closed {
				return nil, fmt.Errorf("unterminated double-quoted identifier")
			}
			i = next
		case sql[i] == '$':
			tagEnd := dollarTagEnd(sql, i)
			if tagEnd < 0 {
				i++
				continue
			}
			tag := sql[i : tagEnd+1]
			end := strings.Index(sql[tagEnd+1:], tag)
			if end < 0 {
				return nil, fmt.Errorf("unterminated dollar-quoted string %q", tag)
			}
			i = tagEnd + 1 + end + len(tag)
		case sql[i] == ';':
			flush(i)
			i++
		default:
			i++
		}
	}
	if start < n {
		statement := strings.TrimSpace(sql[start:])
		if statement != "" && hasSQLContent(statement) {
			statements = append(statements, statement)
		}
	}
	return statements, nil
}

// scanQuoted scans a quoted region starting at the opening quote. A doubled
// quote escapes the quote character. It returns whether the quote was closed
// and the index just past the closing quote.
func scanQuoted(sql string, start int, quote byte) (bool, int) {
	i := start + 1
	for i < len(sql) {
		if sql[i] == quote {
			if i+1 < len(sql) && sql[i+1] == quote {
				i += 2
				continue
			}
			return true, i + 1
		}
		i++
	}
	return false, i
}

// dollarTagEnd returns the index of the closing '$' of an opening dollar tag
// that starts at start, or -1 when the '$' is not a dollar quote (for example a
// positional parameter such as $1).
func dollarTagEnd(sql string, start int) int {
	for i := start + 1; i < len(sql); i++ {
		if sql[i] == '$' {
			return i
		}
		if !isDollarTagChar(sql[i]) {
			return -1
		}
	}
	return -1
}

func isDollarTagChar(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// hasSQLContent reports whether a statement contains anything besides
// whitespace and comments.
func hasSQLContent(statement string) bool {
	i := 0
	n := len(statement)
	for i < n {
		switch {
		case unicode.IsSpace(rune(statement[i])):
			i++
		case statement[i] == '-' && i+1 < n && statement[i+1] == '-':
			i += 2
			for i < n && statement[i] != '\n' {
				i++
			}
		case statement[i] == '/' && i+1 < n && statement[i+1] == '*':
			end := strings.Index(statement[i+2:], "*/")
			if end < 0 {
				return true
			}
			i += 2 + end + 2
		default:
			return true
		}
	}
	return false
}
