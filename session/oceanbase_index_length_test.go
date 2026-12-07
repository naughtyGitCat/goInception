package session

import (
	"context"
	"strings"
	"testing"

	"github.com/hanchuanchuan/goInception/ast"
	"github.com/hanchuanchuan/goInception/parser"
)

func TestMySQLIndexLengthAuditUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name, version, columnType, wantLimit string
		largePrefix                          bool
	}{
		{"legacy", "5.6.51", "varchar(256)", "767", false},
		{"large-prefix-57", "5.7.44", "varchar(256)", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, table := oceanbaseAddSession()
			s.setServerVersion(tc.version, "MySQL Community Server")
			s.innodbLargePrefix = tc.largePrefix
			s.databaseCharset = "utf8mb4"
			table.IsNew = true
			table.Fields = append(table.Fields, FieldInfo{Field: "a", Type: tc.columnType, Collation: "utf8mb4_general_ci"})
			alter := oceanbaseAddStatement(t, "ALTER TABLE t ADD INDEX idx(a)")
			s.checkAddConstraint(table, alter.Specs[0])
			if tc.wantLimit == "" {
				if s.myRecord.ErrLevel != 0 {
					t.Fatalf("unexpected audit error: %s", s.myRecord.Buf)
				}
			} else if s.myRecord.ErrLevel != 2 || !strings.Contains(s.myRecord.Buf.String(), tc.wantLimit+" bytes") {
				t.Fatalf("expected %s-byte error, got: %s", tc.wantLimit, s.myRecord.Buf)
			}
		})
	}
}

func TestOceanBaseIndexLengthAudit(t *testing.T) {
	for _, tc := range []struct {
		name, version, mode, sql string
		wantLimit                string
	}{
		{"3073", "4.3.5.6", "MYSQL", "CREATE INDEX idx ON t(a(768), c)", ""},
		{"4096", "4.5.0.0", "MYSQL", "ALTER TABLE t ADD INDEX idx(a(512), b(512))", ""},
		{"exact-with-integer", "4.5.0.0", "MYSQL", "CREATE INDEX idx ON t(a,b,id)", ""},
		{"one-over-create-index", "4.3.5.6", "MYSQL", "CREATE INDEX idx ON t(a,b,c)", "16384"},
		{"mixed-alter-deferred", "4.5.0.0", "MYSQL", "ALTER TABLE t ADD INDEX idx(a,b,c), MODIFY COLUMN a VARCHAR(1024)", ""},
		{"one-over-alter", "4.5.0.0", "MYSQL", "ALTER TABLE t ADD INDEX idx(a,b,c)", "16384"},
		{"prefix-over", "5.0.1.0", "MYSQL", "CREATE INDEX idx ON t(a(2048),b(2048),c)", "16384"},
		{"inline-exact", "5.0.1.0", "MYSQL", "CREATE TABLE u(id BIGINT PRIMARY KEY, a VARCHAR(4096) CHARACTER SET utf8mb4, INDEX idx(a))", ""},
		{"inline-explicit-column-charset", "5.0.1.0", "MYSQL", "CREATE TABLE u(id BIGINT PRIMARY KEY, a VARCHAR(4096) CHARACTER SET utf8mb4, c VARBINARY(1), INDEX idx(a,c)) DEFAULT CHARSET=latin1", "16384"},
		{"inline-utf8-alias", "5.0.1.0", "MYSQL", "CREATE TABLE u(id BIGINT PRIMARY KEY, a VARCHAR(4096) CHARACTER SET utf8, c VARBINARY(1), INDEX idx(a,c))", "16384"},
		{"inline-table-charset", "5.0.1.0", "MYSQL", "CREATE TABLE u(id BIGINT PRIMARY KEY, a VARCHAR(4096), c VARBINARY(1), INDEX idx(a,c)) DEFAULT CHARSET=utf8mb4", "16384"},
		{"unknown-charset", "4.5.0.0", "MYSQL", "CREATE INDEX idx ON t(a,b,c,unknown_charset)", ""},
		{"prior-charset-ddl", "4.5.0.0", "MYSQL", "CREATE INDEX idx ON t(a,b,c)", ""},
		{"pre-4.0-deferred", "3.2.4.0", "MYSQL", "CREATE INDEX idx ON t(a,b,c)", ""},
		{"4.0-exact", "4.0.0.0", "MYSQL", "CREATE INDEX idx ON t(a,b)", ""},
		{"4.0-over", "4.0.0.0", "MYSQL", "CREATE INDEX idx ON t(a,b,c)", "16384"},
		{"maintenance-version", "4.5.0.1", "MYSQL", "CREATE INDEX idx ON t(a,b,c)", "16384"},
		{"5.0-over", "5.0.0.0", "MYSQL", "CREATE INDEX idx ON t(a,b,c)", "16384"},
		{"unknown-mode", "4.5.0.0", "", "CREATE INDEX idx ON t(a,b,c)", ""},
		{"oracle-mode", "4.5.0.0", "ORACLE", "CREATE INDEX idx ON t(a,b,c)", ""},
		{"primary", "4.5.0.0", "MYSQL", "ALTER TABLE t ADD PRIMARY KEY(a,b,c)", ""},
		{"fulltext", "4.5.0.0", "MYSQL", "CREATE FULLTEXT INDEX idx ON t(a,b,c)", ""},
		{"spatial", "4.5.0.0", "MYSQL", "CREATE SPATIAL INDEX idx ON t(a,b,c)", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, table := oceanbaseAddSession()
			s.setServerVersion("5.7.25-OceanBase_CE-v"+tc.version, "OceanBase")
			s.obMySQLMode = tc.mode == "MYSQL"
			s.dbName = "test"
			s.dbCacheList = map[string]*DBInfo{"test": {Name: "test", IsNew: true}}
			s.databaseCharset = "utf8mb4"
			table.Name, table.IsNew = "t", true
			table.Fields = append(table.Fields,
				FieldInfo{Field: "a", Type: "varchar(2048)", Collation: "utf8mb4_general_ci"},
				FieldInfo{Field: "b", Type: "varchar(2048)", Collation: "utf8mb4_bin"},
				FieldInfo{Field: "c", Type: "varbinary(1)", Collation: "binary"},
				FieldInfo{Field: "unknown_charset", Type: "varchar(10)", Collation: "unknown_ci"})
			s.tableCacheList["test.t"] = table
			s.tableCacheList["test.u"] = &TableInfo{IsDeleted: true}
			node, err := parser.New().ParseOneStmt(tc.sql, "", "")
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "prior-charset-ddl" {
				prior := oceanbaseAddStatement(t, "ALTER TABLE t DEFAULT CHARSET=latin1")
				s.recordSets.Append(&Record{Type: prior})
			}
			s.myRecord.Type = node
			if alter, ok := node.(*ast.AlterTableStmt); ok {
				// The ALTER dispatcher routes ADD INDEX to checkAddConstraint.
				s.checkAddConstraint(table, alter.Specs[0])
			} else {
				s.processCommand(context.Background(), node, tc.sql)
			}
			got := strings.Contains(s.myRecord.Buf.String(), "16384")
			if got != (tc.wantLimit != "") || (got && s.myRecord.ErrLevel != 2) {
				t.Fatalf("index limit = %v (level %d), want %q; audit: %s", got, s.myRecord.ErrLevel, tc.wantLimit, s.myRecord.Buf)
			}
		})
	}
}
