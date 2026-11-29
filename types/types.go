package types

import (
	"strconv"
	"strings"
)

// Type from a database
type Type interface {
	internal()
	String() string
}

// Unresolved returns true if the type hasn't been resolved
func Unresolved(t Type) bool {
	if t == nil {
		return true
	}
	if r, ok := t.(*Ref); ok {
		return !r.Resolved()
	}
	return false
}

// Core type enforcement
var (
	_ Type = (*Bool)(nil)
	_ Type = (*Int16)(nil)
	_ Type = (*Int32)(nil)
	_ Type = (*Int64)(nil)
	_ Type = (*Decimal)(nil)
	_ Type = (*Float32)(nil)
	_ Type = (*Float64)(nil)
	_ Type = (*String)(nil)
	_ Type = (*Bytes)(nil)
	_ Type = (*JSON)(nil)
	_ Type = (*UUID)(nil)
	_ Type = (*XML)(nil)
	_ Type = (*Date)(nil)
	_ Type = (*Time)(nil)
	_ Type = (*Timestamp)(nil)
	_ Type = (*Interval)(nil)
	_ Type = (*Array)(nil)
	_ Type = (*Enum)(nil)
	_ Type = (*Struct)(nil)
	_ Type = (*Ref)(nil)
)

// Core types
func (*Bool) internal()      {}
func (*Int16) internal()     {}
func (*Int32) internal()     {}
func (*Int64) internal()     {}
func (*Decimal) internal()   {}
func (*Float32) internal()   {}
func (*Float64) internal()   {}
func (*String) internal()    {}
func (*Bytes) internal()     {}
func (*JSON) internal()      {}
func (*UUID) internal()      {}
func (*XML) internal()       {}
func (*Date) internal()      {}
func (*Time) internal()      {}
func (*Timestamp) internal() {}
func (*Interval) internal()  {}
func (*Array) internal()     {}
func (*Enum) internal()      {}
func (*Struct) internal()    {}
func (*Ref) internal()       {}

// Bool represents a boolean value (true or false)
type Bool struct{}

func (b *Bool) String() string { return "bool" }

// Int16 is a 16-bit integer
type Int16 struct{}

func (i *Int16) String() string { return "int16" }

// Int32 is a 32-bit integer
type Int32 struct{}

func (i *Int32) String() string { return "int32" }

// Int64 is a 64-bit integer
type Int64 struct{}

func (i *Int64) String() string { return "int64" }

// Decimal is a fixed-point number with precision and scale
type Decimal struct {
	Precision int // 0 => unspecified
	Scale     int // 0 => unspecified
}

func (d *Decimal) String() string {
	if d.Precision == 0 {
		return "decimal"
	}
	if d.Scale == 0 {
		return "decimal(" + strconv.Itoa(d.Precision) + ")"
	}
	return "decimal(" + strconv.Itoa(d.Precision) + "," + strconv.Itoa(d.Scale) + ")"
}

// Float32 is a 32-bit floating point number
type Float32 struct{}

func (f *Float32) String() string { return "float32" }

// Float64 is a 64-bit floating point number
type Float64 struct{}

func (f *Float64) String() string { return "float64" }

// String represents a character string (variable or fixed length)
type String struct {
	Size  int  // 0 => unbounded
	Fixed bool // true => CHAR(n), false => VARCHAR(n)/TEXT
}

func (s *String) String() string {
	if s.Size == 0 && !s.Fixed {
		return "text"
	}
	if s.Fixed {
		return "char(" + strconv.Itoa(s.Size) + ")"
	}
	return "varchar(" + strconv.Itoa(s.Size) + ")"
}

// Bytes (BINARY/VARBINARY/BLOB/bytea)
type Bytes struct {
	Size  int  // 0 => unbounded
	Fixed bool // true => BINARY(n), false => VARBINARY(n)/BLOB
}

func (b *Bytes) String() string {
	if b.Size == 0 && !b.Fixed {
		return "bytes"
	}
	if b.Fixed {
		return "binary(" + strconv.Itoa(b.Size) + ")"
	}
	return "varbinary(" + strconv.Itoa(b.Size) + ")"
}

// JSON => json/jsonb. Binary JSON compares by its contents, so it can be
// filtered by equality.
type JSON struct {
	Binary bool
}

func (j *JSON) String() string {
	if j.Binary {
		return "jsonb"
	}
	return "json"
}

// UUID (map to UUID/UNIQUEIDENTIFIER)
type UUID struct{}

func (UUID) String() string { return "uuid" }

// XML (map to XML; else TEXT)
type XML struct{}

func (XML) String() string { return "xml" }

type Date struct{}

func (Date) String() string { return "date" }

// Time => TIME [ (p) ] [ WITH/WITHOUT TIME ZONE ]
type Time struct {
	Precision int  // 0 if unspecified (number of fractional second digits)
	WithTZ    bool // true => TIME WITH TIME ZONE
}

func (t *Time) String() string {
	s := "time"
	if t.WithTZ {
		s += "tz"
	}
	if t.Precision > 0 {
		s += "(" + strconv.Itoa(t.Precision) + ")"
	}
	return s
}

// Timestamp => TIMESTAMP [ (p) ] [ WITH/WITHOUT TIME ZONE ]
type Timestamp struct {
	Precision int  // 0 if unspecified (number of fractional second digits)
	WithTZ    bool // true => TIMESTAMP WITH TIME ZONE
}

func (t Timestamp) String() string {
	s := "timestamp"
	if t.WithTZ {
		s += "tz"
	}
	if t.Precision > 0 {
		s += "(" + strconv.Itoa(t.Precision) + ")"
	}
	return s
}

// Interval => INTERVAL / SQL-interval
// Keep generic; dialects vary on fields (YEAR TO SECOND) granularity.
type Interval struct {
	Fields    []string // e.g. ["YEAR","MONTH"], or ["DAY","SECOND"]
	Precision int      // fractional seconds precision, 0 if unspecified
}

func (i *Interval) String() string {
	s := "interval"
	if len(i.Fields) > 0 {
		s += " " + "[" + strconv.Quote(strings.Join(i.Fields, ",")) + "]"
	}
	if i.Precision > 0 {
		s += "(" + strconv.Itoa(i.Precision) + ")"
	}
	return s
}

// Array of items of the given type.
type Array struct {
	Inner Type
}

func (a *Array) String() string {
	return a.Inner.String() + "[]"
}

// Enum data type
type Enum struct {
	Schema string   `json:"schema,omitzero"`
	Name   string   `json:"name,omitzero"`
	Values []string `json:"values,omitzero"`
}

func (e *Enum) String() string {
	var sb strings.Builder
	sb.WriteString("create type")
	if e.Schema != "" {
		sb.WriteString(" ")
		sb.WriteString(e.Schema)
		sb.WriteString(".")
	}
	sb.WriteString(e.Name)
	sb.WriteString(" as enum (")
	for i, v := range e.Values {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString("'")
		sb.WriteString(strings.ReplaceAll(v, "'", "''"))
		sb.WriteString("'")
	}
	sb.WriteString(")")
	return sb.String()
}

// Struct types
type Struct struct {
	OID    uint32         `json:"oid,omitzero"`
	Schema string         `json:"schema,omitzero"`
	Name   string         `json:"name,omitzero"`
	Fields []*StructField `json:"fields,omitzero"`
}

// Unresolved returns true if any field types are unresolved
func (s *Struct) Unresolved() bool {
	for _, field := range s.Fields {
		if field.Unresolved() {
			return true
		}
	}
	return false
}

func (s *Struct) Identifier() string {
	if s.Schema != "" {
		return s.Schema + "." + s.Name
	}
	return s.Name
}

func (s *Struct) String() string {
	var sb strings.Builder
	sb.WriteString("create type ")
	sb.WriteString(s.Identifier())
	sb.WriteString(" as (")
	for i, field := range s.Fields {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(field.String())
	}
	sb.WriteString(")")
	return sb.String()
}

type StructField struct {
	Name string `json:"name,omitzero"`
	Type Type   `json:"type,omitzero"`
}

func (f *StructField) Unresolved() bool {
	return Unresolved(f.Type)
}

func (f *StructField) String() string {
	return f.Name + " " + f.Type.String()
}

// Ref is a reference to a user-defined type that may be resolved later.
type Ref struct {
	Schema string
	Name   string
	t      Type
}

func (r *Ref) Resolved() bool {
	return r.t != nil
}

func (r *Ref) Resolve(t Type) {
	r.t = t
}

// Type returns the resolved type or nil if the ref hasn't been resolved
func (r *Ref) Type() Type {
	return r.t
}

// String is the name of the referenced type, even once it's resolved, since
// enums and composites print as their definition
func (r *Ref) String() string {
	if r.Schema != "" {
		return r.Schema + "." + r.Name
	}
	return r.Name
}
