package session

import (
	"fmt"
	"strings"

	"github.com/hanchuanchuan/goInception/ast"
	"github.com/hanchuanchuan/goInception/mysql"
	"github.com/hanchuanchuan/goInception/parser"
	"github.com/hanchuanchuan/goInception/parser/opcode"
)

func singleDMLInsertSelectError(token string) error {
	return fmt.Errorf("single_dml_insert_select_%s", token)
}

func (s *session) validateSingleDMLInsertSelect(n *ast.InsertStmt) error {
	if !s.protectedOBCount() {
		return singleDMLInsertSelectError("requires_ob_count_protection")
	}
	if s.dbName == "" {
		return singleDMLInsertSelectError("database_required")
	}
	if n.IsReplace || n.IgnoreErr || len(n.Setlist) != 0 || len(n.OnDuplicate) != 0 ||
		len(n.TableHints) != 0 || len(n.PartitionNames) != 0 || n.Priority != mysql.NoPriority {
		return singleDMLInsertSelectError("unsupported_statement")
	}
	if len(n.Columns) == 0 {
		return singleDMLInsertSelectError("requires_explicit_columns")
	}
	target, err := s.singleDMLInsertSelectTable(n.Table)
	if err != nil {
		return err
	}
	for _, c := range n.Columns {
		if !target.validColumn(c) {
			return singleDMLInsertSelectError("target_column_unsupported")
		}
	}
	sel, ok := n.Select.(*ast.SelectStmt)
	if !ok {
		return singleDMLInsertSelectError("requires_simple_select")
	}
	if sel.With != nil || sel.IsInBraces || sel.WithBeforeBraces || sel.AfterSetOperator != nil ||
		sel.Kind != ast.SelectStmtKindSelect || sel.Distinct ||
		sel.GroupBy != nil || sel.Having != nil || len(sel.WindowSpecs) != 0 ||
		sel.OrderBy != nil || sel.Limit != nil || sel.LockInfo != nil ||
		len(sel.TableHints) != 0 || len(sel.IntoLists) != 0 {
		return singleDMLInsertSelectError("select_clause_not_supported")
	}
	if opts := sel.SelectStmtOpts; opts.SQLBigResult || opts.SQLBufferResult || opts.SQLSmallResult ||
		opts.CalcFoundRows || opts.StraightJoin || opts.Priority != mysql.NoPriority {
		return singleDMLInsertSelectError("select_options_not_supported")
	}
	source, err := s.singleDMLInsertSelectTable(sel.From)
	if err != nil {
		return err
	}
	if sel.Where == nil {
		return singleDMLInsertSelectError("where_required")
	}
	if len(sel.Fields.Fields) == 0 {
		return singleDMLInsertSelectError("select_fields_required")
	}
	if len(sel.Fields.Fields) != len(n.Columns) {
		return singleDMLInsertSelectError("select_projection_count_mismatch")
	}
	for _, field := range sel.Fields.Fields {
		if field.WildCard != nil || field.AsName.O != "" || field.Auxiliary || !source.validProjection(field.Expr) {
			return singleDMLInsertSelectError("select_field_not_supported")
		}
	}
	if sel.Where.GetFlag()&ast.FlagHasReference == 0 || !source.validPredicate(sel.Where) {
		return singleDMLInsertSelectError("where_not_supported")
	}
	return nil
}

type insertSelectTable struct {
	dbName string
	name   string
}

func (s *session) singleDMLInsertSelectTable(refs *ast.TableRefsClause) (*insertSelectTable, error) {
	if refs == nil || refs.TableRefs == nil {
		return nil, singleDMLInsertSelectError("table_required")
	}
	join := refs.TableRefs
	if join.Right != nil || join.On != nil || len(join.Using) != 0 || join.NaturalJoin ||
		join.StraightJoin || join.ExplicitParens || join.Tp != 0 {
		return nil, singleDMLInsertSelectError("join_not_supported")
	}
	ts, ok := join.Left.(*ast.TableSource)
	if !ok {
		return nil, singleDMLInsertSelectError("table_source_not_supported")
	}
	if ts.AsName.O != "" || len(ts.ColNameList) != 0 {
		return nil, singleDMLInsertSelectError("table_alias_not_supported")
	}
	tn, ok := ts.Source.(*ast.TableName)
	if !ok || tn.Name.O == "" {
		return nil, singleDMLInsertSelectError("table_source_not_supported")
	}
	if tn.Schema.O != "" && tn.Schema.O != s.dbName {
		return nil, singleDMLInsertSelectError("schema_must_match_current_database")
	}
	if len(tn.IndexHints) != 0 || len(tn.PartitionNames) != 0 || tn.TableSample != nil || tn.AsOf != nil {
		return nil, singleDMLInsertSelectError("table_options_not_supported")
	}
	return &insertSelectTable{dbName: s.dbName, name: tn.Name.O}, nil
}

func (t *insertSelectTable) validColumn(col *ast.ColumnName) bool {
	if col == nil || col.Name.O == "" {
		return false
	}
	if col.Schema.O != "" && (col.Schema.O != t.dbName || col.Table.O == "") {
		return false
	}
	return col.Table.O == "" || strings.EqualFold(col.Table.O, t.name)
}

func unwrapSingleDMLParentheses(expr ast.ExprNode) ast.ExprNode {
	for {
		p, ok := expr.(*ast.ParenthesesExpr)
		if !ok {
			return expr
		}
		expr = p.Expr
	}
}

func (t *insertSelectTable) validProjection(expr ast.ExprNode) bool {
	switch e := unwrapSingleDMLParentheses(expr).(type) {
	case *ast.ColumnNameExpr:
		return t.validColumn(e.Name)
	case *ast.ValueExpr:
		return true
	case *ast.UnaryOperationExpr:
		_, literal := unwrapSingleDMLParentheses(e.V).(*ast.ValueExpr)
		return literal && (e.Op == opcode.Plus || e.Op == opcode.Minus)
	default:
		return false
	}
}

func (t *insertSelectTable) validValue(expr ast.ExprNode, allowColumn bool) bool {
	switch e := unwrapSingleDMLParentheses(expr).(type) {
	case *ast.ColumnNameExpr:
		return allowColumn && t.validColumn(e.Name)
	case *ast.ValueExpr:
		return true
	case *ast.UnaryOperationExpr:
		return (e.Op == opcode.Plus || e.Op == opcode.Minus) && t.validValue(e.V, allowColumn)
	case *ast.BinaryOperationExpr:
		switch e.Op {
		case opcode.Plus, opcode.Minus, opcode.Mul, opcode.Div:
			return t.validValue(e.L, allowColumn) && t.validValue(e.R, allowColumn)
		}
	}
	return false
}

func (t *insertSelectTable) validPredicate(expr ast.ExprNode) bool {
	expr = unwrapSingleDMLParentheses(expr)
	switch e := expr.(type) {
	case *ast.BinaryOperationExpr:
		switch e.Op {
		case opcode.LogicAnd, opcode.LogicOr:
			return t.validPredicate(e.L) && t.validPredicate(e.R)
		case opcode.EQ, opcode.NE, opcode.LT, opcode.LE, opcode.GT, opcode.GE:
			return t.validValue(e.L, true) && t.validValue(e.R, true)
		default:
			return false
		}
	case *ast.UnaryOperationExpr:
		if e.Op == opcode.Not {
			return t.validPredicate(e.V)
		}
	case *ast.IsNullExpr:
		return t.validValue(e.Expr, true)
	case *ast.PatternInExpr:
		if e.Sel != nil || len(e.List) == 0 || !t.validValue(e.Expr, true) {
			return false
		}
		for _, item := range e.List {
			if !t.validValue(item, false) {
				return false
			}
		}
		return true
	case *ast.PatternLikeExpr:
		return t.validValue(e.Expr, true) && t.validValue(e.Pattern, true)
	case *ast.BetweenExpr:
		return t.validValue(e.Expr, true) && t.validValue(e.Left, true) && t.validValue(e.Right, true)
	}
	return t.validValue(expr, true)
}

func (s *session) getProtectedOBInsertSelectRowCount() {
	source, ok := parser.InsertSelectSource(s.myRecord.Sql, s.sessionVars.SQLMode)
	if !ok {
		s.appendErrorMsg("single_dml_insert_select_rewrite_failed: expected one uncommented source")
		return
	}
	query := "SELECT COUNT(*) " + source
	count, err := s.readProtectedOBCount(query)
	if err != nil {
		s.appendErrorMsg("ob_count_failed: " + err.Error())
		return
	}
	s.myRecord.AffectedRows = count
	if err := validateInsertSelectCount(count); err != nil {
		s.appendErrorMsg(err.Error())
	}
}

func validateInsertSelectCount(count int64) error {
	if count <= 0 {
		return singleDMLInsertSelectError("row_count_must_be_positive")
	}
	if count >= singleDMLMaxRows {
		return fmt.Errorf("single_dml_insert_select_row_count_must_be_below_%d", singleDMLMaxRows)
	}
	return nil
}
