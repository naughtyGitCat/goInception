package session

import (
	"bytes"
	"context"
	"fmt"

	mysqlDriver "github.com/go-sql-driver/mysql"
)

// Only the target ExecContext can supply this tag. A server error (e.g. a
// timeout) is not by itself proof that the statement had no effect.
func singleExecErrorStatus(ctx context.Context, err error) string {
	myErr, ok := err.(*mysqlDriver.MySQLError)
	if !ok || myErr.Number == 0 || ctx.Err() != nil {
		return ""
	}
	for _, c := range myErr.SQLState {
		if (c < '0' || c > '9') && (c < 'A' || c > 'Z') {
			return ""
		}
	}
	return fmt.Sprintf("%s [mysql:%d:%s]", StatusList[StatusExecFail], myErr.Number, myErr.SQLState[:])
}

func (s *session) failSingleExecution(err error) {
	r := s.myRecord
	r.StageStatus = StatusExecFail
	r.AffectedRows = 0 // The CHECK estimate is not an execution result.
	if r.Buf == nil {
		r.Buf = new(bytes.Buffer)
	}
	s.appendErrorMsg(err.Error())
}
