package session

import (
	"strings"
	"testing"

	"github.com/hanchuanchuan/goInception/ast"
	"github.com/hanchuanchuan/goInception/parser"
)

func TestMySQL80IndexLengthAudit(t *testing.T) {
	for _, tc := range []struct {
		name, format, fields, keys, want string
		page                             int
	}{
		{"dynamic-exact", "dynamic", "a VARCHAR(768)", "a", "", 16384},
		{"dynamic-over", "dynamic", "a VARCHAR(769)", "a", "3072", 16384},
		{"8k-exact", "dynamic", "a VARCHAR(384)", "a", "", 8192},
		{"8k-over", "dynamic", "a VARCHAR(385)", "a", "1536", 8192},
		{"4k-exact", "dynamic", "a VARCHAR(192)", "a", "", 4096},
		{"4k-over", "dynamic", "a VARCHAR(193)", "a", "768", 4096},
		{"4k-nonstrict-aggregate", "dynamic", "a VARCHAR(193)", "a", "768", 4096},
		{"compact-column", "compact", "a VARCHAR(192)", "a", "767", 16384},
		{"compact-composite", "compact", "a VARCHAR(180), b VARCHAR(180)", "a,b", "", 16384},
		{"compact-aggregate", "compact", "a VARCHAR(150), b VARCHAR(150)", "a,b", "768", 4096},
		{"binary-and-prefix", "dynamic", "a VARBINARY(800), b INT", "a(764),b", "", 4096},
		{"unknown-page", "dynamic", "a VARCHAR(769)", "a", "", 0},
		{"unknown-format", "", "a VARCHAR(769)", "a", "", 16384},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := oceanbaseAddSession()
			s.setServerVersion("8.0.44", "MySQL Community Server")
			s.innodbLargePrefix = true
			s.mysqlIndexDefaults = mysqlIndexDefaults{pageSize: tc.page, engine: "InnoDB", rowFormat: tc.format, strict: tc.name != "4k-nonstrict-aggregate"}
			s.databaseCharset = "utf8mb4"
			s.dbName = "test"
			sql := "CREATE TABLE t (" + tc.fields + ", INDEX idx(" + tc.keys + ")) DEFAULT CHARSET=utf8mb4"
			node, err := parser.New().ParseOneStmt(sql, "", "")
			if err != nil {
				t.Fatal(err)
			}
			create := node.(*ast.CreateTableStmt)
			s.myRecord.Type = create
			table := s.buildTableInfo(create)
			idx := create.Constraints[0]
			s.checkCreateIndex(nil, idx.Name, idx.Keys, idx.Option, table, false, idx.Tp)
			audit := s.myRecord.Buf.String()
			if tc.want == "" && audit != "" || tc.want != "" && !strings.Contains(audit, tc.want+" bytes") {
				t.Fatalf("want limit %q, got %q", tc.want, audit)
			}
		})
	}
}
