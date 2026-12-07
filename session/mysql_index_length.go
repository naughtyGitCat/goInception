package session

import (
	"regexp"
	"strings"

	"github.com/hanchuanchuan/goInception/ast"
	"github.com/hanchuanchuan/goInception/model"
	"github.com/hanchuanchuan/goInception/types"
)

type mysqlIndexDefaults struct {
	pageSize          int
	engine, rowFormat string
	strict            bool
}

func (s *session) mysql80IndexAudit() bool {
	return s.dbType == DBTypeMysql && s.dbVersion >= 80000
}

func (s *session) mysqlIndexLimits(t *TableInfo) (part, total int) {
	defaults := s.mysqlIndexDefaults
	switch defaults.pageSize {
	case 4096:
		total = 768
	case 8192:
		total = 1536
	case 16384, 32768, 65536:
		total = 3072
	default:
		return 0, 0
	}
	engine, format := defaults.engine, defaults.rowFormat
	if t.IsNew {
		var keyBlockSize uint64
		for _, opt := range t.mysqlCreateOptions {
			switch opt.Tp {
			case ast.TableOptionEngine:
				if !strings.EqualFold(opt.StrValue, "default") {
					engine = opt.StrValue
				}
			case ast.TableOptionKeyBlockSize:
				keyBlockSize = opt.UintValue
			case ast.TableOptionRowFormat:
				switch opt.UintValue {
				case ast.RowFormatDefault:
					format = defaults.rowFormat
				case ast.RowFormatDynamic:
					format = "dynamic"
				case ast.RowFormatCompressed:
					format = "compressed"
				case ast.RowFormatCompact:
					format = "compact"
				case ast.RowFormatRedundant:
					format = "redundant"
				default:
					return 0, 0
				}
			}
		}
		// KEY_BLOCK_SIZE can influence the effective row format.
		if keyBlockSize != 0 {
			return 0, 0
		}
	} else {
		var meta struct{ Engine, RowFormat string }
		if s.db == nil || s.db.Raw(`SELECT ENGINE, ROW_FORMAT FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?`, t.Schema, t.Name).Scan(&meta).Error != nil {
			return 0, 0
		}
		engine, format = meta.Engine, meta.RowFormat
	}
	if !strings.EqualFold(engine, "innodb") {
		return 0, 0
	}
	switch strings.ToLower(format) {
	case "compact", "redundant":
		return 767, total
	case "dynamic", "compressed":
		return 3072, total
	default:
		return 0, 0
	}
}

// The parser normalizes NATIONAL types to CHAR/VARCHAR and loses their charset.
var mysqlNationalType = regexp.MustCompile(`(?i)\b(national|nchar|nvarchar)\b`)

func (s *session) checkMySQL80IndexLength(t *TableInfo, name string, parts []*ast.IndexPartSpecification, opt *ast.IndexOption, kind ast.ConstraintType) {
	switch kind {
	case ast.ConstraintKey, ast.ConstraintIndex, ast.ConstraintUniq, ast.ConstraintUniqKey, ast.ConstraintUniqIndex, ast.ConstraintPrimaryKey:
	default:
		return
	}
	if opt != nil && opt.Tp != model.IndexTypeInvalid && opt.Tp != model.IndexTypeBtree {
		return
	}
	if s.indexDefinitionUncertain() {
		return
	}
	if create, ok := s.myRecord.Type.(*ast.CreateTableStmt); ok && (create.ReferTable != nil || create.Select != nil || create.TemporaryKeyword != ast.TemporaryNone || mysqlNationalType.MatchString(create.Text())) {
		return
	}
	partLimit, totalLimit := s.mysqlIndexLimits(t)
	if partLimit == 0 {
		return
	}
	var schemaCharset string
	lookedUp := false
	total, longest := 0, 0
	for _, key := range parts {
		if key.Expr != nil || key.Column == nil {
			return
		}
		var field *FieldInfo
		for i := range t.Fields {
			if !t.Fields[i].IsDeleted && strings.EqualFold(t.Fields[i].Field, key.Column.Name.O) {
				field = &t.Fields[i]
				break
			}
		}
		if field == nil || field.IsGenerated() || (field.IsNew && !t.IsNew) {
			return
		}
		if !lookedUp && t.IsNew && t.Character == "" && t.Collation == "" && field.IsNew && field.Collation == "" && (field.Tp == nil || field.Tp.Charset == "") {
			lookedUp = true
			schemaCharset = s.indexSchemaCharset(t.Schema)
		}
		length, ok := mysqlIndexPartBytes(t, field, key.Length, schemaCharset, partLimit)
		if !ok {
			return
		}
		total += length
		if length > longest {
			longest = length
		}
	}
	if longest > partLimit {
		// Non-unique indexes can be truncated with a warning in non-strict mode.
		if (kind == ast.ConstraintIndex || kind == ast.ConstraintKey) && !s.mysqlIndexDefaults.strict {
			return
		}
		s.appendErrorNo(ER_TOO_LONG_KEY, name, partLimit)
	} else if total > totalLimit {
		s.appendErrorNo(ER_TOO_LONG_KEY, name, totalLimit)
	}
}

func mysqlIndexPartBytes(t *TableInfo, field *FieldInfo, prefix int, schemaCharset string, capBytes int) (int, bool) {
	base := GetDataTypeBase(strings.TrimSuffix(strings.ToLower(field.Type), " unsigned"))
	switch base {
	case "tinyint", "smallint", "mediumint", "int", "bigint", "date", "datetime", "timestamp", "time", "year":
		if prefix != types.UnspecifiedLength {
			return 0, false
		}
		switch base {
		case "tinyint":
			return 1, true
		case "smallint":
			return 2, true
		case "mediumint":
			return 3, true
		case "int":
			return 4, true
		case "bigint":
			return 8, true
		default:
			return timeStorageReq(field.Type, 80000), true
		}
	case "binary", "varbinary", "char", "varchar", "tinytext", "text", "mediumtext", "longtext":
	default:
		return 0, false
	}
	length := GetDataTypeLength(field.Type)[0]
	width := 1
	if base != "binary" && base != "varbinary" {
		var ok bool
		width, ok = charSets[strings.ToLower(indexColumnCharset(t, field, schemaCharset))]
		if !ok {
			return 0, false
		}
	}
	if strings.HasSuffix(base, "text") {
		maxBytes := map[string]int64{"tinytext": 255, "text": 65535, "mediumtext": 16777215, "longtext": 4294967295}[base]
		if prefix <= 0 || int64(prefix) > maxBytes/int64(width) {
			return 0, false
		}
		length = prefix
	} else if prefix != types.UnspecifiedLength {
		if prefix <= 0 || prefix > length {
			return 0, false
		}
		length = prefix
	}
	if length <= 0 {
		return 0, false
	}
	if length > capBytes/width {
		return capBytes + 1, true
	}
	return length * width, true
}

func (s *session) indexDefinitionUncertain() bool {
	if stmt, ok := s.myRecord.Type.(*ast.AlterTableStmt); ok {
		for _, spec := range stmt.Specs {
			// A mixed ALTER may change the indexed columns or table charset.
			// The snapshot here need not match the final definition.
			if spec.Tp != ast.AlterTableAddConstraint {
				return true
			}
		}
	}

	// The cache does not model charset changes from earlier unexecuted DDL.
	// Do not make a hard decision from live metadata after such a change.
	for _, record := range s.recordSets.All() {
		if record == s.myRecord {
			break
		}
		switch stmt := record.Type.(type) {
		case *ast.AlterDatabaseStmt:
			return true
		case *ast.AlterTableStmt:
			for _, spec := range stmt.Specs {
				for _, option := range spec.Options {
					if option.Tp == ast.TableOptionCharset || option.Tp == ast.TableOptionCollate || option.Tp == ast.TableOptionEngine || option.Tp == ast.TableOptionRowFormat || option.Tp == ast.TableOptionKeyBlockSize {
						return true
					}
				}
			}
		}
	}

	return false
}

func (s *session) indexSchemaCharset(schemaName string) string {
	if s.db == nil || schemaName == "" {
		return ""
	}
	var schema struct{ DefaultCharacterSetName string }
	if err := s.db.Raw(`SELECT DEFAULT_CHARACTER_SET_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?`, schemaName).Scan(&schema).Error; err != nil {
		return ""
	}
	return schema.DefaultCharacterSetName
}

func indexColumnCharset(t *TableInfo, field *FieldInfo, schemaCharset string) string {
	var cs string
	// Parsed columns can inherit a cached collation even when they
	// explicitly declare a different charset. Prefer their AST metadata.
	if field.Tp != nil && field.Tp.Charset != "" {
		cs = field.Tp.Charset
	} else if field.Collation != "" {
		cs, _, _ = strings.Cut(field.Collation, "_")
	} else if field.IsNew {
		cs = t.Character
		if cs == "" {
			cs, _, _ = strings.Cut(t.Collation, "_")
		}
		if cs == "" {
			cs = schemaCharset
		}
	}
	return cs
}
