package tomlite

// Value kinds in the AST.
type kind int

const (
	kindString kind = iota
	kindInt
	kindFloat
	kindBool
	kindDatetime
	kindArray
	kindTable
	kindInlineTable
)

// node is a parsed TOML value.
type node struct {
	kind  kind
	str   string      // for string/datetime literals
	i64   int64
	f64   float64
	b     bool
	arr   []*node
	table map[string]*node
	// order preserves insertion order for tables so encoding is stable.
	order []string
}

func newTable() *node {
	return &node{kind: kindTable, table: make(map[string]*node)}
}

func (n *node) set(key string, v *node) {
	if n.table == nil {
		n.table = make(map[string]*node)
	}
	if _, ok := n.table[key]; !ok {
		n.order = append(n.order, key)
	}
	n.table[key] = v
}

func (n *node) get(key string) (*node, bool) {
	v, ok := n.table[key]
	return v, ok
}

func (n *node) isTable() bool       { return n.kind == kindTable }
func (n *node) isInlineTable() bool { return n.kind == kindInlineTable }
func (n *node) isArray() bool       { return n.kind == kindArray }