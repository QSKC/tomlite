package tomlite

import (
	"fmt"
	"strconv"
	"strings"
)

type parser struct {
	tokens []token
	pos    int
}

func parse(src string) (*node, error) {
	toks, err := lex(src)
	if err != nil {
		return nil, err
	}
	p := &parser{tokens: toks}
	return p.parseDocument()
}

func (p *parser) peek() token { return p.tokens[p.pos] }
func (p *parser) next() token { t := p.tokens[p.pos]; p.pos++; return t }
func (p *parser) errf(format string, args ...any) error {
	t := p.peek()
	return fmt.Errorf("toml: line %d col %d: %s", t.line, t.col, fmt.Sprintf(format, args...))
}

func (p *parser) skipNewlines() {
	for p.peek().kind == tokNewline {
		p.next()
	}
}

func (p *parser) parseDocument() (*node, error) {
	root := newTable()
	current := root

	for {
		p.skipNewlines()
		t := p.peek()
		if t.kind == tokEOF {
			break
		}
		switch t.kind {
		case tokLBracket:
			p.next()
			// table or array-of-tables
			isArray := false
			if p.peek().kind == tokLBracket {
				p.next()
				isArray = true
			}
			path, err := p.parseKeyPath()
			if err != nil {
				return nil, err
			}
			if p.peek().kind != tokRBracket {
				return nil, p.errf("expected ]")
			}
			p.next()
			if isArray {
				if p.peek().kind != tokRBracket {
					return nil, p.errf("expected ]]")
				}
				p.next()
			}
			// navigate/create
			tbl, err := p.navigate(root, path, isArray)
			if err != nil {
				return nil, err
			}
			current = tbl
			if p.peek().kind == tokNewline {
				p.next()
			} else if p.peek().kind != tokEOF {
				return nil, p.errf("expected newline after table header")
			}
		case tokBareKey, tokString:
			// key = value
			path, err := p.parseKeyPath()
			if err != nil {
				return nil, err
			}
			if p.peek().kind != tokEq {
				return nil, p.errf("expected =")
			}
			p.next()
			val, err := p.parseValue()
			if err != nil {
				return nil, err
			}
			if err := p.assignKey(current, path, val); err != nil {
				return nil, err
			}
			if p.peek().kind == tokNewline {
				p.next()
			} else if p.peek().kind != tokEOF {
				return nil, p.errf("expected newline after value")
			}
		default:
			return nil, p.errf("unexpected token %q", t.val)
		}
	}
	return root, nil
}

func (p *parser) parseKeyPath() ([]string, error) {
	var path []string
	for {
		t := p.next()
		switch t.kind {
		case tokBareKey:
			path = append(path, t.val)
		case tokString:
			path = append(path, t.val)
		default:
			return nil, fmt.Errorf("toml: expected key, got %q", t.val)
		}
		if p.peek().kind == tokDot {
			p.next()
			continue
		}
		break
	}
	return path, nil
}

// navigate walks root along path, creating tables (or appending to array-of-tables) as needed.
func (p *parser) navigate(root *node, path []string, asArray bool) (*node, error) {
	cur := root
	for i, seg := range path {
		last := i == len(path)-1
		existing, ok := cur.get(seg)
		if !ok {
			if last && asArray {
				arr := &node{kind: kindArray}
				tbl := newTable()
				arr.arr = append(arr.arr, tbl)
				cur.set(seg, arr)
				cur = tbl
			} else {
				tbl := newTable()
				cur.set(seg, tbl)
				cur = tbl
			}
			continue
		}
		if last && asArray {
			if !existing.isArray() {
				return nil, fmt.Errorf("toml: %q already defined, not an array", seg)
			}
			tbl := newTable()
			existing.arr = append(existing.arr, tbl)
			cur = tbl
			continue
		}
		if existing.isArray() {
			// implicit: last element is the active table
			if len(existing.arr) == 0 {
				return nil, fmt.Errorf("toml: empty array-of-tables %q", seg)
			}
			cur = existing.arr[len(existing.arr)-1]
			continue
		}
		if !existing.isTable() {
			return nil, fmt.Errorf("toml: %q is not a table", seg)
		}
		cur = existing
	}
	return cur, nil
}

// assignKey assigns val into table along dotted path.
func (p *parser) assignKey(tbl *node, path []string, val *node) error {
	cur := tbl
	for i, seg := range path {
		if i == len(path)-1 {
			if _, exists := cur.get(seg); exists {
				return fmt.Errorf("toml: duplicate key %q", seg)
			}
			cur.set(seg, val)
			return nil
		}
		next, ok := cur.get(seg)
		if !ok {
			next = newTable()
			cur.set(seg, next)
		} else if !next.isTable() {
			return fmt.Errorf("toml: %q is not a table", seg)
		}
		cur = next
	}
	return nil
}

func (p *parser) parseValue() (*node, error) {
	t := p.peek()
	switch t.kind {
	case tokString:
		p.next()
		return &node{kind: kindString, str: t.val}, nil
	case tokInt:
		p.next()
		clean := cleanUnderscores(t.val)
		var i int64
		var err error
		switch {
		case strings.HasPrefix(clean, "0x") || strings.HasPrefix(clean, "0X"):
			i, err = strconv.ParseInt(clean[2:], 16, 64)
		case strings.HasPrefix(clean, "0o") || strings.HasPrefix(clean, "0O"):
			i, err = strconv.ParseInt(clean[2:], 8, 64)
		case strings.HasPrefix(clean, "0b") || strings.HasPrefix(clean, "0B"):
			i, err = strconv.ParseInt(clean[2:], 2, 64)
		default:
			i, err = strconv.ParseInt(clean, 10, 64)
		}
		if err != nil {
			return nil, p.errf("invalid integer %q", t.val)
		}
		return &node{kind: kindInt, i64: i}, nil
	case tokFloat:
		p.next()
		f, err := strconv.ParseFloat(cleanUnderscores(t.val), 64)
		if err != nil {
			return nil, p.errf("invalid float %q", t.val)
		}
		return &node{kind: kindFloat, f64: f}, nil
	case tokBool:
		p.next()
		return &node{kind: kindBool, b: t.val == "true"}, nil
	case tokDatetime:
		p.next()
		return &node{kind: kindDatetime, str: t.val}, nil
	case tokLBracket:
		return p.parseArray()
	case tokLBrace:
		return p.parseInlineTable()
	}
	return nil, p.errf("unexpected value token %q", t.val)
}

func (p *parser) parseArray() (*node, error) {
	p.next() // [
	arr := &node{kind: kindArray}
	// allow newlines before elements
	p.skipNewlines()
	for p.peek().kind != tokRBracket {
		v, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		arr.arr = append(arr.arr, v)
		p.skipNewlines()
		if p.peek().kind == tokComma {
			p.next()
			p.skipNewlines()
			continue
		}
		if p.peek().kind != tokRBracket {
			return nil, p.errf("expected , or ] in array")
		}
	}
	p.next() // ]
	return arr, nil
}

func (p *parser) parseInlineTable() (*node, error) {
	p.next() // {
	tbl := &node{kind: kindInlineTable, table: make(map[string]*node)}
	for p.peek().kind != tokRBrace {
		path, err := p.parseKeyPath()
		if err != nil {
			return nil, err
		}
		if p.peek().kind != tokEq {
			return nil, p.errf("expected = in inline table")
		}
		p.next()
		v, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		// assign into nested
		cur := tbl
		for i, seg := range path {
			if i == len(path)-1 {
				cur.set(seg, v)
			} else {
				next, ok := cur.get(seg)
				if !ok {
					next = &node{kind: kindInlineTable, table: make(map[string]*node)}
					cur.set(seg, next)
				}
				cur = next
			}
		}
		if p.peek().kind == tokComma {
			p.next()
			continue
		}
		if p.peek().kind != tokRBrace {
			return nil, p.errf("expected , or } in inline table")
		}
	}
	p.next() // }
	return tbl, nil
}
