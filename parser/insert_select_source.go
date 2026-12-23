package parser

import (
	"strings"

	"github.com/hanchuanchuan/goInception/mysql"
)

// InsertSelectSource returns the original FROM ... WHERE bytes of an already
// AST-validated, single-source INSERT SELECT. Restoring expressions can change
// NOT precedence and string escapes. Executable comments are version dependent.
func InsertSelectSource(sql string, mode mysql.SQLMode) (string, bool) {
	s := NewScanner(sql)
	s.SetSQLMode(mode)
	start := -1
	for {
		previous := s.r.pos().Offset
		tok, pos, word := s.scan()
		// Any consumed comment leaves non-whitespace bytes in the gap; the
		// zero-progress guard below catches invalid tokens that scan() skips.
		if len(s.errs) != 0 || strings.TrimSpace(sql[previous:pos.Offset]) != "" {
			return "", false
		}
		if tok == 0 {
			if start < 0 {
				return "", false
			}
			return sql[start:], true
		}
		if tok == ';' || s.r.pos().Offset <= previous {
			return "", false
		}
		if tok == identifier && strings.EqualFold(word, "FROM") {
			if start >= 0 {
				return "", false
			}
			start = pos.Offset
		}
	}
}
