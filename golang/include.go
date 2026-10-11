package golang

import (
	"log/slog"
	"slices"
	"strings"

	"github.com/matthewmueller/gotext"
	"github.com/matthewmueller/pogo"
	"github.com/matthewmueller/text"
)

// kind of include, named for the association it follows
type kind int

const (
	belongsTo kind = iota
	hasOne
	hasMany
	manyToMany
)

// include is a method on the include builder and a field on the row for a
// table whose rows can be included through a foreign key
type include struct {
	Name      string  // field on the row (e.g. Projects)
	Parent    *table  // table whose rows include the target's
	Target    *table  // table of the included rows
	ParentKey *column // column of the table that's matched with ChildKey or Join.ParentKey
	ChildKey  *column // column of the target that's matched with ParentKey or Join.ChildKey
	Join      *join   // join table for many to many, otherwise nil
	kind      kind
	foreign   *pogo.ForeignKey // foreign key the include follows from the table
}

// join is a join table that links the rows of a many to many include
type join struct {
	Table     *table
	ParentKey *column // references the include's ParentKey
	ChildKey  *column // references the include's ChildKey
}

// Type of the include's field (e.g. []*Project)
func (i *include) Type() string {
	if i.Many() {
		return "[]*" + i.Target.Pascal()
	}
	return "*" + i.Target.Pascal()
}

// Var is the variable that describes the target in the parent's package,
// which is the parent's own when the table includes its own rows
func (i *include) Var() string {
	if i.Target == i.Parent {
		return "table"
	}
	return i.Target.Var()
}

// Many is true if the include has many rows for each row
func (i *include) Many() bool {
	return i.kind == hasMany || i.kind == manyToMany
}

// JSON key of the include's field
func (i *include) JSON() string {
	return strings.ToLower(text.Snake(i.Name))
}

// Rows describes the included rows for which parent row, like each or this
// (e.g. the `cards` rows whose `cards.lane_id` points to each `lanes` row)
func (i *include) Rows(which string) string {
	parent, target := backtick(i.ParentKey.table.Name), backtick(i.Target.table.Name)
	switch i.kind {
	case belongsTo:
		return "the " + target + " row that " + backtick(i.ParentKey.Qualified()) + " points to"
	case hasOne:
		return "the " + target + " row whose " + backtick(i.ChildKey.Qualified()) + " points to " + which + " " + parent + " row"
	case hasMany:
		return "the " + target + " rows whose " + backtick(i.ChildKey.Qualified()) + " points to " + which + " " + parent + " row"
	default:
		return "the " + target + " rows linked to " + which + " " + parent + " row through " + backtick(i.Join.Table.table.Name)
	}
}

// Field documents the include's field on the row, including when it's nil
func (i *include) Field() []string {
	field := i.Name + " is " + i.Rows("this") + "."
	unset := "It's nil unless included with " + i.Parent.Package() + ".Include()." + i.Name + "()"
	switch {
	case i.Many():
		field = i.Name + " are " + i.Rows("this") + "."
		unset += ", and empty when there are none"
	case i.kind == hasOne:
		unset += ", or when there isn't one"
	case i.ParentKey.Nullable():
		unset += ", or when " + backtick(i.ParentKey.Qualified()) + " is NULL"
	}
	return []string{field, unset + "."}
}

// Keeps describes the rows that the include's filter keeps (e.g. the `lanes`
// rows pointed to by `cards.lane_id` of a `cards` row that matches the filter)
func (i *include) Keeps() string {
	parent, target := backtick(i.ParentKey.table.Name), article(i.Target.table.Name)+" "+backtick(i.Target.table.Name)
	switch i.kind {
	case belongsTo:
		return "the " + parent + " rows whose " + backtick(i.ParentKey.Qualified()) + " points to " + target + " row that matches the filter"
	case hasOne, hasMany:
		return "the " + parent + " rows pointed to by " + backtick(i.ChildKey.Qualified()) + " of " + target + " row that matches the filter"
	default:
		return "the " + parent + " rows linked through " + backtick(i.Join.Table.table.Name) + " to " + target + " row that matches the filter"
	}
}

// backtick formats a name as code in docs
func backtick(name string) string {
	return "`" + name + "`"
}

// article for the name, which is a or an
func article(name string) string {
	if strings.ContainsRune("aeiou", rune(name[0])) {
		return "an"
	}
	return "a"
}

// keyable is true if rows can be matched by the include's keys. The keys need
// the same Go type, which must be usable as a map key, and the columns that
// are filtered need an In filter.
func (i *include) keyable() bool {
	if i.Join != nil {
		return matches(i.ParentKey, i.Join.ParentKey) && matches(i.Join.ChildKey, i.ChildKey)
	}
	return matches(i.ParentKey, i.ChildKey)
}

// matches is true if a row's key can find rows by the other column
func matches(key, column *column) bool {
	in := column.Pascal() + "In"
	return key.GoType() == column.GoType() &&
		!strings.HasPrefix(key.GoType(), "[]") &&
		slices.ContainsFunc(column.Wheres(), func(where *where) bool { return where.Method == in })
}

// includes derives what the table's rows can include from the foreign keys of
// the tables: belongs to from its own foreign keys, has one and has many from
// foreign keys that reference it, and many to many from join tables. Foreign
// keys with more than one column are skipped, and so are includes whose keys
// can't be matched or whose name collides with a column, a filter or another
// include.
func includes(log *slog.Logger, parent *table, tables []*table) []*include {
	parentTable := parent.table
	// tableOf a catalog table, which has the includes of an include's target
	tableOf := make(map[*pogo.Table]*table, len(tables))
	for _, t := range tables {
		tableOf[t.table] = t
	}
	var includes []*include
	for _, foreign := range parentTable.ForeignKeys {
		if len(foreign.Columns) != 1 {
			log.Debug("golang: skipping includes for a foreign key with more than one column", "table", parentTable.Name, "foreign_key", foreign.Name)
			continue
		}
		includes = append(includes, &include{
			Name:      role(foreign),
			Parent:    parent,
			Target:    tableOf[foreign.Reference.Table],
			ParentKey: parent.column(foreign.Columns[0]),
			ChildKey:  tableOf[foreign.Reference.Table].column(foreign.Reference.Columns[0]),
			kind:      belongsTo,
			foreign:   foreign,
		})
	}
	for _, target := range tables {
		child := target.table
		joined := joins(child)
		references := slices.DeleteFunc(slices.Clone(child.ForeignKeys), func(foreign *pogo.ForeignKey) bool {
			return len(foreign.Columns) != 1 || foreign.Reference.Table != parentTable
		})
		// a join table's rows are only included when they have more than the join
		if joined != nil && len(child.Columns) == 2 {
			references = nil
		}
		for _, foreign := range references {
			include := &include{
				Name:      target.Plural(),
				Parent:    parent,
				Target:    target,
				ParentKey: parent.column(foreign.Reference.Columns[0]),
				ChildKey:  target.column(foreign.Columns[0]),
				kind:      hasMany,
				foreign:   foreign,
			}
			if unique(child, foreign.Columns[0]) {
				include.Name, include.kind = target.Pascal(), hasOne
			}
			// name the include for the role when it's ambiguous
			if child == parentTable || len(references) > 1 {
				include.Name += "By" + role(foreign)
			}
			includes = append(includes, include)
		}
		for i, foreign := range joined {
			if foreign.Reference.Table != parentTable {
				continue
			}
			through := joined[1-i]
			includes = append(includes, &include{
				Name:      tableOf[through.Reference.Table].Plural(),
				Parent:    parent,
				Target:    tableOf[through.Reference.Table],
				ParentKey: parent.column(foreign.Reference.Columns[0]),
				ChildKey:  tableOf[through.Reference.Table].column(through.Reference.Columns[0]),
				Join: &join{
					Table:     target,
					ParentKey: target.column(foreign.Columns[0]),
					ChildKey:  target.column(through.Columns[0]),
				},
				kind:    manyToMany,
				foreign: foreign,
			})
		}
	}
	includes = slices.DeleteFunc(includes, func(include *include) bool {
		if include.keyable() {
			return false
		}
		log.Debug("golang: skipping include whose keys can't be matched", "table", parentTable.Name, "include", include.Name, "foreign_key", include.foreign.Name)
		return true
	})
	// skip ambiguous names, rather than failing on schemas that worked before.
	// Includes are fields on the row and filters on the where builder, which
	// also has Or and Not.
	names := map[string]int{"Or": 1, "Not": 1}
	for _, column := range parentTable.Columns {
		column := parent.column(column)
		names[column.Pascal()]++
		for _, where := range column.Wheres() {
			if where.Method != column.Pascal() {
				names[where.Method]++
			}
		}
	}
	for _, include := range includes {
		names[include.Name]++
	}
	return slices.DeleteFunc(includes, func(include *include) bool {
		if names[include.Name] == 1 {
			return false
		}
		log.Debug("golang: skipping include whose name collides with a column, a filter or another include", "table", parentTable.Name, "include", include.Name, "foreign_key", include.foreign.Name)
		return true
	})
}

// role is the name of what a foreign key's column references, which is the
// column without its _id suffix (e.g. manager_id => Manager) or else the
// referenced table (e.g. agents.id => Member)
func role(foreign *pogo.ForeignKey) string {
	if name, ok := strings.CutSuffix(gotext.Snake(foreign.Columns[0].Name), "_id"); ok && name != "" {
		return gotext.Pascal(name)
	}
	return (&table{table: foreign.Reference.Table}).Pascal()
}

// unique is true if the column alone is the table's primary key or a unique
// constraint, so there's at most one row for each value
func unique(table *pogo.Table, column *pogo.Column) bool {
	if table.PrimaryKey != nil && slices.Equal(table.PrimaryKey.Columns, []*pogo.Column{column}) {
		return true
	}
	return slices.ContainsFunc(table.UniqueConstraints, func(unique *pogo.UniqueConstraint) bool {
		return slices.Equal(unique.Columns, []*pogo.Column{column})
	})
}

// joins returns the two foreign keys of a join table, whose primary key is
// exactly two single column foreign keys. It returns nil for other tables.
func joins(table *pogo.Table) []*pogo.ForeignKey {
	if table.PrimaryKey == nil || len(table.PrimaryKey.Columns) != 2 {
		return nil
	}
	var join []*pogo.ForeignKey
	for _, column := range table.PrimaryKey.Columns {
		i := slices.IndexFunc(table.ForeignKeys, func(foreign *pogo.ForeignKey) bool {
			return slices.Equal(foreign.Columns, []*pogo.Column{column})
		})
		if i < 0 {
			return nil
		}
		join = append(join, table.ForeignKeys[i])
	}
	return join
}
