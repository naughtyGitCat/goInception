package session

import (
	"context"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"

	mysqlDriver "github.com/go-sql-driver/mysql"
)

type singleRowsError struct{ err error }

func (r singleRowsError) LastInsertId() (int64, error) { return 0, nil }
func (r singleRowsError) RowsAffected() (int64, error) { return 0, r.err }

func targetMySQLError(number uint16, state string) *mysqlDriver.MySQLError {
	err := &mysqlDriver.MySQLError{Number: number, Message: "target rejected the statement"}
	copy(err.SQLState[:], state)
	return err
}

func TestSingleDMLTargetError(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status string
	}{
		{"not_null", targetMySQLError(1048, "23000"), "Execute failed [mysql:1048:23000]"},
		{"duplicate", targetMySQLError(1062, "23000"), "Execute failed [mysql:1062:23000]"},
		{"server_timeout", targetMySQLError(4012, "HY000"), "Execute failed [mysql:4012:HY000]"},
		{"message_only", errors.New("Execute failed [mysql:1048:23000]"), "Execute failed"},
		{"missing_state", targetMySQLError(1048, ""), "Execute failed"},
		{"bad_state", targetMySQLError(1048, "2300a"), "Execute failed"},
		{"bad_errno", targetMySQLError(0, "23000"), "Execute failed"},
		{"disconnect", driver.ErrBadConn, "Execute failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &singleDMLTestDriver{mutationError: tc.err}
			s, r := newSingleDMLTestSession(t, d)
			withLeadingUse(t, s, r)
			r.AffectedRows = 54321
			r.appendWarningMessage("prior audit warning")
			s.executeCommit(context.Background())
			if d.mutations != 1 || d.connections != 1 {
				t.Fatal("unexpected dispatch count")
			}
			assertSingleFailure(t, s, tc.status, tc.err)
		})
	}
}

func TestSingleDMLTagDoesNotApplyToOrdinaryExecution(t *testing.T) {
	err := targetMySQLError(1048, "23000")
	s, r := newSingleDMLTestSession(t, &singleDMLTestDriver{mutationError: err})
	s.opt.SingleDML = false
	s.stage, r.Stage = StageExec, StageExec
	s.executeRemoteStatement(r, false)
	if r.List()[3] != "Execute failed" || !strings.Contains(r.Buf.String(), err.Message) || strings.Contains(r.Buf.String(), "1048") {
		t.Fatalf("unexpected legacy result: %s %s", r.List()[3], r.Buf)
	}
}

func TestSingleDMLRowsAffectedErrorIsNotTargetRejection(t *testing.T) {
	err := targetMySQLError(1048, "23000")
	d := &singleDMLTestDriver{rowsError: err}
	s, r := newSingleDMLTestSession(t, d)
	withLeadingUse(t, s, r)
	r.appendWarningMessage("prior audit warning")
	s.executeCommit(context.Background())
	if d.mutations != 1 || r.ExecComplete {
		t.Fatal("unconfirmed result must not be replayed or counted as successful")
	}
	assertSingleFailure(t, s, "Execute failed", err)
}

func TestSingleDDLTargetError(t *testing.T) {
	err := targetMySQLError(1235, "0A000")
	for name, d := range map[string]*singleDDLDriver{
		"target": {ddlError: err}, "setup": {setupError: err}, "rows_affected": {rowsError: err},
		"cancelled": {ddlError: err, cancelAt: "ddl"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			d.cancel = cancel
			s, r := newSingleDDLSession(t, d)
			r.AffectedRows = 98765
			s.executeCommit(ctx)
			if name == "setup" {
				s.recordSets.Rows()
				if d.ddls != 0 || s.recordSets.rc.data[0][2].GetInt64() != 2 || s.recordSets.rc.data[1][1].GetString() != "CHECKED" {
					t.Fatal("setup error must be checked, not a target rejection")
				}
				return
			}
			if d.ddls != 1 || d.opened != 1 {
				t.Fatal("unexpected dispatch count")
			}
			status := "Execute failed"
			if name == "target" {
				status = "Execute failed [mysql:1235:0A000]"
			}
			assertSingleFailure(t, s, status, err)
		})
	}
}

func assertSingleFailure(t *testing.T, s *session, status string, err error) {
	t.Helper()
	r := s.recordSets.All()[1]
	if r.StageStatus != StatusExecFail || r.List()[3] != status {
		t.Fatal("unexpected execution status")
	}
	s.recordSets.Rows()
	rows := s.recordSets.rc.data
	if len(rows) != 2 || len(rows[1]) != 13 || rows[0][3].GetString() != "Execute Successfully" {
		t.Fatal("invalid single-step result")
	}
	row := rows[1]
	if row[1].GetString() != "EXECUTED" || row[2].GetInt64() != 2 || row[3].GetString() != status || row[6].GetInt64() != 0 {
		t.Fatalf("invalid failure row: %v", row)
	}
	if status != "Execute failed" && !strings.Contains(row[4].GetString(), err.Error()) {
		t.Fatal("driver details lost")
	}
	if s.opt.SingleDML && !strings.Contains(row[4].GetString(), "prior audit warning") {
		t.Fatal("prior warning lost")
	}
}
