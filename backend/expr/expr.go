// Package expr implements the safe workflow expression language.
//
// Grammar (Pratt parser, no eval, no code execution):
//
//	expr    := or
//	or      := and ('||' and)*
//	and     := cmp ('&&' cmp)*
//	cmp     := unary (('=='|'!='|'>='|'<='|'>'|'<') unary)?
//	unary   := '!' unary | primary
//	primary := '(' expr ')' | number | string | true | false | null
//	         | ident ( '.' ident | '[' (string|number) ']' )*    // path
//	         | ident '(' args ')'                                // allowlisted function
//
// Only these functions exist: len, upper, lower, contains, now.
// Everything else is a parse/eval error. The only data access is path lookup
// into the caller-provided context map — expressions can never reach the OS,
// network, or arbitrary Go code.
package expr

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Eval parses and evaluates expression src against ctx.
func Eval(src string, ctx map[string]any) (any, error) {
	p := newParser(src)
	node, err := p.parseExpr(0)
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.tokens) {
		return nil, fmt.Errorf("unexpected token %q at %d", p.tokens[p.pos].text, p.tokens[p.pos].pos)
	}
	return evalNode(node, ctx)
}

// EvalBool evaluates and asserts a boolean-ish result.
func EvalBool(src string, ctx map[string]any) (bool, error) {
	v, err := Eval(src, ctx)
	if err != nil {
		return false, err
	}
	return truthy(v), nil
}

// Render walks a value and substitutes {{ expression }} inside strings using
// the same evaluator — used for node config templating. Non-strings pass
// through untouched; a failed expression leaves the placeholder as-is.
func Render(v any, ctx map[string]any) any {
	switch t := v.(type) {
	case string:
		return renderString(t, ctx)
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = Render(val, ctx)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = Render(val, ctx)
		}
		return out
	default:
		return v
	}
}

func renderString(s string, ctx map[string]any) any {
	if !strings.Contains(s, "{{") {
		return s
	}
	// Whole-string single expression keeps the value's type.
	if strings.HasPrefix(strings.TrimSpace(s), "{{") && strings.HasSuffix(strings.TrimSpace(s), "}}") &&
		strings.Count(s, "{{") == 1 {
		inner := strings.TrimSpace(s)
		inner = strings.TrimSuffix(strings.TrimPrefix(inner, "{{"), "}}")
		v, err := Eval(inner, ctx)
		if err != nil {
			return s
		}
		return v
	}
	var b strings.Builder
	rest := s
	for {
		i := strings.Index(rest, "{{")
		if i < 0 {
			b.WriteString(rest)
			break
		}
		j := strings.Index(rest[i:], "}}")
		if j < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:i])
		inner := rest[i+2 : i+j]
		if v, err := Eval(inner, ctx); err == nil {
			b.WriteString(toString(v))
		} else {
			b.WriteString(rest[i : i+j+2])
		}
		rest = rest[i+j+2:]
	}
	return b.String()
}

func toString(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprintf("%v", t)
	}
}

func truthy(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	case float64:
		return t != 0
	default:
		return true
	}
}

// ---- AST ----

type nodeKind int

const (
	nLit nodeKind = iota
	nPath
	nUnary
	nBinary
	nCall
)

type node struct {
	kind  nodeKind
	op    string
	val   any
	left  *node
	right *node
	args  []*node
}

// ---- tokenizer ----

type tok struct {
	kind string // num, str, ident, op
	text string
	pos  int
}

type parser struct {
	src    string
	tokens []tok
	pos    int
}

func isIdentStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }
func isIdentRune(r rune) bool  { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

func tokenize(src string) ([]tok, error) {
	var out []tok
	i := 0
	n := len(src)
	for i < n {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c >= '0' && c <= '9':
			j := i
			for j < n && ((src[j] >= '0' && src[j] <= '9') || src[j] == '.') {
				j++
			}
			out = append(out, tok{"num", src[i:j], i})
			i = j
		case c == '\'' || c == '"':
			j := i + 1
			for j < n && src[j] != c {
				j++
			}
			if j >= n {
				return nil, fmt.Errorf("unterminated string at %d", i)
			}
			out = append(out, tok{"str", src[i+1 : j], i})
			i = j + 1
		case isIdentStart(rune(c)):
			j := i
			for j < n && isIdentRune(rune(src[j])) {
				j++
			}
			out = append(out, tok{"ident", src[i:j], i})
			i = j
		case strings.HasPrefix(src[i:], "==") || strings.HasPrefix(src[i:], "!=") ||
			strings.HasPrefix(src[i:], ">=") || strings.HasPrefix(src[i:], "<=") ||
			strings.HasPrefix(src[i:], "&&") || strings.HasPrefix(src[i:], "||"):
			out = append(out, tok{"op", src[i : i+2], i})
			i += 2
		case c == '>' || c == '<' || c == '!' || c == '(' || c == ')' || c == '.' ||
			c == '[' || c == ']' || c == ',':
			out = append(out, tok{"op", string(c), i})
			i++
		default:
			return nil, fmt.Errorf("unexpected character %q at %d", string(c), i)
		}
	}
	return out, nil
}

func newParser(src string) *parser {
	p := &parser{src: src}
	p.tokens, _ = tokenize(src)
	return p
}

// parseExpr with binding powers: || < && < cmp < unary < primary
func (p *parser) parseExpr(minPrec int) (*node, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		if p.pos >= len(p.tokens) {
			return left, nil
		}
		t := p.tokens[p.pos]
		prec := opPrec(t.text)
		if t.kind != "op" || prec < 0 || prec < minPrec {
			return left, nil
		}
		p.pos++
		right, err := p.parseExpr(prec + 1)
		if err != nil {
			return nil, err
		}
		left = &node{kind: nBinary, op: t.text, left: left, right: right}
	}
}

func opPrec(op string) int {
	switch op {
	case "||":
		return 1
	case "&&":
		return 2
	case "==", "!=", ">=", "<=", ">", "<":
		return 3
	}
	return -1
}

func (p *parser) parseUnary() (*node, error) {
	if p.pos < len(p.tokens) && p.tokens[p.pos].kind == "op" && p.tokens[p.pos].text == "!" {
		p.pos++
		inner, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &node{kind: nUnary, op: "!", args: []*node{inner}}, nil
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() (*node, error) {
	if p.pos >= len(p.tokens) {
		return nil, fmt.Errorf("unexpected end of expression")
	}
	t := p.tokens[p.pos]

	if t.kind == "op" && t.text == "(" {
		p.pos++
		inner, err := p.parseExpr(0)
		if err != nil {
			return nil, err
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos].text != ")" {
			return nil, fmt.Errorf("missing ) at %d", t.pos)
		}
		p.pos++
		return p.postfix(inner)
	}
	if t.kind == "num" {
		p.pos++
		f, err := strconv.ParseFloat(t.text, 64)
		if err != nil {
			return nil, fmt.Errorf("bad number %q", t.text)
		}
		return &node{kind: nLit, val: f}, nil
	}
	if t.kind == "str" {
		p.pos++
		return &node{kind: nLit, val: t.text}, nil
	}
	if t.kind == "ident" {
		p.pos++
		switch strings.ToLower(t.text) {
		case "true":
			return &node{kind: nLit, val: true}, nil
		case "false":
			return &node{kind: nLit, val: false}, nil
		case "null":
			return &node{kind: nLit, val: nil}, nil
		}
		// function call?
		if p.pos < len(p.tokens) && p.tokens[p.pos].text == "(" && p.tokens[p.pos].kind == "op" {
			return p.parseCall(t.text)
		}
		return p.postfix(&node{kind: nPath, val: t.text})
	}
	return nil, fmt.Errorf("unexpected token %q at %d", t.text, t.pos)
}

// postfix handles .ident and [key] after a path root.
func (p *parser) postfix(base *node) (*node, error) {
	for p.pos < len(p.tokens) {
		t := p.tokens[p.pos]
		if t.kind == "op" && t.text == "." {
			p.pos++
			if p.pos >= len(p.tokens) || p.tokens[p.pos].kind != "ident" {
				return nil, fmt.Errorf("expected identifier after '.'")
			}
			base = &node{kind: nPath, val: p.tokens[p.pos].text, left: base}
			p.pos++
		} else if t.kind == "op" && t.text == "[" {
			p.pos++
			if p.pos >= len(p.tokens) {
				return nil, fmt.Errorf("unexpected end after '['")
			}
			kt := p.tokens[p.pos]
			var key any
			switch kt.kind {
			case "str":
				key = kt.text
			case "num":
				f, _ := strconv.ParseFloat(kt.text, 64)
				key = f
			default:
				return nil, fmt.Errorf("expected string or number in []")
			}
			p.pos++
			if p.pos >= len(p.tokens) || p.tokens[p.pos].text != "]" {
				return nil, fmt.Errorf("missing ]")
			}
			p.pos++
			base = &node{kind: nPath, val: key, left: base}
		} else {
			return base, nil
		}
	}
	return base, nil
}

func (p *parser) parseCall(name string) (*node, error) {
	p.pos++ // consume '('
	var args []*node
	if p.pos < len(p.tokens) && p.tokens[p.pos].text == ")" {
		p.pos++
	} else {
		for {
			arg, err := p.parseExpr(0)
			if err != nil {
				return nil, err
			}
			args = append(args, arg)
			if p.pos < len(p.tokens) && p.tokens[p.pos].text == "," {
				p.pos++
				continue
			}
			break
		}
		if p.pos >= len(p.tokens) || p.tokens[p.pos].text != ")" {
			return nil, fmt.Errorf("missing ) after arguments to %s()", name)
		}
		p.pos++
	}
	return &node{kind: nCall, op: strings.ToLower(name), args: args}, nil
}

// ---- evaluation ----

func evalNode(nd *node, ctx map[string]any) (any, error) {
	switch nd.kind {
	case nLit:
		return nd.val, nil
	case nPath:
		return evalPath(nd, ctx)
	case nUnary:
		v, err := evalNode(nd.args[0], ctx)
		if err != nil {
			return nil, err
		}
		return !truthy(v), nil
	case nCall:
		return evalCall(nd, ctx)
	case nBinary:
		return evalBinary(nd, ctx)
	}
	return nil, fmt.Errorf("unknown node kind %d", nd.kind)
}

func evalPath(nd *node, ctx map[string]any) (any, error) {
	// Walk segments from root.
	var segments []any
	cur := nd
	for cur != nil && cur.kind == nPath {
		segments = append(segments, cur.val)
		cur = cur.left
	}
	// cur should be nil (path root is the outermost nPath with left==nil chain)
	var curVal any = ctx
	for i := len(segments) - 1; i >= 0; i-- {
		key := segments[i]
		switch k := key.(type) {
		case string:
			m, ok := curVal.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("cannot access %q on non-object", k)
			}
			v, ok := m[k]
			if !ok {
				return nil, fmt.Errorf("unknown path element %q", k)
			}
			curVal = v
		case float64:
			list, ok := curVal.([]any)
			if !ok {
				return nil, fmt.Errorf("cannot index non-list with number")
			}
			idx := int(k)
			if idx < 0 || idx >= len(list) {
				return nil, fmt.Errorf("index %d out of range", idx)
			}
			curVal = list[idx]
		default:
			return nil, fmt.Errorf("invalid path segment")
		}
	}
	return curVal, nil
}

func evalBinary(nd *node, ctx map[string]any) (any, error) {
	switch nd.op {
	case "||":
		l, err := evalNode(nd.left, ctx)
		if err != nil {
			return nil, err
		}
		if truthy(l) {
			return true, nil
		}
		r, err := evalNode(nd.right, ctx)
		if err != nil {
			return nil, err
		}
		return truthy(r), nil
	case "&&":
		l, err := evalNode(nd.left, ctx)
		if err != nil {
			return nil, err
		}
		if !truthy(l) {
			return false, nil
		}
		r, err := evalNode(nd.right, ctx)
		if err != nil {
			return nil, err
		}
		return truthy(r), nil
	}

	l, err := evalNode(nd.left, ctx)
	if err != nil {
		return nil, err
	}
	r, err := evalNode(nd.right, ctx)
	if err != nil {
		return nil, err
	}
	switch nd.op {
	case "==":
		return equal(l, r), nil
	case "!=":
		return !equal(l, r), nil
	}
	lf, lok := toFloat(l)
	rf, rok := toFloat(r)
	if !lok || !rok {
		return nil, fmt.Errorf("operator %s requires numbers (got %T / %T)", nd.op, l, r)
	}
	switch nd.op {
	case ">":
		return lf > rf, nil
	case "<":
		return lf < rf, nil
	case ">=":
		return lf >= rf, nil
	case "<=":
		return lf <= rf, nil
	}
	return nil, fmt.Errorf("unknown operator %s", nd.op)
}

func equal(a, b any) bool {
	af, aok := toFloat(a)
	bf, bok := toFloat(b)
	if aok && bok {
		return af == bf
	}
	return toString(a) == toString(b)
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	}
	return 0, false
}

func evalCall(nd *node, ctx map[string]any) (any, error) {
	switch nd.op {
	case "len":
		if len(nd.args) != 1 {
			return nil, fmt.Errorf("len() takes 1 argument")
		}
		v, err := evalNode(nd.args[0], ctx)
		if err != nil {
			return nil, err
		}
		switch t := v.(type) {
		case string:
			return float64(len(t)), nil
		case []any:
			return float64(len(t)), nil
		case map[string]any:
			return float64(len(t)), nil
		}
		return nil, fmt.Errorf("len() not supported for %T", v)
	case "upper", "lower":
		if len(nd.args) != 1 {
			return nil, fmt.Errorf("%s() takes 1 argument", nd.op)
		}
		v, err := evalNode(nd.args[0], ctx)
		if err != nil {
			return nil, err
		}
		s := toString(v)
		if nd.op == "upper" {
			return strings.ToUpper(s), nil
		}
		return strings.ToLower(s), nil
	case "contains":
		if len(nd.args) != 2 {
			return nil, fmt.Errorf("contains() takes 2 arguments")
		}
		v, err := evalNode(nd.args[0], ctx)
		if err != nil {
			return nil, err
		}
		needle, err := evalNode(nd.args[1], ctx)
		if err != nil {
			return nil, err
		}
		return strings.Contains(toString(v), toString(needle)), nil
	case "now":
		return float64(time.Now().Unix()), nil
	default:
		return nil, fmt.Errorf("unknown function %s() — allowlist: len, upper, lower, contains, now", nd.op)
	}
}
