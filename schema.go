package pogo

func (c *Catalog) Schema() (*Schema, error) {
	return &Schema{}, nil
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
