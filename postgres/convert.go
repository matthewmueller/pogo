package postgres

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/matthewmueller/pogo/internal/registry"
	"github.com/matthewmueller/pogo/types"
)

// convert a PostgreSQL type into a schema type
func convert(reg *registry.Registry, schema, pgType string) (types.Type, error) {
	// Handle arrays first
	if before, ok := strings.CutSuffix(pgType, "[]"); ok {
		innerType := strings.TrimSpace(before)
		inner, err := convert(reg, schema, innerType)
		if err != nil {
			return nil, fmt.Errorf("failed to convert array inner type for %q: %w", pgType, err)
		}
		return &types.Array{Inner: inner}, nil
	}

	pgType, params := extractParams(pgType)
	switch pgType {
	case "boolean", "bool":
		return &types.Bool{}, nil
	case "smallint", "int2":
		return &types.Int16{}, nil
	case "integer", "int", "int4":
		return &types.Int32{}, nil
	case "bigint", "int8":
		return &types.Int64{}, nil
	case "real", "float4":
		return &types.Float32{}, nil
	case "double precision", "float8":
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
	case "text", "citext":
		return &types.String{Size: 0, Fixed: false}, nil
	case "character varying", "varchar":
		if len(params) == 0 {
			return &types.String{Size: 0, Fixed: false}, nil
		}
		size, err := strconv.Atoi(params[0])
		if err != nil {
			return nil, fmt.Errorf("invalid string size %q: %w", params[0], err)
		}
		return &types.String{Size: size, Fixed: false}, nil
	case "character", "char":
		if len(params) == 0 {
			return &types.String{Size: 1, Fixed: true}, nil
		}
		size, err := strconv.Atoi(params[0])
		if err != nil {
			return nil, fmt.Errorf("invalid char size %q: %w", params[0], err)
		}
		return &types.String{Size: size, Fixed: true}, nil
	case "bytea":
		return &types.Bytes{Size: 0, Fixed: false}, nil
	case "json":
		return &types.JSON{Binary: false}, nil
	case "jsonb":
		return &types.JSON{Binary: true}, nil
	case "uuid":
		return &types.UUID{}, nil
	case "xml":
		return &types.XML{}, nil
	case "date":
		return &types.Date{}, nil
	case "time", "time without time zone":
		if len(params) == 0 {
			return &types.Time{WithTZ: false}, nil
		}
		precision, err := strconv.Atoi(params[0])
		if err != nil {
			return nil, fmt.Errorf("invalid time precision %q: %w", params[0], err)
		}
		return &types.Time{Precision: precision, WithTZ: false}, nil
	case "time with time zone", "timetz":
		if len(params) == 0 {
			return &types.Time{WithTZ: true}, nil
		}
		precision, err := strconv.Atoi(params[0])
		if err != nil {
			return nil, fmt.Errorf("invalid time precision %q: %w", params[0], err)
		}
		return &types.Time{Precision: precision, WithTZ: true}, nil
	case "timestamp", "timestamp without time zone":
		if len(params) == 0 {
			return &types.Timestamp{WithTZ: false}, nil
		}
		precision, err := strconv.Atoi(params[0])
		if err != nil {
			return nil, fmt.Errorf("invalid timestamp precision %q: %w", params[0], err)
		}
		return &types.Timestamp{Precision: precision, WithTZ: false}, nil
	case "timestamp with time zone", "timestamptz":
		if len(params) == 0 {
			return &types.Timestamp{WithTZ: true}, nil
		}
		precision, err := strconv.Atoi(params[0])
		if err != nil {
			return nil, fmt.Errorf("invalid timestamp precision %q: %w", params[0], err)
		}
		return &types.Timestamp{Precision: precision, WithTZ: true}, nil
	case "interval":
		if len(params) == 0 {
			return &types.Interval{}, nil
		}
		precision, err := strconv.Atoi(params[0])
		if err != nil {
			return nil, fmt.Errorf("invalid interval precision %q: %w", params[0], err)
		}
		return &types.Interval{Precision: precision}, nil
	default:
		return reg.Get(schema, pgType), nil
	}
}

// Handle types with parameters, e.g. "character varying(255)", "numeric(10,2)", "time(6) without time zone", etc.
func extractParams(pgType string) (baseName string, params []string) {
	startIndex := strings.Index(pgType, "(")
	if startIndex == -1 {
		return pgType, nil
	}
	endIndex := strings.LastIndex(pgType, ")")
	if endIndex == -1 {
		return pgType, nil
	}
	paramStr := pgType[startIndex+1 : endIndex]
	params = strings.Split(paramStr, ",")
	for i := range params {
		params[i] = strings.TrimSpace(params[i])
	}
	baseName = strings.TrimSpace(pgType[:startIndex])
	suffix := strings.TrimSpace(pgType[endIndex+1:])
	if suffix != "" {
		baseName += " " + suffix
	}
	return baseName, params
}
