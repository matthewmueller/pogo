package pogo

func (c *Catalog) Schema() *Schema {
	return &Schema{}
}

type Schema struct {
	Models []*Model
}

type Model struct {
	Fields  []*Field
	Methods []*Method
}

type Field struct {
}

type Method struct {
}
