package tomlite

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokNewline
	tokEq
	tokDot
	tokComma
	tokLBracket
	tokRBracket
	tokLBrace
	tokRBrace
	tokString
	tokInt
	tokFloat
	tokBool
	tokDatetime
	tokBareKey
)

type token struct {
	kind tokenKind
	val  string
	line int
	col  int
}

type lexer struct {
	src    string
	pos    int
	line   int
	col    int
	tokens []token
}

func lex(src string) ([]token, error) {
	l := &lexer{src: src, line: 1, col: 1}
	if err := l.run(); err != nil {
		return nil, err
	}
	return l.tokens, nil
}

func (l *lexer) errf(format string, args ...any) error {
	return fmt.Errorf("toml: line %d col %d: %s", l.line, l.col, fmt.Sprintf(format, args...))
}

func (l *lexer) peek() byte {
	if l.pos >= len(l.src) {
		return 0
	}
	return l.src[l.pos]
}

func (l *lexer) peekAt(n int) byte {
	if l.pos+n >= len(l.src) {
		return 0
	}
	return l.src[l.pos+n]
}

func (l *lexer) advance() byte {
	c := l.src[l.pos]
	l.pos++
	if c == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return c
}

func (l *lexer) emit(k tokenKind, v string, line, col int) {
	l.tokens = append(l.tokens, token{kind: k, val: v, line: line, col: col})
}

func (l *lexer) run() error {
	for l.pos < len(l.src) {
		line, col := l.line, l.col
		c := l.peek()
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			l.advance()
		case c == '\n':
			l.advance()
			l.emit(tokNewline, "\n", line, col)
		case c == '#':
			l.skipComment()
		case c == '=':
			l.advance()
			l.emit(tokEq, "=", line, col)
		case c == '.':
			l.advance()
			l.emit(tokDot, ".", line, col)
		case c == ',':
			l.advance()
			l.emit(tokComma, ",", line, col)
		case c == '[':
			l.advance()
			l.emit(tokLBracket, "[", line, col)
		case c == ']':
			l.advance()
			l.emit(tokRBracket, "]", line, col)
		case c == '{':
			l.advance()
			l.emit(tokLBrace, "{", line, col)
		case c == '}':
			l.advance()
			l.emit(tokRBrace, "}", line, col)
		case c == '"' || c == '\'':
			if err := l.lexString(); err != nil {
				return err
			}
		default:
			if err := l.lexBare(); err != nil {
				return err
			}
		}
	}
	l.emit(tokEOF, "", l.line, l.col)
	return nil
}

func (l *lexer) skipComment() {
	for l.pos < len(l.src) && l.peek() != '\n' {
		l.advance()
	}
}

func (l *lexer) lexString() error {
	line, col := l.line, l.col
	quote := l.advance()

	// Check for triple quote
	triple := false
	if l.peek() == quote && l.peekAt(1) == quote {
		l.advance()
		l.advance()
		triple = true
	}

	var sb strings.Builder
	if triple {
		for {
			if l.pos+2 >= len(l.src) {
				return l.errf("unterminated multiline string")
			}
			if l.peek() == quote && l.peekAt(1) == quote && l.peekAt(2) == quote {
				l.advance()
				l.advance()
				l.advance()
				break
			}
			c := l.advance()
			// line-ending backslash for multiline (basic string only)
			if c == '\\' && quote == '"' {
				// trim whitespace after backslash up to newline
				save := l.pos
				saveLine, saveCol := l.line, l.col
				for l.pos < len(l.src) && (l.peek() == ' ' || l.peek() == '\t' || l.peek() == '\r') {
					l.advance()
				}
				if l.pos < len(l.src) && l.peek() == '\n' {
					l.advance()
					for l.pos < len(l.src) && (l.peek() == ' ' || l.peek() == '\t' || l.peek() == '\r' || l.peek() == '\n') {
						l.advance()
					}
					continue
				}
				// not a line-ending backslash, rewind
				l.pos = save
				l.line = saveLine
				l.col = saveCol
				// re-process escape
				if err := l.lexEscape(&sb, quote); err != nil {
					return err
				}
				continue
			}
			sb.WriteByte(c)
		}
	} else {
		for {
			if l.pos >= len(l.src) {
				return l.errf("unterminated string")
			}
			c := l.advance()
			if c == quote {
				break
			}
			if c == '\n' {
				return l.errf("unterminated string")
			}
			if c == '\\' && quote == '"' {
				if err := l.lexEscape(&sb, quote); err != nil {
					return err
				}
				continue
			}
			sb.WriteByte(c)
		}
	}
	l.emit(tokString, sb.String(), line, col)
	return nil
}

func (l *lexer) lexEscape(sb *strings.Builder, quote byte) error {
	if l.pos >= len(l.src) {
		return l.errf("unterminated escape")
	}
	c := l.advance()
	switch c {
	case 'b':
		sb.WriteByte('\b')
	case 't':
		sb.WriteByte('\t')
	case 'n':
		sb.WriteByte('\n')
	case 'f':
		sb.WriteByte('\f')
	case 'r':
		sb.WriteByte('\r')
	case '"':
		sb.WriteByte('"')
	case '\\':
		sb.WriteByte('\\')
	case 'u', 'U':
		n := 4
		if c == 'U' {
			n = 8
		}
		if l.pos+n > len(l.src) {
			return l.errf("invalid unicode escape")
		}
		hexStr := l.src[l.pos : l.pos+n]
		code, err := strconv.ParseUint(hexStr, 16, 32)
		if err != nil {
			return l.errf("invalid unicode escape %q", hexStr)
		}
		if !utf8.ValidRune(rune(code)) {
			return l.errf("invalid unicode codepoint %x", code)
		}
		sb.WriteRune(rune(code))
		for i := 0; i < n; i++ {
			l.advance()
		}
	default:
		return l.errf("invalid escape \\%c", c)
	}
	return nil
}

// lexBare reads a bare token: numbers, bools, datetimes, or bare keys.
func (l *lexer) lexBare() error {
	line, col := l.line, l.col
	start := l.pos
	for l.pos < len(l.src) {
		c := l.peek()
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' ||
			c == '=' || c == '#' || c == ',' || c == ']' || c == '}' ||
			c == '[' || c == '{' || c == '.' {
			break
		}
		l.advance()
	}
	text := l.src[start:l.pos]
	if text == "" {
		return l.errf("unexpected character %q", l.src[l.pos])
	}
	tk := classifyBare(text)
	l.emit(tk, text, line, col)
	return nil
}

func classifyBare(s string) tokenKind {
	switch s {
	case "true", "false":
		return tokBool
	}
	// datetime heuristics: contains '-' after digit prefix and 'T' or ':' or ' ' (space handled separately)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return tokDatetime
	}
	if len(s) >= 8 && s[2] == ':' && s[5] == ':' {
		return tokDatetime
	}
	// int / float
	if _, err := strconv.ParseInt(cleanUnderscores(s), 0, 64); err == nil {
		return tokInt
	}
	if _, err := strconv.ParseFloat(cleanUnderscores(s), 64); err == nil {
		return tokFloat
	}
	// hex/oct/bin
	if len(s) > 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'o' || s[1] == 'b') {
		return tokInt
	}
	return tokBareKey
}

func cleanUnderscores(s string) string {
	// TOML: underscores must be between digits. For simplicity, strip them.
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '_' {
			out = append(out, s[i])
		}
	}
	return string(out)
}