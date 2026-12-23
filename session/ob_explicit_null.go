package session

import (
	"strings"

	"github.com/hanchuanchuan/goInception/ast"
	"github.com/hanchuanchuan/goInception/mysql"
	"github.com/hanchuanchuan/goInception/parser/opcode"
)

func isExplicitNullLiteral(expr ast.ExprNode) bool {
	for {
		expr = unwrapSingleDMLParentheses(expr)
		switch e := expr.(type) {
		case *ast.UnaryOperationExpr:
			if e.Op != opcode.Plus && e.Op != opcode.Minus {
				return false
			}
			expr = e.V
		case *ast.ValueExpr:
			return e.Type.Tp == mysql.TypeNull
		default:
			return false
		}
	}
}

// A default value does not replace an explicit NULL. Generated values and
// legacy TIMESTAMP initialization can have different assignment semantics.
func fieldRejectsExplicitNull(field FieldInfo) bool {
	if field.Null != "NO" && !strings.EqualFold(field.Key, "PRI") {
		return false
	}
	extra := strings.ToLower(strings.TrimSpace(field.Extra))
	if strings.Contains(extra, "auto_increment") || field.IsGenerated() || extra == "virtual" || extra == "stored" {
		return false
	}
	if strings.EqualFold(GetDataTypeBase(field.Type), "timestamp") {
		if field.Default != nil && strings.Contains(strings.ToLower(*field.Default), "current_timestamp") {
			return false
		}
		return !strings.Contains(extra, "current_timestamp")
	}
	return true
}

func (s *session) checkOceanBaseInsertSelectExplicitNull(node *ast.InsertStmt, fields []FieldInfo) {
	// Without an explicit column list, checkInsert may populate fields from table metadata alone.
	if s.dbType != DBTypeOceanBase || node.IsReplace || node.IgnoreErr || len(node.OnDuplicate) != 0 ||
		len(node.Columns) == 0 || len(fields) != len(node.Columns) {
		return
	}
	sel, ok := node.Select.(*ast.SelectStmt)
	if !ok || len(sel.Fields.Fields) != len(fields) || sel.With != nil ||
		(sel.From != nil && !singleDMLTable(sel.From)) {
		return
	}
	for _, f := range sel.Fields.Fields {
		if f.WildCard != nil {
			return
		}
	}
	for i, f := range sel.Fields.Fields {
		if isExplicitNullLiteral(f.Expr) && fieldRejectsExplicitNull(fields[i]) {
			s.appendErrorWithLevel(ER_BAD_NULL_ERROR, 2, node.Columns[i], 1)
		}
	}
}

func (s *session) checkOceanBaseUpdateExplicitNull(node *ast.UpdateStmt) {
	if s.dbType != DBTypeOceanBase || node.IgnoreErr || node.MultipleTable || node.With != nil || !singleDMLTable(node.TableRefs) {
		return
	}
	for _, assignment := range node.List {
		if !isExplicitNullLiteral(assignment.Expr) {
			continue
		}
		if field := findOBField(s.myRecord.TableInfo, assignment.Column.Name.O); field != nil && fieldRejectsExplicitNull(*field) {
			s.appendErrorWithLevel(ER_BAD_NULL_ERROR, 2, assignment.Column, 1)
		}
	}
}
