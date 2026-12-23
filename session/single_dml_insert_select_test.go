package session

import (
	"bytes"
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"

	"github.com/hanchuanchuan/goInception/parser"
)

func insertSelectTables() []*TableInfo {
	return []*TableInfo{
		reviewTable("t",
			FieldInfo{Field: "id", Type: "bigint(20)", Null: "NO", Key: "PRI"},
			FieldInfo{Field: "a", Type: "int(11)", Null: "YES"},
			FieldInfo{Field: "b", Type: "varchar(64)", Null: "YES"},
		),
		reviewSourceTable(),
	}
}

func protectedInsertSelectOptions(checkOnly bool) *SourceOptions {
	return &SourceOptions{
		SingleDML:         true,
		Check:             checkOnly,
		Execute:           !checkOnly,
		IgnoreWarnings:    true,
		WaitTimeout:       300,
		RealRowCount:      true,
		OBCountProtection: true,
	}
}

func TestSingleDMLInsertSelectProtectedAllowed(t *testing.T) {
	base := "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1"
	cases := []struct {
		name string
		sql  string
	}{
		{"basic", base},
		{"unqualified_schema", "INSERT INTO t (a) SELECT x FROM s WHERE id >= 1"},
		{"same_table", "INSERT INTO test.t (a) SELECT t.a FROM test.t WHERE t.id BETWEEN 1 AND 10"},
		{"literal_constants", "INSERT INTO test.t (a, b) SELECT -1, 'x' FROM test.s WHERE s.id = 1"},
		{"where_full_subset", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE (s.id + 1) * 2 / 3 - 1 >= 0 AND NOT (s.x IS NULL OR s.id NOT IN (1 + 1, -2, 'a')) AND s.x NOT LIKE 'a%' AND s.id NOT BETWEEN 1 AND 2"},
		{"where_comparisons", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id != 1 OR s.x <> 'a' OR s.id <= 2 OR s.id < 3 OR s.id > 0 OR s.id = 1"},
		{"where_is_not_null", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.x IS NOT NULL"},
		{"where_unary_and_arithmetic", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = +1 OR s.id = -1 OR s.id + 1 > 2"},
		{"parenthesized_projection", "INSERT INTO test.t (a) SELECT (s.x) FROM test.s WHERE (s.id) = 1"},
		{"plain_column_predicate", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id"},
		{"like_columns", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.x LIKE s.x"},
		{"parenthesized_and_or", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE (s.id = 1 OR s.id = 2) AND s.x IS NULL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := &singleDMLTestDriver{countRows: [][]driver.Value{{int64(5)}}}
			opt := protectedInsertSelectOptions(false)
			s, r := newOBReviewSession(t, state, DBTypeOceanBase, opt, tc.sql, insertSelectTables()...)
			if _, err := s.processCommand(context.Background(), r.Type, r.Sql); err != nil {
				t.Fatalf("processCommand: %v", err)
			}
			if r.ErrLevel != 0 || r.AffectedRows != 5 {
				t.Fatalf("level=%d rows=%d err=%s", r.ErrLevel, r.AffectedRows, r.Buf.String())
			}
			if state.mutations != 0 || state.connections != 1 || countCalls(state) != 1 {
				t.Fatalf("mutations=%d connections=%d countCalls=%d calls=%+v", state.mutations, state.connections, countCalls(state), state.calls)
			}
			for _, call := range state.calls {
				lower := strings.ToLower(call.sql)
				if strings.Contains(lower, "explain") || strings.HasPrefix(lower, "update ") || strings.HasPrefix(lower, "insert ") || strings.HasPrefix(lower, "delete ") {
					t.Fatalf("unexpected non-protected or mutation call: %s", call.sql)
				}
			}
		})
	}
}

func TestSingleDMLInsertSelectPreservesSourceText(t *testing.T) {
	for _, source := range []string{
		"FROM test.s WHERE NOT s.id=1",
		"FROM `test`.`s` WHERE `id`=1",
		`FROM s WHERE x='a\\b'`,
		`FROM s WHERE x='a\\'`,
		`FROM s WHERE x LIKE 'a\\%' AND x <> '/*not a comment*/'`,
		"fRoM s\nWHERE id > 1 AND (x='it''s' OR x='FROM')",
	} {
		t.Run(source, func(t *testing.T) {
			state := &singleDMLTestDriver{countRows: [][]driver.Value{{int64(1)}}}
			text := "INSERT INTO t (b) SELECT '复制 FROM s WHERE' " + source
			s, r := newOBReviewSession(t, state, DBTypeOceanBase, protectedInsertSelectOptions(true), text, insertSelectTables()...)
			if _, err := s.processCommand(context.Background(), r.Type, r.Sql); err != nil {
				t.Fatal(err)
			}
			if r.ErrLevel != 0 || countCalls(state) != 1 {
				t.Fatalf("count rejected: %s", r.Buf.String())
			}
			for _, call := range state.calls {
				if strings.Contains(strings.ToLower(call.sql), "count(") && call.sql != "SELECT COUNT(*) "+source {
					t.Fatalf("count changed source: %q", call.sql)
				}
			}
		})
	}
}

func TestSingleDMLInsertSelectRestrictedRejected(t *testing.T) {
	cases := []struct {
		name string
		sql  string
	}{
		{"version_comment", "INSERT INTO t(a) SELECT x FROM s WHERE id >= 1 /*!99999 AND id<=10 */"},
		{"untrusted_comment", "INSERT INTO t(a) SELECT x FROM s WHERE id >= 1 # comment"},
		{"schema_case", "INSERT INTO test.t (a) SELECT x FROM TEST.s WHERE id = 1"},
		{"wrong_source_schema", "INSERT INTO test.t (a) SELECT s.x FROM other.s WHERE s.id = 1"},
		{"source_alias", "INSERT INTO test.t (a) SELECT sx.x FROM s AS sx WHERE sx.id = 1"},
		{"star", "INSERT INTO test.t (a) SELECT * FROM test.s WHERE s.id = 1"},
		{"join", "INSERT INTO test.t (a) SELECT s.x FROM test.s JOIN u ON s.id = u.id WHERE s.id = 1"},
		{"subquery_in", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id IN (SELECT id FROM test.s)"},
		{"union", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1 UNION SELECT x FROM test.s WHERE s.id = 2"},
		{"aggregate", "INSERT INTO test.t (a) SELECT COUNT(*) FROM test.s WHERE s.id = 1"},
		{"distinct", "INSERT INTO test.t (a) SELECT DISTINCT s.x FROM test.s WHERE s.id = 1"},
		{"order_by", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1 ORDER BY s.id"},
		{"limit", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1 LIMIT 1"},
		{"function_projection", "INSERT INTO test.t (a) SELECT NOW() FROM test.s WHERE s.id = 1"},
		{"function_where", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE ABS(s.id) > 1"},
		{"variable_where", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = @@version"},
		{"user_variable_where", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = @v"},
		{"for_update", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1 FOR UPDATE"},
		{"share_lock", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1 LOCK IN SHARE MODE"},
		{"insert_hint", "INSERT /*+ MAX_EXECUTION_TIME(1) */ INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1"},
		{"select_hint", "INSERT INTO test.t (a) SELECT /*+ MAX_EXECUTION_TIME(1) */ s.x FROM test.s WHERE s.id = 1"},
		{"insert_ignore", "INSERT IGNORE INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1"},
		{"on_duplicate", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1 ON DUPLICATE KEY UPDATE a = 1"},
		{"replace", "REPLACE INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1"},
		{"missing_columns", "INSERT INTO test.t SELECT s.x FROM test.s WHERE s.id = 1"},
		{"arithmetic_projection", "INSERT INTO test.t (a) SELECT s.x + 1 FROM test.s WHERE s.id = 1"},
		{"regexp_where", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1 AND s.x NOT REGEXP 'a'"},
		{"null_safe_equal", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id <=> 1"},
		{"bitwise_where", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id & 1"},
		{"modulo_where", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id % 2 = 0"},
		{"is_true", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id IS TRUE"},
		{"exists_subquery", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE EXISTS (SELECT 1 FROM test.s)"},
		{"column_alias", "INSERT INTO test.t (a) SELECT s.x AS y FROM test.s WHERE s.id = 1"},
		{"wrong_qualifier", "INSERT INTO test.t (a) SELECT other.s.x FROM test.s WHERE other.s.id = 1"},
		{"source_partition", "INSERT INTO test.t (a) SELECT s.x FROM test.s PARTITION (p0) WHERE s.id = 1"},
		{"source_index_hint", "INSERT INTO test.t (a) SELECT s.x FROM test.s FORCE INDEX (idx) WHERE s.id = 1"},
		{"target_partition", "INSERT INTO test.t PARTITION (p0) (a) SELECT s.x FROM test.s WHERE s.id = 1"},
		{"with_cte", "INSERT INTO test.t (a) WITH c AS (SELECT x FROM test.s) SELECT x FROM c WHERE x = 1"},
		{"constant_where", "INSERT INTO t(a) SELECT x FROM s WHERE 1=1"},
		{"missing_where", "INSERT INTO test.t (a) SELECT s.x FROM test.s"},
		{"in_column_list", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id IN (s.x)"},
		{"nested_in_column", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id IN (1, -(s.x + 1))"},
		{"signed_column_projection", "INSERT INTO test.t (a) SELECT -(s.x) FROM test.s WHERE s.id = 1"},
		{"target_as_source", "INSERT INTO test.t (a) SELECT t.a FROM test.s WHERE s.id = 1"},
		{"like_function", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.x LIKE CONCAT('a', '%')"},
		{"between_function", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id BETWEEN ABS(1) AND 2"},
		{"not_standalone_operator", "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id XOR 1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := &singleDMLTestDriver{countRows: [][]driver.Value{{int64(5)}}}
			opt := protectedInsertSelectOptions(false)
			s, r := newOBReviewSession(t, state, DBTypeOceanBase, opt, tc.sql, insertSelectTables()...)
			if _, err := s.processCommand(context.Background(), r.Type, r.Sql); err != nil {
				t.Fatalf("processCommand: %v", err)
			}
			if r.ErrLevel != 2 {
				t.Fatalf("level=%d err=%s", r.ErrLevel, r.Buf.String())
			}
			if !strings.Contains(r.Buf.String(), "single_dml_insert_select_") {
				t.Fatalf("missing stable single_dml_insert_select marker: %s", r.Buf.String())
			}
			if countCalls(state) != 0 || state.mutations != 0 {
				t.Fatalf("restricted rejection ran count/mutation: count=%d mutations=%d", countCalls(state), state.mutations)
			}
		})
	}
}

func withLeadingUse(t *testing.T, s *session, mutation *Record) *Record {
	t.Helper()
	use := singleDMLGuardRecord(t, "USE test")
	s.recordSets = NewRecordSets()
	s.recordSets.Append(use)
	s.recordSets.Append(mutation)
	return use
}

func TestSingleDMLInsertSelectProtectedCountBoundaries(t *testing.T) {
	const sqlText = "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1"
	cases := []struct {
		name      string
		checkOnly bool
		rows      [][]driver.Value
		queryErr  error
		rowsErr   error
		wantLevel uint8
		wantToken string
	}{
		{name: "valid_1_execute", rows: [][]driver.Value{{int64(1)}}, wantLevel: 0},
		{name: "valid_79999_execute", rows: [][]driver.Value{{int64(79999)}}, wantLevel: 0},
		{name: "valid_7_check_only", checkOnly: true, rows: [][]driver.Value{{int64(7)}}, wantLevel: 0},
		{name: "zero_execute", rows: [][]driver.Value{{int64(0)}}, wantLevel: 2, wantToken: "single_dml_insert_select_row_count_must_be_positive"},
		{name: "zero_check_only", checkOnly: true, rows: [][]driver.Value{{int64(0)}}, wantLevel: 2, wantToken: "single_dml_insert_select_row_count_must_be_positive"},
		{name: "boundary_80000", rows: [][]driver.Value{{int64(80000)}}, wantLevel: 2, wantToken: "single_dml_insert_select_row_count_must_be_below_80000"},
		{name: "over_80001", rows: [][]driver.Value{{int64(80001)}}, wantLevel: 2, wantToken: "single_dml_insert_select_row_count_must_be_below_80000"},
		{name: "negative", rows: [][]driver.Value{{int64(-1)}}, wantLevel: 2, wantToken: "ob_count_failed"},
		{name: "null", rows: [][]driver.Value{{nil}}, wantLevel: 2, wantToken: "ob_count_failed"},
		{name: "query_error", rows: [][]driver.Value{{int64(1)}}, queryErr: driver.ErrBadConn, wantLevel: 2, wantToken: "ob_count_failed"},
		{name: "rows_error", rows: [][]driver.Value{{int64(1)}}, rowsErr: errors.New("rows failed"), wantLevel: 2, wantToken: "ob_count_failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := &singleDMLTestDriver{countRows: tc.rows, countError: tc.queryErr, countRowsError: tc.rowsErr}
			opt := protectedInsertSelectOptions(tc.checkOnly)
			s, r := newOBReviewSession(t, state, DBTypeOceanBase, opt, sqlText, insertSelectTables()...)
			use := withLeadingUse(t, s, r)
			if _, err := s.processCommand(context.Background(), r.Type, r.Sql); err != nil {
				t.Fatalf("processCommand: %v", err)
			}
			if r.ErrLevel != tc.wantLevel {
				t.Fatalf("level=%d want=%d err=%s", r.ErrLevel, tc.wantLevel, r.Buf.String())
			}
			if tc.wantToken != "" && !strings.Contains(r.Buf.String(), tc.wantToken) {
				t.Fatalf("missing token %q: %s", tc.wantToken, r.Buf.String())
			}
			if countCalls(state) != 1 {
				t.Fatalf("protected count calls=%d", countCalls(state))
			}
			before := r.Buf.String()
			s.executeSingleDML(context.Background())
			if use.ErrLevel != 0 || use.Buf.Len() != 0 || r.Buf.String() != before {
				t.Fatalf("audit error repeated or changed: USE=%q INSERT=%q", use.Buf.String(), r.Buf.String())
			}
			if tc.wantLevel == 0 && !tc.checkOnly && (state.mutations != 1 || r.StageStatus != StatusExecOK) {
				t.Fatalf("valid count did not execute once: mutations=%d status=%d", state.mutations, r.StageStatus)
			}
			if tc.wantLevel == 0 && tc.checkOnly {
				if state.mutations != 0 || state.connections != 1 {
					t.Fatalf("check-only executed or opened extra connection: mutations=%d connections=%d", state.mutations, state.connections)
				}
			}
			if tc.wantLevel == 2 && state.mutations != 0 {
				t.Fatalf("rejected count dispatched mutation: %d", state.mutations)
			}
		})
	}
}

func TestSingleDMLInsertSelectFinalGuardRejectsUnsafeRecord(t *testing.T) {
	for _, rows := range []int64{-1, 0, 80000, 80001} {
		state := &singleDMLTestDriver{}
		s, r := newOBReviewSession(t, state, DBTypeOceanBase, protectedInsertSelectOptions(false),
			"INSERT INTO t (a) SELECT x FROM s WHERE id=1", insertSelectTables()...)
		r.AffectedRows = rows
		s.executeSingleDML(context.Background())
		if r.ErrLevel != 2 || r.Stage != StageCheck || state.connections != 0 {
			t.Fatalf("final guard failed for rows=%d: level=%d stage=%d connections=%d", rows, r.ErrLevel, r.Stage, state.connections)
		}
	}
}

func TestSingleDMLInsertSelectMissingProtectedCount(t *testing.T) {
	const sqlText = "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1"
	cases := []struct {
		name string
		opt  *SourceOptions
	}{
		{"no_real_row_count_no_protection", &SourceOptions{SingleDML: true, Execute: true, IgnoreWarnings: true, WaitTimeout: 300}},
		{"real_row_count_without_protection", &SourceOptions{SingleDML: true, Execute: true, IgnoreWarnings: true, WaitTimeout: 300, RealRowCount: true}},
		{"protection_without_real_row_count", &SourceOptions{SingleDML: true, Execute: true, IgnoreWarnings: true, WaitTimeout: 300, OBCountProtection: true}},
		{"check_only_without_protection", &SourceOptions{SingleDML: true, Check: true, IgnoreWarnings: true, WaitTimeout: 300, RealRowCount: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := &singleDMLTestDriver{countRows: [][]driver.Value{{int64(5)}}}
			s, r := newOBReviewSession(t, state, DBTypeOceanBase, tc.opt, sqlText, insertSelectTables()...)
			if _, err := s.processCommand(context.Background(), r.Type, r.Sql); err != nil {
				t.Fatalf("processCommand: %v", err)
			}
			if r.ErrLevel != 2 || !strings.Contains(r.Buf.String(), "single_dml_insert_select_requires_ob_count_protection") {
				t.Fatalf("missing protected count not rejected: level=%d err=%s", r.ErrLevel, r.Buf.String())
			}
			if countCalls(state) != 0 || state.mutations != 0 {
				t.Fatalf("missing protection ran count/mutation: count=%d mutations=%d", countCalls(state), state.mutations)
			}
			s.executeSingleDML(context.Background())
			if state.mutations != 0 {
				t.Fatalf("mutation dispatched without protection: %d", state.mutations)
			}
		})
	}
}

func TestSingleDMLInsertSelectExplicitNullRules(t *testing.T) {
	const sqlText = "INSERT INTO test.t (a) SELECT NULL FROM test.s WHERE s.id = 1"
	state := &singleDMLTestDriver{countRows: [][]driver.Value{{int64(5)}}}
	target := reviewTable("t",
		FieldInfo{Field: "id", Type: "bigint(20)", Null: "NO", Key: "PRI"},
		FieldInfo{Field: "a", Type: "int(11)", Null: "NO"},
	)
	s, r := newOBReviewSession(t, state, DBTypeOceanBase, protectedInsertSelectOptions(false), sqlText, target, reviewSourceTable())
	use := withLeadingUse(t, s, r)
	if _, err := s.processCommand(context.Background(), r.Type, r.Sql); err != nil {
		t.Fatalf("processCommand: %v", err)
	}
	if r.ErrLevel != 2 || !strings.Contains(r.Buf.String(), "cannot be null") {
		t.Fatalf("single-dml insert-select explicit NULL not rejected: level=%d err=%s", r.ErrLevel, r.Buf.String())
	}
	if countCalls(state) != 0 || state.mutations != 0 {
		t.Fatalf("NULL rejection ran count/mutation: count=%d mutations=%d", countCalls(state), state.mutations)
	}
	before := r.Buf.String()
	s.executeSingleDML(context.Background())
	if state.mutations != 0 || countCalls(state) != 0 || use.ErrLevel != 0 || use.Buf.Len() != 0 || r.Buf.String() != before {
		t.Fatalf("expected only the NULL rejection: USE=%q INSERT=%q calls=%+v", use.Buf.String(), r.Buf.String(), state.calls)
	}

	for _, tc := range []struct {
		name  string
		field FieldInfo
		sql   string
	}{
		{"string_null", FieldInfo{Field: "a", Type: "varchar(16)", Null: "NO"}, "INSERT INTO test.t (a) SELECT 'NULL' FROM test.s WHERE s.id = 1"},
		{"nullable", FieldInfo{Field: "a", Type: "int(11)", Null: "YES"}, sqlText},
		{"auto_increment", FieldInfo{Field: "a", Type: "bigint(20)", Null: "NO", Extra: "auto_increment"}, sqlText},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := &singleDMLTestDriver{countRows: [][]driver.Value{{int64(5)}}}
			target := reviewTable("t",
				FieldInfo{Field: "id", Type: "bigint(20)", Null: "NO", Key: "PRI"},
				tc.field,
			)
			s, r := newOBReviewSession(t, state, DBTypeOceanBase, protectedInsertSelectOptions(false), tc.sql, target, reviewSourceTable())
			if _, err := s.processCommand(context.Background(), r.Type, r.Sql); err != nil {
				t.Fatalf("processCommand: %v", err)
			}
			if r.ErrLevel != 0 || r.AffectedRows != 5 || countCalls(state) != 1 {
				t.Fatalf("level=%d rows=%d count=%d err=%s", r.ErrLevel, r.AffectedRows, countCalls(state), r.Buf.String())
			}
		})
	}
}

func TestSingleDMLInsertSelectMultipleStatementsRejected(t *testing.T) {
	state := &singleDMLTestDriver{countRows: [][]driver.Value{{int64(5)}}}
	opt := protectedInsertSelectOptions(false)
	sqlText := "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1"
	s, r := newOBReviewSession(t, state, DBTypeOceanBase, opt, sqlText, insertSelectTables()...)
	second := *r
	second.Buf = new(bytes.Buffer)
	second.Sql = "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 2"
	node, err := parser.New().ParseOneStmt(second.Sql, "utf8mb4", "utf8mb4_bin")
	if err != nil {
		t.Fatal(err)
	}
	second.Type = node
	s.recordSets.Append(&second)
	s.executeSingleDML(context.Background())
	if r.ErrLevel != 2 && second.ErrLevel != 2 {
		t.Fatalf("multiple mutations not rejected: first=%d second=%d", r.ErrLevel, second.ErrLevel)
	}
	if state.mutations != 0 || countCalls(state) != 0 {
		t.Fatalf("multiple mutations ran count/mutation: count=%d mutations=%d", countCalls(state), state.mutations)
	}
}

func TestSingleDMLInsertSelectRewriteFailureRejected(t *testing.T) {
	state := &singleDMLTestDriver{countRows: [][]driver.Value{{int64(5)}}}
	opt := protectedInsertSelectOptions(false)
	target := reviewTable("t", FieldInfo{Field: "id", Type: "bigint(20)", Null: "NO", Key: "PRI"}, FieldInfo{Field: "a", Type: "int(11)", Null: "YES"})
	source := reviewSourceTable()
	source.IsNew = true
	sqlText := "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1"
	s, r := newOBReviewSession(t, state, DBTypeOceanBase, opt, sqlText, target, source)
	if _, err := s.processCommand(context.Background(), r.Type, r.Sql); err != nil {
		t.Fatalf("processCommand: %v", err)
	}
	if r.ErrLevel != 2 || !strings.Contains(r.Buf.String(), "single_dml_insert_select_rewrite_failed") {
		t.Fatalf("unreliable rewrite not rejected: level=%d err=%s", r.ErrLevel, r.Buf.String())
	}
	if countCalls(state) != 0 || state.mutations != 0 {
		t.Fatalf("rewrite failure ran count/mutation: count=%d mutations=%d", countCalls(state), state.mutations)
	}
}

func TestSingleDMLInsertSelectExecutionOnceStrongConnection(t *testing.T) {
	state := &singleDMLTestDriver{countRows: [][]driver.Value{{int64(7)}}}
	opt := protectedInsertSelectOptions(false)
	sqlText := "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id BETWEEN 1 AND 10"
	s, r := newOBReviewSession(t, state, DBTypeOceanBase, opt, sqlText, insertSelectTables()...)
	if _, err := s.processCommand(context.Background(), r.Type, r.Sql); err != nil {
		t.Fatalf("processCommand: %v", err)
	}
	if r.ErrLevel != 0 || r.AffectedRows != 7 || countCalls(state) != 1 {
		t.Fatalf("pre-exec audit: level=%d rows=%d count=%d err=%s", r.ErrLevel, r.AffectedRows, countCalls(state), r.Buf.String())
	}
	s.executeSingleDML(context.Background())
	if r.Stage != StageExec || r.StageStatus != StatusExecOK || r.ErrLevel != 0 {
		t.Fatalf("execution failed: stage=%d status=%d level=%d err=%s", r.Stage, r.StageStatus, r.ErrLevel, r.Buf.String())
	}
	if state.mutations != 1 || state.connections != 2 || countCalls(state) != 1 {
		t.Fatalf("mutations=%d connections=%d countCalls=%d", state.mutations, state.connections, countCalls(state))
	}
	mutationConn := int64(r.ThreadId)
	var mutationSQL []string
	var sawStrong, sawWeakOrRouteOnMutation bool
	for _, call := range state.calls {
		lower := strings.ToLower(call.sql)
		if call.connection == mutationConn {
			if call.sql == "set session ob_read_consistency='STRONG';" {
				sawStrong = true
			}
			if strings.Contains(lower, "'weak'") || strings.Contains(lower, "@proxy_route_policy") {
				sawWeakOrRouteOnMutation = true
			}
			if strings.HasPrefix(lower, "insert ") {
				mutationSQL = append(mutationSQL, call.sql)
			}
		}
	}
	if !sawStrong || sawWeakOrRouteOnMutation {
		t.Fatalf("mutation connection isolation broken: strong=%v weak/route=%v", sawStrong, sawWeakOrRouteOnMutation)
	}
	if len(mutationSQL) != 1 || mutationSQL[0] != sqlText {
		t.Fatalf("original SQL must execute once unchanged: %q", mutationSQL)
	}
}
