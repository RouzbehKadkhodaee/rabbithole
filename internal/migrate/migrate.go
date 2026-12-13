// Package migrate applies the embedded schema files in order, recording
// each one in a schema_migrations table so nothing is applied twice.
package migrate

import (
	"database/sql"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"lets.go/internal/schema"
)

const createTable = `CREATE TABLE IF NOT EXISTS schema_migrations (
	name VARCHAR(191) NOT NULL,
	applied DATETIME NOT NULL,
	PRIMARY KEY (name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci`

// Apply runs every pending schema file (lexical order) against db.
// It returns the names of the migrations it applied.
func Apply(db *sql.DB) ([]string, error) {
	if _, err := db.Exec(createTable); err != nil {
		return nil, err
	}

	applied := make(map[string]bool)
	rows, err := db.Query(`SELECT name FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		applied[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	entries, err := fs.ReadDir(schema.FS, ".")
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") && !applied[e.Name()] {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	var done []string
	for _, name := range names {
		content, err := schema.FS.ReadFile(name)
		if err != nil {
			return nil, err
		}
		for _, stmt := range statements(string(content)) {
			if _, err := db.Exec(stmt); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations (name, applied) VALUES (?, UTC_TIMESTAMP())`, name); err != nil {
			return nil, err
		}
		done = append(done, name)
	}
	return done, nil
}

// statements splits a schema file into individual statements. Schema files
// are simple DDL: "--" comment lines and semicolon-terminated statements,
// with no semicolons inside strings or triggers.
func statements(content string) []string {
	var out []string
	var b strings.Builder
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "--") {
			continue
		}
		b.WriteString(line)
		b.WriteString("\n")
		if strings.HasSuffix(trimmed, ";") {
			stmt := strings.TrimSpace(b.String())
			stmt = strings.TrimSuffix(stmt, ";")
			if stmt != "" {
				out = append(out, stmt)
			}
			b.Reset()
		}
	}
	if rest := strings.TrimSpace(b.String()); rest != "" {
		out = append(out, rest)
	}
	return out
}