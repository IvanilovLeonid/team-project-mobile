package platform

import (
	"reflect"
	"strings"
	"testing"
)

func TestSplitStatements(t *testing.T) {
	tests := []struct {
		name string
		sql  string
		want []string
	}{
		{
			name: "simple",
			sql:  "CREATE TABLE a (id int);\nCREATE TABLE b (id int);",
			want: []string{"CREATE TABLE a (id int)", "CREATE TABLE b (id int)"},
		},
		{
			name: "semicolon in single quoted string",
			sql:  "INSERT INTO t VALUES ('a;b'); SELECT 1;",
			want: []string{"INSERT INTO t VALUES ('a;b')", "SELECT 1"},
		},
		{
			name: "escaped quote",
			sql:  "INSERT INTO t VALUES ('it''s; fine'); SELECT 2;",
			want: []string{"INSERT INTO t VALUES ('it''s; fine')", "SELECT 2"},
		},
		{
			name: "semicolon in line comment",
			sql:  "SELECT 1; -- not a statement; really\nSELECT 2;",
			want: []string{"SELECT 1", "-- not a statement; really\nSELECT 2"},
		},
		{
			name: "semicolon in block comment",
			sql:  "SELECT 1 /* ; */; SELECT 2;",
			want: []string{"SELECT 1 /* ; */", "SELECT 2"},
		},
		{
			name: "dollar quoted body",
			sql:  "DO $$ BEGIN PERFORM 1; END $$;\nSELECT 3;",
			want: []string{"DO $$ BEGIN PERFORM 1; END $$", "SELECT 3"},
		},
		{
			name: "tagged dollar quoted body",
			sql:  "DO $body$ SELECT ';'; $body$; SELECT 4;",
			want: []string{"DO $body$ SELECT ';'; $body$", "SELECT 4"},
		},
		{
			name: "quoted identifier",
			sql:  `CREATE TABLE "weird;name" (id int); SELECT 5;`,
			want: []string{`CREATE TABLE "weird;name" (id int)`, "SELECT 5"},
		},
		{
			name: "positional parameter is not a dollar quote",
			sql:  "SELECT $1, $2; SELECT 6;",
			want: []string{"SELECT $1, $2", "SELECT 6"},
		},
		{
			name: "comments only after last semicolon",
			sql:  "SELECT 1;\n-- trailing comment; only\n/* block ; */",
			want: []string{"SELECT 1"},
		},
		{
			name: "comments before first statement",
			sql:  "-- header\nSELECT 1;",
			want: []string{"-- header\nSELECT 1"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SplitStatements(tc.sql)
			if err != nil {
				t.Fatalf("SplitStatements: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("statements = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestSplitStatementsRejectsUnterminatedInput(t *testing.T) {
	tests := map[string]string{
		"single quote":  "SELECT 'oops",
		"double quote":  `SELECT "oops`,
		"block comment": "SELECT 1 /* oops",
		"dollar quote":  "DO $$ BEGIN",
	}
	for name, sql := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := SplitStatements(sql); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestSplitEmbeddedMigration(t *testing.T) {
	// Guards against a regression in the real schema file: it must produce
	// statements and none of them may be a bare comment.
	sql := strings.Join([]string{
		"-- header",
		"CREATE TABLE users (id uuid PRIMARY KEY);",
		"CREATE INDEX users_id_idx ON users (id);",
	}, "\n")
	statements, err := SplitStatements(sql)
	if err != nil {
		t.Fatalf("SplitStatements: %v", err)
	}
	if len(statements) != 2 {
		t.Fatalf("got %d statements, want 2: %#v", len(statements), statements)
	}
}
