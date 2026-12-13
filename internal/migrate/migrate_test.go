package migrate

import (
	"strings"
	"testing"
)

func TestStatementsSplit(t *testing.T) {
	content := `-- a comment
CREATE TABLE t (
	id INT NOT NULL,
	name VARCHAR(10) NOT NULL
) ENGINE=InnoDB;

ALTER TABLE t ADD COLUMN x DATETIME NULL;
ALTER TABLE t
	ADD COLUMN y INT NOT NULL DEFAULT 0;
`
	got := statements(content)
	if len(got) != 3 {
		t.Fatalf("statements = %d, want 3: %#v", len(got), got)
	}
	if !strings.HasPrefix(got[0], "CREATE TABLE t") {
		t.Errorf("first statement = %q", got[0])
	}
	if strings.Contains(got[0], ";") {
		t.Errorf("statement keeps its semicolon: %q", got[0])
	}
	if !strings.Contains(got[2], "ADD COLUMN y") {
		t.Errorf("multi-line statement lost: %q", got[2])
	}
}

func TestStatementsSkipsCommentsAndBlanks(t *testing.T) {
	got := statements("-- only a comment\n\n-- another\n")
	if len(got) != 0 {
		t.Fatalf("expected no statements, got %#v", got)
	}
}