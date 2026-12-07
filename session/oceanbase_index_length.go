package session

import (
	"strings"

	"github.com/hanchuanchuan/goInception/ast"
	"github.com/hanchuanchuan/goInception/model"
	"github.com/hanchuanchuan/goInception/types"
	"github.com/hanchuanchuan/goInception/util/charset"
)

const oceanbaseIndexKeyLimit = 16 * 1024

func (s *session) checkOceanBaseIndexLength(t *TableInfo, name string, parts []*ast.IndexPartSpecification, opt *ast.IndexOption, kind ast.ConstraintType) {
	if s.dbType != DBTypeOceanBase || !s.obMySQLMode {
		return
	}
	if !s.obVersion.supportsIndexKeyLimit() {
		return
	}

	switch kind {
	case ast.ConstraintKey, ast.ConstraintIndex, ast.ConstraintUniq, ast.ConstraintUniqKey, ast.ConstraintUniqIndex:
	default:
		return
	}
	if opt != nil && opt.Tp != model.IndexTypeInvalid && opt.Tp != model.IndexTypeBtree {
		return
	}
	if s.indexDefinitionUncertain() {
		return
	}

	remaining := oceanbaseIndexKeyLimit
	var schemaCharset string
	lookedUpSchemaCharset := false
	for _, part := range parts {
		if part.Expr != nil || part.Column == nil {
			return
		}
		var field *FieldInfo
		for i := range t.Fields {
			if !t.Fields[i].IsDeleted && strings.EqualFold(t.Fields[i].Field, part.Column.Name.O) {
				field = &t.Fields[i]
				break
			}
		}
		if field == nil || field.IsGenerated() {
			return
		}
		base := GetDataTypeBase(field.Type)
		if t.IsNew && field.IsNew && (base == "char" || base == "varchar") &&
			(field.Tp == nil || field.Tp.Charset == "") && field.Collation == "" &&
			t.Character == "" && t.Collation == "" && !lookedUpSchemaCharset {
			lookedUpSchemaCharset = true
			// The connection's character_set_database can describe a different
			// schema. Use the target schema's default, or defer if unavailable.
			schemaCharset = s.indexSchemaCharset(t.Schema)
		}
		length, width, known := oceanbaseIndexPartLength(t, field, part.Length, schemaCharset)
		if !known {
			return
		}
		// Cap the sum once it is over budget, but still inspect later parts
		// so an expression or an unknown column type can defer to the engine.
		if remaining >= 0 {
			if length > remaining/width {
				remaining = -1
			} else {
				remaining -= length * width
			}
		}
	}
	if remaining < 0 {
		s.appendErrorNo(ER_TOO_LONG_KEY, name, oceanbaseIndexKeyLimit)
	}
}

func oceanbaseIndexPartLength(t *TableInfo, field *FieldInfo, prefix int, schemaCharset string) (length, width int, known bool) {
	base := GetDataTypeBase(field.Type)
	var cs string
	switch base {
	case "binary", "varbinary":
		cs = "binary"
	case "char", "varchar":
		cs = indexColumnCharset(t, field, schemaCharset)
	case "tinyint", "smallint", "mediumint", "int", "bigint", "decimal", "float", "double", "bit",
		"date", "datetime", "timestamp", "time", "year", "enum", "set":
		return 0, 1, prefix == types.UnspecifiedLength
	default:
		return 0, 0, false
	}

	// The engine counts the declared length, not VARCHAR's storage overhead.
	length = GetDataTypeLength(field.Type)[0]
	if length <= 0 {
		return 0, 0, false
	}
	if prefix != types.UnspecifiedLength {
		if prefix <= 0 || prefix > length {
			return 0, 0, false
		}
		length = prefix
	}
	if strings.EqualFold(cs, "binary") {
		return length, 1, true
	}
	// In the verified OB releases both names are aliases for utf8mb4.
	if strings.EqualFold(cs, "utf8") || strings.EqualFold(cs, "utf8mb3") {
		cs = "utf8mb4"
	}
	desc, err := charset.GetCharsetDesc(cs)
	if err != nil || desc.Maxlen <= 0 {
		return 0, 0, false
	}
	return length, desc.Maxlen, true
}

// OceanBase documents the 16 KiB index limit starting with 4.0.
func (v oceanbaseVersion) supportsIndexKeyLimit() bool {
	return v.major >= 4
}
