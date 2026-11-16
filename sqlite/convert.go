package sqlite

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/matthewmueller/pogo/internal/registry"
	"github.com/matthewmueller/pogo/types"
)

// convert a column's declared SQLite type into a schema type. Known type names
// map like their Postgres counterparts, other names follow SQLite's affinity
// rules (https://sqlite.org/datatype3.html#determination_of_column_affinity)
// and the rest are unresolved, so generators fall back to strings.
func convert(reg *registry.Registry, declared string) (types.Type, error) {
	name, params := extractParams(strings.ToLower(strings.Join(strings.Fields(declared), " ")))
	switch name {
	case "boolean", "bool":
		return &types.Bool{}, nil
	case "tinyint", "smallint", "int2":
		return &types.Int16{}, nil
	case "int", "integer", "mediumint", "int4":
		return &types.Int32{}, nil
	case "bigint", "int8", "unsigned big int":
		return &types.Int64{}, nil
	// REAL is an 8-byte float in SQLite
	case "real", "double", "double precision", "float", "float4", "float8":
		return &types.Float64{}, nil
	case "numeric", "decimal":
		if len(params) == 0 {
			return &types.Decimal{}, nil
		}
		precision, err := strconv.Atoi(params[0])
		if err != nil {
			return nil, fmt.Errorf("invalid numeric precision %q: %w", params[0], err)
		}
		scale := 0
		if len(params) > 1 {
			scale, err = strconv.Atoi(params[1])
			if err != nil {
				return nil, fmt.Errorf("invalid numeric scale %q: %w", params[1], err)
			}
		}
		return &types.Decimal{Precision: precision, Scale: scale}, nil
	case "text", "clob":
		return &types.String{}, nil
	case "varchar", "character varying", "varying character", "nvarchar", "native character":
		size, err := size(params, 0)
		if err != nil {
			return nil, err
		}
		return &types.String{Size: size}, nil
	case "char", "character", "nchar":
		size, err := size(params, 1)
		if err != nil {
			return nil, err
		}
		return &types.String{Size: size, Fixed: true}, nil
	case "blob":
		return &types.Bytes{}, nil
	// jsonb is read and written as JSON text, which compares by its characters
	case "json", "jsonb":
		return &types.JSON{}, nil
	case "uuid":
		return &types.UUID{}, nil
	// the driver reads these declared types into time.Time
	case "date":
		return &types.Date{}, nil
	case "datetime", "timestamp":
		return &types.Timestamp{}, nil
	case "time":
		return &types.Time{}, nil
	}
	switch {
	case strings.Contains(name, "int"):
		return &types.Int64{}, nil
	case strings.Contains(name, "char"), strings.Contains(name, "clob"), strings.Contains(name, "text"):
		return &types.String{}, nil
	case strings.Contains(name, "blob"):
		return &types.Bytes{}, nil
	case strings.Contains(name, "real"), strings.Contains(name, "floa"), strings.Contains(name, "doub"):
		return &types.Float64{}, nil
	case name == "":
		// columns without a type can hold any value
		return reg.Get("", "any"), nil
	default:
		return reg.Get("", name), nil
	}
}

// size of a string type from its params, or the default without any
func size(params []string, fallback int) (int, error) {
	if len(params) == 0 {
		return fallback, nil
	}
	size, err := strconv.Atoi(params[0])
	if err != nil {
		return 0, fmt.Errorf("invalid string size %q: %w", params[0], err)
	}
	return size, nil
}

// extractParams splits the params from a type, e.g. "varchar(255)" or
// "decimal(10, 2)"
func extractParams(declared string) (name string, params []string) {
	start := strings.Index(declared, "(")
	end := strings.LastIndex(declared, ")")
	if start == -1 || end < start {
		return declared, nil
	}
	params = strings.Split(declared[start+1:end], ",")
	for i := range params {
		params[i] = strings.TrimSpace(params[i])
	}
	return strings.TrimSpace(declared[:start]), params
}
