package migrator

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// DestructiveFinding describes a potentially destructive SQL statement found in a migration.
type DestructiveFinding struct {
	File   string
	Line   int
	Reason string
	SQL    string
}

// MigrationPlan summarizes a pending migration and any destructive warnings.
type MigrationPlan struct {
	Version     int64
	Name        string
	Destructive []DestructiveFinding
	MissingDown bool
}

// MigrationLogEntry represents an audit log record stored in _bourbon_migration_logs.
type MigrationLogEntry struct {
	Version    int64
	Name       string
	Direction  string
	Checksum   string
	UpSQL      string
	DownSQL    string
	Status     string
	Env        string
	DurationMS int64
	AppliedAt  time.Time
}

// LogStore persists migration execution history in a database or external store.
type LogStore interface {
	EnsureSchema(ctx context.Context) error
	Record(ctx context.Context, entry MigrationLogEntry) error
	History(ctx context.Context) ([]MigrationLogEntry, error)
}

var destructivePatterns = []struct {
	re     *regexp.Regexp
	reason string
}{
	{regexp.MustCompile(`(?i)\bDROP\s+TABLE\b`), "DROP TABLE permanently deletes table data"},
	{regexp.MustCompile(`(?i)\bDROP\s+COLUMN\b`), "DROP COLUMN permanently deletes column data"},
	{regexp.MustCompile(`(?i)\bTRUNCATE\b`), "TRUNCATE deletes all rows in table"},
	{regexp.MustCompile(`(?i)\bALTER\s+COLUMN\b.*\bTYPE\b`), "ALTER COLUMN TYPE may cause lossy cast or table rewrite"},
	{regexp.MustCompile(`(?i)^\s*DELETE\s+FROM\s+\S+\s*;?\s*$`), "DELETE FROM without WHERE deletes all rows"},
}

// InspectSQL scans SQL text for destructive DDL/DML patterns.
func InspectSQL(file, sqlText string) []DestructiveFinding {
	if strings.Contains(sqlText, "-- +bourbon allow-destructive") {
		return nil
	}
	var findings []DestructiveFinding
	lines := strings.Split(sqlText, "\n")
	for idx, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "--") {
			continue
		}
		for _, p := range destructivePatterns {
			if p.re.MatchString(trimmed) {
				findings = append(findings, DestructiveFinding{
					File:   file,
					Line:   idx + 1,
					Reason: p.reason,
					SQL:    trimmed,
				})
				break
			}
		}
	}
	return findings
}

// SetFS configures an embedded fs.FS (such as embed.FS) for migration lookup.
func SetFS(fsys fs.FS) {
	baseFSMu.Lock()
	baseFS = fsys
	baseFSMu.Unlock()
}

// InspectMigrationFile extracts the Up section of a Goose migration file and scans it for destructive SQL.
func InspectMigrationFile(file, content string) ([]DestructiveFinding, bool) {
	upSQL, downSQL := splitGooseSections(content)
	return InspectSQL(file, upSQL), strings.TrimSpace(downSQL) == ""
}

// Plan previews pending migrations and flags destructive statements or missing Down blocks.
func (m *Migrator) Plan() ([]MigrationPlan, error) {
	statuses, err := m.Status()
	if err != nil {
		return nil, err
	}

	var plans []MigrationPlan
	for _, st := range statuses {
		if st.Applied {
			continue
		}
		fullPath := filepath.Join(m.dir, st.Name)
		raw, readErr := os.ReadFile(fullPath)
		if readErr != nil {
			plans = append(plans, MigrationPlan{Version: st.Version, Name: st.Name})
			continue
		}

		upSQL, downSQL := splitGooseSections(string(raw))
		plans = append(plans, MigrationPlan{
			Version:     st.Version,
			Name:        st.Name,
			Destructive: InspectSQL(st.Name, upSQL),
			MissingDown: strings.TrimSpace(downSQL) == "",
		})
	}
	return plans, nil
}

// SQLLogStore implements LogStore backed by _bourbon_migration_logs in *sql.DB.
type SQLLogStore struct {
	db *sql.DB
}

// NewSQLLogStore constructs a SQL-backed migration audit LogStore.
func NewSQLLogStore(db *sql.DB) *SQLLogStore {
	return &SQLLogStore{db: db}
}

// EnsureSchema creates _bourbon_migration_logs if it does not already exist.
func (s *SQLLogStore) EnsureSchema(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS _bourbon_migration_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		version INTEGER NOT NULL,
		name TEXT NOT NULL,
		direction TEXT NOT NULL,
		checksum TEXT NOT NULL,
		up_sql TEXT NOT NULL,
		down_sql TEXT NOT NULL,
		status TEXT NOT NULL,
		env TEXT NOT NULL,
		duration_ms INTEGER NOT NULL,
		applied_at TIMESTAMP NOT NULL
	)`)
	if err != nil {
		// Fallback for Postgres/MySQL where AUTOINCREMENT differs
		_, err = s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS _bourbon_migration_logs (
			version BIGINT NOT NULL,
			name VARCHAR(255) NOT NULL,
			direction VARCHAR(16) NOT NULL,
			checksum VARCHAR(64) NOT NULL,
			up_sql TEXT NOT NULL,
			down_sql TEXT NOT NULL,
			status VARCHAR(32) NOT NULL,
			env VARCHAR(64) NOT NULL,
			duration_ms BIGINT NOT NULL,
			applied_at TIMESTAMP NOT NULL
		)`)
	}
	return err
}

// Record inserts a migration audit log entry into _bourbon_migration_logs.
func (s *SQLLogStore) Record(ctx context.Context, e MigrationLogEntry) error {
	if e.AppliedAt.IsZero() {
		e.AppliedAt = time.Now().UTC()
	}
	if e.Checksum == "" {
		sum := sha256.Sum256([]byte(e.UpSQL + "\n" + e.DownSQL))
		e.Checksum = hex.EncodeToString(sum[:])
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO _bourbon_migration_logs (version, name, direction, checksum, up_sql, down_sql, status, env, duration_ms, applied_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.Version, e.Name, e.Direction, e.Checksum, e.UpSQL, e.DownSQL, e.Status, e.Env, e.DurationMS, e.AppliedAt,
	)
	return err
}

// History returns all recorded migration audit log entries ordered by applied_at.
func (s *SQLLogStore) History(ctx context.Context) ([]MigrationLogEntry, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT version, name, direction, checksum, up_sql, down_sql, status, env, duration_ms, applied_at
		 FROM _bourbon_migration_logs ORDER BY applied_at ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var entries []MigrationLogEntry
	for rows.Next() {
		var e MigrationLogEntry
		if err := rows.Scan(&e.Version, &e.Name, &e.Direction, &e.Checksum, &e.UpSQL, &e.DownSQL, &e.Status, &e.Env, &e.DurationMS, &e.AppliedAt); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// RestoreFiles reconstructs missing .sql migration files into targetDir from recorded audit entries.
func RestoreFiles(targetDir string, entries []MigrationLogEntry) ([]string, error) {
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return nil, err
	}
	var restored []string
	seen := make(map[string]bool)
	for _, e := range entries {
		if e.Direction != "up" || e.Status != "applied" || seen[e.Name] {
			continue
		}
		seen[e.Name] = true
		dest := filepath.Join(targetDir, filepath.Base(e.Name))
		if _, err := os.Stat(dest); err == nil {
			continue
		}
		content := fmt.Sprintf("-- +goose Up\n%s\n\n-- +goose Down\n%s\n", strings.TrimSpace(e.UpSQL), strings.TrimSpace(e.DownSQL))
		if err := os.WriteFile(dest, []byte(content), 0644); err != nil {
			return restored, err
		}
		restored = append(restored, dest)
	}
	return restored, nil
}

func splitGooseSections(content string) (upSQL, downSQL string) {
	upIdx := strings.Index(content, "-- +goose Up")
	downIdx := strings.Index(content, "-- +goose Down")
	if upIdx == -1 {
		return content, ""
	}
	upStart := upIdx + len("-- +goose Up")
	if downIdx == -1 {
		return content[upStart:], ""
	}
	if downIdx > upIdx {
		return content[upStart:downIdx], content[downIdx+len("-- +goose Down"):]
	}
	return content[upStart:], content[downIdx+len("-- +goose Down"):upIdx]
}
