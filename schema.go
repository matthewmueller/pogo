package pogo

import "fmt"

func (c *Catalog) Schema(pkg string) *Schema {
	fmt.Println("Generating schema...", c)
	return &Schema{pkg, []*Enum{}, []*Model{}}
}

type Schema struct {
	Package string
	Enum    []*Enum
	Models  []*Model
}

type Model struct {
	Fields     []*Field
	Operations []*Operation
}

type Enum struct {
}

type Field struct {
}

type Operation struct {
}
