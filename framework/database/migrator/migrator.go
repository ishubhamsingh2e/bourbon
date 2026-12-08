// Package migrator provides embedded database migration management, schema versioning, and migration file scaffolding for Bourbon.
package migrator

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	baseFSMu sync.RWMutex
	baseFS   fs.FS
)

// MigrationStatus describes the execution state of an individual migration.
type MigrationStatus struct {
	Version   int64
	Name      string
	Applied   bool
	AppliedAt *time.Time
}

// SQLDBProvider is implemented by database adapters that provide access to *sql.DB and driver identification.
type SQLDBProvider interface {
	SQLDB() *sql.DB
	DriverName() string
}

// Migrator manages migration execution against a database connection.
type Migrator struct {
	db      *sql.DB
	dir     string
	dialect string
}

// ResolveMigrator resolves a *Migrator from any supported database instance (*sql.DB or SQLDBProvider).
func ResolveMigrator(db any, dir string) (*Migrator, error) {
	if db == nil {
		return nil, fmt.Errorf("migrator: db cannot be nil")
	}

	var sqlDB *sql.DB
	dialectName := "sqlite3"

	if provider, ok := db.(SQLDBProvider); ok {
		sqlDB = provider.SQLDB()
		dialectName = provider.DriverName()
	} else if rawSQL, ok := db.(*sql.DB); ok {
		sqlDB = rawSQL
	} else if getter, ok := db.(interface{ DB() *sql.DB }); ok {
		sqlDB = getter.DB()
	}

	if sqlDB == nil {
		return nil, fmt.Errorf("migrator: unsupported database type %T, must implement SQLDBProvider or *sql.DB", db)
	}

	return New(sqlDB, dir, dialectName)
}

// Migrate applies all pending database migrations in dir using the provided database connection.
func Migrate(db any, dir string) error {
	m, err := ResolveMigrator(db, dir)
	if err != nil {
		return err
	}
	return m.Migrate()
}

// Rollback rolls back the last database migration in dir using the provided database connection.
func Rollback(db any, dir string) error {
	m, err := ResolveMigrator(db, dir)
	if err != nil {
		return err
	}
	return m.Rollback()
}

// Status returns the migration status in dir using the provided database connection.
func Status(db any, dir string) ([]MigrationStatus, error) {
	m, err := ResolveMigrator(db, dir)
	if err != nil {
		return nil, err
	}
	return m.Status()
}

// Version returns the current applied schema version in dir using the provided database connection.
func Version(db any, dir string) (int64, error) {
	m, err := ResolveMigrator(db, dir)
	if err != nil {
		return 0, err
	}
	return m.Version()
}

// New constructs a new Migrator instance.
func New(db *sql.DB, dir string, dialectName string) (*Migrator, error) {
	if db == nil {
		return nil, fmt.Errorf("migrator: db connection cannot be nil")
	}
	if dir == "" {
		dir = filepath.Join("db", "migrations")
	}

	normDialect := strings.ToLower(strings.TrimSpace(dialectName))
	switch normDialect {
	case "sqlite", "sqlite3":
		normDialect = "sqlite3"
	case "postgres", "postgresql", "pgx":
		normDialect = "postgres"
	case "mysql", "mariadb":
		normDialect = "mysql"
	default:
		normDialect = "sqlite3"
	}

	return &Migrator{
		db:      db,
		dir:     dir,
		dialect: normDialect,
	}, nil
}

// Migrate applies all pending migrations.
func (m *Migrator) Migrate() error {
	ctx := context.Background()
	unlock, err := AcquireSQLAdvisoryLock(ctx, m.db, m.dialect, "bourbon_sql_migrations")
	if err != nil {
		return err
	}
	defer func() { _ = unlock() }()

	if err := m.ensureVersionTable(ctx); err != nil {
		return fmt.Errorf("migrator: ensure version table: %w", err)
	}
	migrations, err := collectSQLMigrations(m.dir)
	if err != nil {
		return err
	}
	applied, _, err := m.readApplied(ctx)
	if err != nil {
		return err
	}

	for _, mg := range migrations {
		if _, ok := applied[mg.Version]; ok {
			continue
		}
		if err := m.execMigration(ctx, mg.UpSQL, mg.Version, true); err != nil {
			return fmt.Errorf("migrator: up %s: %w", mg.Name, err)
		}
	}
	return nil
}

// Rollback rolls back the last applied migration.
func (m *Migrator) Rollback() error {
	ctx := context.Background()
	if err := m.ensureVersionTable(ctx); err != nil {
		return fmt.Errorf("migrator: ensure version table: %w", err)
	}
	migrations, err := collectSQLMigrations(m.dir)
	if err != nil {
		return err
	}
	_, order, err := m.readApplied(ctx)
	if err != nil {
		return err
	}
	if len(order) == 0 {
		return nil
	}

	lastVer := order[len(order)-1]
	for _, mg := range migrations {
		if mg.Version == lastVer {
			return m.execMigration(ctx, mg.DownSQL, mg.Version, false)
		}
	}
	return fmt.Errorf("migrator: migration %d not found in %s", lastVer, m.dir)
}

// Reset rolls back all applied migrations.
func (m *Migrator) Reset() error {
	ctx := context.Background()
	if err := m.ensureVersionTable(ctx); err != nil {
		return fmt.Errorf("migrator: ensure version table: %w", err)
	}
	migrations, err := collectSQLMigrations(m.dir)
	if err != nil {
		return err
	}
	_, order, err := m.readApplied(ctx)
	if err != nil {
		return err
	}
	byVer := make(map[int64]sqlMigrationFile, len(migrations))
	for _, mg := range migrations {
		byVer[mg.Version] = mg
	}
	for i := len(order) - 1; i >= 0; i-- {
		mg, ok := byVer[order[i]]
		if !ok {
			continue
		}
		if err := m.execMigration(ctx, mg.DownSQL, mg.Version, false); err != nil {
			return fmt.Errorf("migrator: down %s: %w", mg.Name, err)
		}
	}
	return nil
}

// Version returns the current database schema version number.
func (m *Migrator) Version() (int64, error) {
	ctx := context.Background()
	if err := m.ensureVersionTable(ctx); err != nil {
		return 0, fmt.Errorf("migrator: ensure version table: %w", err)
	}
	_, order, err := m.readApplied(ctx)
	if err != nil {
		return 0, err
	}
	if len(order) == 0 {
		return 0, nil
	}
	return order[len(order)-1], nil
}

// Status returns a list of all migrations and their applied status.
func (m *Migrator) Status() ([]MigrationStatus, error) {
	ctx := context.Background()
	migrations, err := collectSQLMigrations(m.dir)
	if err != nil {
		return nil, fmt.Errorf("migrator: failed collecting migrations from %s: %w", m.dir, err)
	}

	appliedMap, _, err := m.readApplied(ctx)
	if err != nil {
		appliedMap = make(map[int64]time.Time)
	}

	statuses := make([]MigrationStatus, 0, len(migrations))
	for _, mg := range migrations {
		st := MigrationStatus{
			Version: mg.Version,
			Name:    mg.Name,
		}
		if tstamp, ok := appliedMap[mg.Version]; ok {
			st.Applied = true
			tCopy := tstamp
			st.AppliedAt = &tCopy
		}
		statuses = append(statuses, st)
	}

	return statuses, nil
}

type sqlMigrationFile struct {
	Version int64
	Name    string
	UpSQL   string
	DownSQL string
}

func (m *Migrator) placeholder(pos int) string {
	if m.dialect == "postgres" {
		return fmt.Sprintf("$%d", pos)
	}
	return "?"
}

func (m *Migrator) ensureVersionTable(ctx context.Context) error {
	ddl := `CREATE TABLE IF NOT EXISTS goose_db_version (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		version_id BIGINT NOT NULL,
		is_applied BOOLEAN NOT NULL,
		tstamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	)`
	switch m.dialect {
	case "postgres":
		ddl = `CREATE TABLE IF NOT EXISTS goose_db_version (
			id BIGSERIAL PRIMARY KEY,
			version_id BIGINT NOT NULL,
			is_applied BOOLEAN NOT NULL,
			tstamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`
	case "mysql":
		ddl = `CREATE TABLE IF NOT EXISTS goose_db_version (
			id BIGINT AUTO_INCREMENT PRIMARY KEY,
			version_id BIGINT NOT NULL,
			is_applied BOOLEAN NOT NULL,
			tstamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP
		)`
	}
	_, err := m.db.ExecContext(ctx, ddl)
	return err
}

func (m *Migrator) readApplied(ctx context.Context) (map[int64]time.Time, []int64, error) {
	applied := make(map[int64]time.Time)
	var order []int64
	rows, err := m.db.QueryContext(ctx, "SELECT version_id, is_applied, tstamp FROM goose_db_version ORDER BY version_id ASC")
	if err != nil {
		return applied, order, nil
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var ver int64
		var ok bool
		var ts sql.NullTime
		if scanErr := rows.Scan(&ver, &ok, &ts); scanErr != nil {
			return nil, nil, scanErr
		}
		if ok {
			applied[ver] = ts.Time
			order = append(order, ver)
		}
	}
	return applied, order, rows.Err()
}

func (m *Migrator) execMigration(ctx context.Context, rawSQL string, version int64, up bool) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	for _, stmt := range splitSQLStatements(rawSQL) {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}

	if up {
		q := fmt.Sprintf("INSERT INTO goose_db_version (version_id, is_applied) VALUES (%s, %s)", m.placeholder(1), m.placeholder(2))
		if _, err := tx.ExecContext(ctx, q, version, true); err != nil {
			return err
		}
	} else {
		q := fmt.Sprintf("DELETE FROM goose_db_version WHERE version_id = %s", m.placeholder(1))
		if _, err := tx.ExecContext(ctx, q, version); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	tx = nil
	return nil
}

func collectSQLMigrations(dir string) ([]sqlMigrationFile, error) {
	baseFSMu.RLock()
	fsys := baseFS
	baseFSMu.RUnlock()

	var entries []fs.DirEntry
	var readFile func(name string) ([]byte, error)

	if fsys != nil {
		clean := strings.TrimPrefix(filepath.ToSlash(dir), "/")
		var err error
		entries, err = fs.ReadDir(fsys, clean)
		if err != nil {
			return nil, err
		}
		readFile = func(name string) ([]byte, error) {
			return fs.ReadFile(fsys, clean+"/"+name)
		}
	} else {
		var err error
		entries, err = os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		readFile = func(name string) ([]byte, error) {
			return os.ReadFile(filepath.Join(dir, name))
		}
	}

	var out []sqlMigrationFile
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		prefix := strings.SplitN(entry.Name(), "_", 2)[0]
		ver, err := strconv.ParseInt(prefix, 10, 64)
		if err != nil || ver <= 0 {
			continue
		}
		raw, err := readFile(entry.Name())
		if err != nil {
			return nil, err
		}
		upSQL, downSQL := splitGooseSections(string(raw))
		out = append(out, sqlMigrationFile{
			Version: ver,
			Name:    entry.Name(),
			UpSQL:   upSQL,
			DownSQL: downSQL,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

func splitSQLStatements(raw string) []string {
	cleaned := strings.ReplaceAll(raw, "-- +goose StatementBegin", "")
	cleaned = strings.ReplaceAll(cleaned, "-- +goose StatementEnd", "")

	var out []string
	var cur strings.Builder
	n := len(cleaned)
	inSingle := false
	inDouble := false
	inLineComment := false
	inBlockComment := false
	dollarTag := ""

	for i := 0; i < n; i++ {
		ch := cleaned[i]
		next := byte(0)
		if i+1 < n {
			next = cleaned[i+1]
		}

		if inLineComment {
			cur.WriteByte(ch)
			if ch == '\n' {
				inLineComment = false
			}
			continue
		}
		if inBlockComment {
			cur.WriteByte(ch)
			if ch == '*' && next == '/' {
				cur.WriteByte('/')
				i++
				inBlockComment = false
			}
			continue
		}
		if dollarTag != "" {
			if strings.HasPrefix(cleaned[i:], dollarTag) {
				cur.WriteString(dollarTag)
				i += len(dollarTag) - 1
				dollarTag = ""
				continue
			}
			cur.WriteByte(ch)
			continue
		}
		if inSingle {
			cur.WriteByte(ch)
			if ch == '\'' {
				if next == '\'' {
					cur.WriteByte('\'')
					i++
				} else {
					inSingle = false
				}
			} else if ch == '\\' && next != 0 {
				cur.WriteByte(next)
				i++
			}
			continue
		}
		if inDouble {
			cur.WriteByte(ch)
			if ch == '"' {
				if next == '"' {
					cur.WriteByte('"')
					i++
				} else {
					inDouble = false
				}
			}
			continue
		}

		if ch == '-' && next == '-' {
			inLineComment = true
			cur.WriteString("--")
			i++
			continue
		}
		if ch == '/' && next == '*' {
			inBlockComment = true
			cur.WriteString("/*")
			i++
			continue
		}
		if ch == '\'' {
			inSingle = true
			cur.WriteByte(ch)
			continue
		}
		if ch == '"' {
			inDouble = true
			cur.WriteByte(ch)
			continue
		}
		if ch == '$' {
			if tag, ok := parseDollarTag(cleaned[i:]); ok {
				dollarTag = tag
				cur.WriteString(tag)
				i += len(tag) - 1
				continue
			}
		}
		if ch == ';' {
			if trimmed := strings.TrimSpace(cur.String()); trimmed != "" {
				out = append(out, trimmed)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}

	if trimmed := strings.TrimSpace(cur.String()); trimmed != "" {
		out = append(out, trimmed)
	}
	return out
}

func parseDollarTag(s string) (string, bool) {
	if len(s) < 2 || s[0] != '$' {
		return "", false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '$' {
			return s[:i+1], true
		}
		isValid := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
		if !isValid {
			return "", false
		}
	}
	return "", false
}

// Create generates a new timestamped migration file with Up and Down sections.
func Create(dir string, name string, upSQL, downSQL string) (string, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("migrator: failed creating migrations dir: %w", err)
	}

	if strings.TrimSpace(name) == "" {
		name = "migration"
	}

	now := time.Now().UTC()
	timestampStr := now.Format("20060102150405")
	var currentTs int64
	_, _ = fmt.Sscanf(timestampStr, "%d", &currentTs)

	files, _ := os.ReadDir(dir)
	var maxTs int64 = 0
	for _, f := range files {
		if strings.HasSuffix(f.Name(), ".sql") {
			parts := strings.SplitN(f.Name(), "_", 2)
			var fileTs int64
			if _, err := fmt.Sscanf(parts[0], "%d", &fileTs); err == nil {
				if fileTs > maxTs {
					maxTs = fileTs
				}
			}
		}
	}

	if maxTs >= currentTs {
		tParsed, err := time.Parse("20060102150405", fmt.Sprintf("%d", maxTs))
		if err == nil {
			timestampStr = tParsed.Add(time.Second).Format("20060102150405")
		} else {
			timestampStr = fmt.Sprintf("%d", maxTs+1)
		}
	}

	snakeName := toSnakeCase(name)
	filename := fmt.Sprintf("%s_%s.sql", timestampStr, snakeName)
	filePath := filepath.Join(dir, filename)

	if upSQL == "" {
		tblName := deriveTableName(snakeName)
		upSQL = fmt.Sprintf("-- +bourbon StatementBegin\nCREATE TABLE IF NOT EXISTS %s (\n    id VARCHAR(36) PRIMARY KEY,\n    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,\n    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP\n);\n-- +bourbon StatementEnd", tblName)
	}
	if downSQL == "" {
		tblName := deriveTableName(snakeName)
		downSQL = fmt.Sprintf("-- +bourbon StatementBegin\nDROP TABLE IF EXISTS %s;\n-- +bourbon StatementEnd", tblName)
	}

	// Normalize Bourbon markers to goose-compatible markers
	content := fmt.Sprintf(`-- +goose Up
%s

-- +goose Down
%s
`, normalizeToEngineMarkers(upSQL), normalizeToEngineMarkers(downSQL))

	if err := os.WriteFile(filePath, []byte(content), 0644); err != nil {
		return "", fmt.Errorf("migrator: failed writing migration file: %w", err)
	}

	return filePath, nil
}

func deriveTableName(snakeName string) string {
	name := snakeName
	if strings.HasPrefix(name, "create_") {
		name = strings.TrimPrefix(name, "create_")
	} else if strings.HasPrefix(name, "add_") {
		name = strings.TrimPrefix(name, "add_")
	}
	if strings.HasSuffix(name, "_table") {
		name = strings.TrimSuffix(name, "_table")
	} else if strings.HasSuffix(name, "_tbl") {
		name = strings.TrimSuffix(name, "_tbl")
	}

	if name == "" || name == "migration" {
		return "items"
	}

	if strings.HasSuffix(name, "y") && !strings.HasSuffix(name, "ay") && !strings.HasSuffix(name, "ey") && !strings.HasSuffix(name, "oy") && !strings.HasSuffix(name, "uy") {
		return name[:len(name)-1] + "ies"
	}
	if strings.HasSuffix(name, "s") {
		return name
	}
	if strings.HasSuffix(name, "x") || strings.HasSuffix(name, "ch") || strings.HasSuffix(name, "sh") {
		return name + "es"
	}
	return name + "s"
}

func normalizeToEngineMarkers(s string) string {
	s = strings.ReplaceAll(s, "-- +bourbon Up", "-- +goose Up")
	s = strings.ReplaceAll(s, "-- +bourbon Down", "-- +goose Down")
	s = strings.ReplaceAll(s, "-- +bourbon StatementBegin", "-- +goose StatementBegin")
	s = strings.ReplaceAll(s, "-- +bourbon StatementEnd", "-- +goose StatementEnd")
	return s
}

func toSnakeCase(s string) string {
	var res []rune
	runes := []rune(s)
	for i, r := range runes {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				prev := runes[i-1]
				nextIsLower := i+1 < len(runes) && (runes[i+1] >= 'a' && runes[i+1] <= 'z')
				if (prev >= 'a' && prev <= 'z') || ((prev >= 'A' && prev <= 'Z') && nextIsLower) {
					res = append(res, '_')
				}
			}
			res = append(res, r+32)
		} else if r == ' ' || r == '-' {
			res = append(res, '_')
		} else {
			res = append(res, r)
		}
	}
	return string(res)
}
