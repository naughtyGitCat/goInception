package session

import (
	"bytes"
	"context"
	"database/sql/driver"
	"strings"
	"testing"

	"github.com/hanchuanchuan/goInception/parser"
)

// newOBReviewSession builds an offline session around the existing fake driver.
// All metadata is pre-populated so audit checks never open a metadata connection.
func newOBReviewSession(t *testing.T, state *singleDMLTestDriver, dbType int, opt *SourceOptions, sqlText string, tables ...*TableInfo) (*session, *Record) {
	t.Helper()
	s, _ := newSingleDMLTestSession(t, state)
	s.dbType = dbType
	s.dbName = "test"
	s.stage = StageCheck
	s.opt = opt
	s.dbCacheList = map[string]*DBInfo{"test": {Name: "test"}}
	s.tableCacheList = make(map[string]*TableInfo)
	for _, tb := range tables {
		if tb == nil {
			continue
		}
		s.tableCacheList[strings.ToLower(tb.Schema+"."+tb.Name)] = tb
	}
	s.recordSets = NewRecordSets()
	node, err := parser.New().ParseOneStmt(sqlText, "utf8mb4", "utf8mb4_bin")
	if err != nil {
		t.Fatalf("parse %q: %v", sqlText, err)
	}
	r := &Record{Sql: sqlText, Type: node, Stage: StageCheck, Buf: new(bytes.Buffer)}
	s.myRecord = r
	s.recordSets.Append(r)
	s.obCountContext = context.Background()
	return s, r
}

func reviewTable(name string, fields ...FieldInfo) *TableInfo {
	return &TableInfo{Schema: "test", Name: name, Fields: fields}
}

func reviewSourceTable() *TableInfo {
	return reviewTable("s",
		FieldInfo{Field: "id", Type: "bigint(20)", Null: "NO", Key: "PRI"},
		FieldInfo{Field: "x", Type: "varchar(64)", Null: "YES"},
	)
}

func strPtr(v string) *string { return &v }

func countCalls(state *singleDMLTestDriver) int {
	n := 0
	for _, call := range state.calls {
		if strings.Contains(strings.ToLower(call.sql), "count(") {
			n++
		}
	}
	return n
}

func TestOceanBaseCheckInsertSelectWithoutColumnMapping(t *testing.T) {
	const sqlText = "INSERT INTO t SELECT id, NULL FROM s WHERE id = 1"
	for _, tc := range []struct {
		name        string
		checkFields bool
		wantLevel   uint8
	}{
		{"disabled", false, 0},
		{"warning", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := &singleDMLTestDriver{countRows: [][]driver.Value{{int64(1)}}}
			target := reviewTable("t", FieldInfo{Field: "id", Null: "NO"}, FieldInfo{Field: "b", Null: "NO"})
			opt := &SourceOptions{Check: true, IgnoreWarnings: true, RealRowCount: true}
			s, r := newOBReviewSession(t, state, DBTypeOceanBase, opt, sqlText, target, reviewSourceTable())
			s.inc.CheckInsertField = tc.checkFields
			if _, err := s.processCommand(context.Background(), r.Type, r.Sql); err != nil {
				t.Fatal(err)
			}
			if r.ErrLevel != tc.wantLevel || strings.Contains(r.Buf.String(), "cannot be null") || state.mutations != 0 {
				t.Fatalf("level=%d mutations=%d err=%s", r.ErrLevel, state.mutations, r.Buf.String())
			}
		})
	}
}

func TestOceanBaseCheckInsertSelectExplicitNull(t *testing.T) {
	cases := []struct {
		name      string
		dbType    int
		fields    []FieldInfo
		sql       string
		wantLevel uint8
		wantMsg   string
	}{
		{
			name:      "reject_signed_null",
			dbType:    DBTypeOceanBase,
			fields:    []FieldInfo{{Field: "a", Type: "int(11)", Null: "NO"}},
			sql:       "INSERT INTO test.t (a) SELECT +NULL FROM test.s WHERE s.id = 1",
			wantLevel: 2,
			wantMsg:   "cannot be null",
		},
		{
			name:      "reject_null_with_source_alias",
			dbType:    DBTypeOceanBase,
			fields:    []FieldInfo{{Field: "a", Type: "int(11)", Null: "NO"}},
			sql:       "INSERT INTO test.t (a) SELECT NULL FROM test.s AS src WHERE src.id = 1",
			wantLevel: 2,
			wantMsg:   "cannot be null",
		},
		{
			name:      "reject_second_position",
			dbType:    DBTypeOceanBase,
			fields:    []FieldInfo{{Field: "a", Type: "int(11)", Null: "YES"}, {Field: "b", Type: "varchar(64)", Null: "NO"}},
			sql:       "INSERT INTO test.t (a, b) SELECT s.id, NULL FROM test.s WHERE s.id = 1",
			wantLevel: 2,
			wantMsg:   "cannot be null",
		},
		{
			name:      "reject_first_position",
			dbType:    DBTypeOceanBase,
			fields:    []FieldInfo{{Field: "a", Type: "int(11)", Null: "NO"}, {Field: "b", Type: "varchar(64)", Null: "YES"}},
			sql:       "INSERT INTO test.t (a, b) SELECT NULL, s.x FROM test.s WHERE s.id = 1",
			wantLevel: 2,
			wantMsg:   "cannot be null",
		},
		{
			name:      "reject_parenthesized_null",
			dbType:    DBTypeOceanBase,
			fields:    []FieldInfo{{Field: "a", Type: "int(11)", Null: "NO"}},
			sql:       "INSERT INTO test.t (a) SELECT (NULL) FROM test.s WHERE s.id = 1",
			wantLevel: 2,
			wantMsg:   "cannot be null",
		},
		{
			name:      "reject_primary_key_without_explicit_not_null",
			dbType:    DBTypeOceanBase,
			fields:    []FieldInfo{{Field: "a", Type: "int(11)", Key: "PRI"}},
			sql:       "INSERT INTO test.t (a) SELECT NULL FROM test.s WHERE s.id = 1",
			wantLevel: 2,
			wantMsg:   "cannot be null",
		},
		{
			name:      "allow_nullable_target",
			dbType:    DBTypeOceanBase,
			fields:    []FieldInfo{{Field: "a", Type: "int(11)", Null: "YES"}},
			sql:       "INSERT INTO test.t (a) SELECT NULL FROM test.s WHERE s.id = 1",
			wantLevel: 0,
		},
		{
			name:      "allow_string_null",
			dbType:    DBTypeOceanBase,
			fields:    []FieldInfo{{Field: "a", Type: "varchar(64)", Null: "NO"}},
			sql:       "INSERT INTO test.t (a) SELECT 'NULL' FROM test.s WHERE s.id = 1",
			wantLevel: 0,
		},
		{
			name:      "allow_source_column_even_if_nullable",
			dbType:    DBTypeOceanBase,
			fields:    []FieldInfo{{Field: "a", Type: "varchar(64)", Null: "NO"}},
			sql:       "INSERT INTO test.t (a) SELECT s.x FROM test.s WHERE s.id = 1",
			wantLevel: 0,
		},
		{
			name:      "allow_auto_increment",
			dbType:    DBTypeOceanBase,
			fields:    []FieldInfo{{Field: "a", Type: "bigint(20)", Null: "NO", Extra: "auto_increment"}},
			sql:       "INSERT INTO test.t (a) SELECT NULL FROM test.s WHERE s.id = 1",
			wantLevel: 0,
		},
		{
			name:      "allow_generated_column",
			dbType:    DBTypeOceanBase,
			fields:    []FieldInfo{{Field: "a", Type: "int(11)", Null: "NO", Extra: "VIRTUAL GENERATED"}},
			sql:       "INSERT INTO test.t (a) SELECT NULL FROM test.s WHERE s.id = 1",
			wantLevel: 0,
		},
		{
			name:      "reject_default_generated_not_null",
			dbType:    DBTypeOceanBase,
			fields:    []FieldInfo{{Field: "a", Type: "varchar(64)", Null: "NO", Extra: "DEFAULT_GENERATED"}},
			sql:       "INSERT INTO test.t (a) SELECT NULL FROM test.s WHERE s.id = 1",
			wantLevel: 2,
			wantMsg:   "cannot be null",
		},
		{
			name:      "allow_timestamp_default_current_timestamp",
			dbType:    DBTypeOceanBase,
			fields:    []FieldInfo{{Field: "a", Type: "timestamp", Null: "NO", Default: strPtr("CURRENT_TIMESTAMP")}},
			sql:       "INSERT INTO test.t (a) SELECT NULL FROM test.s WHERE s.id = 1",
			wantLevel: 0,
		},
		{
			name:      "allow_insert_ignore",
			dbType:    DBTypeOceanBase,
			fields:    []FieldInfo{{Field: "a", Type: "int(11)", Null: "NO"}},
			sql:       "INSERT IGNORE INTO test.t (a) SELECT NULL FROM test.s WHERE s.id = 1",
			wantLevel: 0,
		},
		{
			name:      "mysql_unchanged",
			dbType:    DBTypeMysql,
			fields:    []FieldInfo{{Field: "a", Type: "int(11)", Null: "NO"}},
			sql:       "INSERT INTO test.t (a) SELECT NULL FROM test.s WHERE s.id = 1",
			wantLevel: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := &singleDMLTestDriver{countRows: [][]driver.Value{{int64(1)}}}
			opt := &SourceOptions{Check: true, IgnoreWarnings: true, RealRowCount: true}
			target := reviewTable("t", tc.fields...)
			s, r := newOBReviewSession(t, state, tc.dbType, opt, tc.sql, target, reviewSourceTable())
			if _, err := s.processCommand(context.Background(), r.Type, r.Sql); err != nil {
				t.Fatalf("processCommand: %v", err)
			}
			if r.ErrLevel != tc.wantLevel {
				t.Fatalf("level=%d want=%d err=%s", r.ErrLevel, tc.wantLevel, r.Buf.String())
			}
			if tc.wantMsg != "" && !strings.Contains(r.Buf.String(), tc.wantMsg) {
				t.Fatalf("missing message %q: %s", tc.wantMsg, r.Buf.String())
			}
			if tc.wantLevel == 2 {
				if got := countCalls(state); got != 0 {
					t.Fatalf("semantic rejection must not run row count: %d", got)
				}
			} else if countCalls(state) == 0 {
				t.Fatal("allowed insert-select must still be audited")
			}
		})
	}
}

func TestOceanBaseCheckUpdateExplicitNull(t *testing.T) {
	cases := []struct {
		name      string
		dbType    int
		sql       string
		wantLevel uint8
		wantMsg   string
	}{
		{
			name:      "reject_signed_null",
			dbType:    DBTypeOceanBase,
			sql:       "UPDATE test.t SET b = -(+NULL) WHERE id = 1",
			wantLevel: 2,
			wantMsg:   "cannot be null",
		},
		{
			name:      "reject_not_null",
			dbType:    DBTypeOceanBase,
			sql:       "UPDATE test.t SET b = NULL WHERE id = 1",
			wantLevel: 2,
			wantMsg:   "cannot be null",
		},
		{
			name:      "reject_parenthesized_null",
			dbType:    DBTypeOceanBase,
			sql:       "UPDATE test.t SET b = (NULL) WHERE id = 1",
			wantLevel: 2,
			wantMsg:   "cannot be null",
		},
		{
			name:      "reject_case_insensitive_column",
			dbType:    DBTypeOceanBase,
			sql:       "UPDATE test.t SET B = NULL WHERE id = 1",
			wantLevel: 2,
			wantMsg:   "cannot be null",
		},
		{
			name:      "reject_primary_key",
			dbType:    DBTypeOceanBase,
			sql:       "UPDATE test.t SET id = NULL WHERE id = 1",
			wantLevel: 2,
			wantMsg:   "cannot be null",
		},
		{
			name:      "allow_nullable",
			dbType:    DBTypeOceanBase,
			sql:       "UPDATE test.t SET a = NULL WHERE id = 1",
			wantLevel: 0,
		},
		{
			name:      "allow_string_null",
			dbType:    DBTypeOceanBase,
			sql:       "UPDATE test.t SET b = 'NULL' WHERE id = 1",
			wantLevel: 0,
		},
		{
			name:      "allow_auto_increment",
			dbType:    DBTypeOceanBase,
			sql:       "UPDATE test.t SET c = NULL WHERE id = 1",
			wantLevel: 0,
		},
		{
			name:      "allow_timestamp_default",
			dbType:    DBTypeOceanBase,
			sql:       "UPDATE test.t SET ts = NULL WHERE id = 1",
			wantLevel: 0,
		},
		{
			name:      "allow_update_ignore",
			dbType:    DBTypeOceanBase,
			sql:       "UPDATE IGNORE test.t SET b = NULL WHERE id = 1",
			wantLevel: 0,
		},
		{
			name:      "mysql_unchanged",
			dbType:    DBTypeMysql,
			sql:       "UPDATE test.t SET b = NULL WHERE id = 1",
			wantLevel: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := &singleDMLTestDriver{countRows: [][]driver.Value{{int64(1)}}}
			opt := &SourceOptions{Check: true, IgnoreWarnings: true, RealRowCount: true}
			table := reviewTable("t",
				FieldInfo{Field: "id", Type: "bigint(20)", Null: "NO", Key: "PRI"},
				FieldInfo{Field: "a", Type: "int(11)", Null: "YES"},
				FieldInfo{Field: "b", Type: "varchar(64)", Null: "NO"},
				FieldInfo{Field: "c", Type: "bigint(20)", Null: "NO", Extra: "auto_increment"},
				FieldInfo{Field: "ts", Type: "timestamp", Null: "NO", Default: strPtr("CURRENT_TIMESTAMP")},
			)
			s, r := newOBReviewSession(t, state, tc.dbType, opt, tc.sql, table, reviewSourceTable())
			if _, err := s.processCommand(context.Background(), r.Type, r.Sql); err != nil {
				t.Fatalf("processCommand: %v", err)
			}
			if r.ErrLevel != tc.wantLevel {
				t.Fatalf("level=%d want=%d err=%s", r.ErrLevel, tc.wantLevel, r.Buf.String())
			}
			if tc.wantMsg != "" && !strings.Contains(r.Buf.String(), tc.wantMsg) {
				t.Fatalf("missing message %q: %s", tc.wantMsg, r.Buf.String())
			}
			if tc.wantLevel == 2 {
				if got := countCalls(state); got != 0 {
					t.Fatalf("semantic rejection must not run row count: %d", got)
				}
			} else if countCalls(state) == 0 {
				t.Fatal("allowed update must still be audited")
			}
		})
	}
}

func TestOceanBaseSingleDMLUpdateExplicitNull(t *testing.T) {
	state := &singleDMLTestDriver{countRows: [][]driver.Value{{int64(1)}}}
	opt := &SourceOptions{SingleDML: true, Execute: true, IgnoreWarnings: true, WaitTimeout: 300, RealRowCount: true, OBCountProtection: true}
	table := reviewTable("t",
		FieldInfo{Field: "id", Type: "bigint(20)", Null: "NO", Key: "PRI"},
		FieldInfo{Field: "b", Type: "varchar(64)", Null: "NO"},
	)
	sqlText := "UPDATE test.t SET b = NULL WHERE id = 1"
	s, r := newOBReviewSession(t, state, DBTypeOceanBase, opt, sqlText, table)
	if _, err := s.processCommand(context.Background(), r.Type, r.Sql); err != nil {
		t.Fatalf("processCommand: %v", err)
	}
	if r.ErrLevel != 2 || !strings.Contains(r.Buf.String(), "cannot be null") {
		t.Fatalf("single-dml explicit NULL not rejected: level=%d err=%s", r.ErrLevel, r.Buf.String())
	}
	if got := countCalls(state); got != 0 {
		t.Fatalf("single-dml NULL rejection must not run count: %d", got)
	}
	s.executeSingleDML(context.Background())
	if state.mutations != 0 {
		t.Fatalf("mutation dispatched after NULL rejection: %d", state.mutations)
	}
}
