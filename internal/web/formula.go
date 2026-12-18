package web

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

var (
	errFormula        = errors.New("invalid journal formula")
	errFormulaSyntax  = fmt.Errorf("Invalid formula syntax: %w", errFormula)
	errFormulaValue   = fmt.Errorf("Formula evaluation error: %w", errFormula)
	formulaIdentifier = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*$`)
	decimalLiteral    = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	formulaToken      = regexp.MustCompile(`^([a-zA-Z_][a-zA-Z_0-9]*|[0-9]+(\.[0-9]+)?|>=|<=|==|!=|.)`)
)

// The grammar contains only decimal literals, identifiers, arithmetic,
// comparisons and conditional expressions. It has no callable functions.
type formulaNode struct {
	token                  string
	left, right, otherwise *formulaNode
}

type formulaParser struct{ rest, token string }

func (p *formulaParser) next() {
	p.rest = strings.TrimSpace(p.rest)
	p.token = formulaToken.FindString(p.rest)
	p.rest = p.rest[len(p.token):]
}

func unsupportedFormula(kind string) error {
	return fmt.Errorf("Unsupported expression: %s is not allowed in formulas", kind)
}

func (p *formulaParser) primary() (*formulaNode, error) {
	tok := p.token
	p.next()
	switch tok {
	case "(":
		n, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		if p.token != ")" {
			return nil, errFormulaSyntax
		}
		p.next()
		return n, nil
	case "-", "+":
		n, err := p.primary()
		if err != nil {
			return nil, err
		}
		if tok == "+" {
			return n, nil
		}
		return &formulaNode{token: "-", left: &formulaNode{token: "0"}, right: n}, nil
	case "@":
		return nil, unsupportedFormula("bean reference")
	case "#":
		return nil, unsupportedFormula("variable reference")
	case "new":
		return nil, unsupportedFormula("constructor")
	}
	if !formulaIdentifier.MatchString(tok) && !decimalLiteral.MatchString(tok) {
		return nil, errFormulaSyntax
	}
	if tok == "T" && p.token == "(" {
		return nil, unsupportedFormula("type reference")
	}
	if p.token == "(" || p.token == "." {
		return nil, unsupportedFormula("method call")
	}
	if p.token == "=" {
		return nil, unsupportedFormula("assignment")
	}
	return &formulaNode{token: tok}, nil
}

var formulaPrecedence = map[string]int{"==": 1, "!=": 1, ">": 1, "<": 1, ">=": 1, "<=": 1, "+": 2, "-": 2, "*": 3, "/": 3}

// Higher precedence binds more tightly. The conditional operator binds
// last and associates to the right.
func (p *formulaParser) expression(min int) (*formulaNode, error) {
	n, err := p.primary()
	if err != nil {
		return nil, err
	}
	for formulaPrecedence[p.token] > min {
		op := p.token
		p.next()
		right, err := p.expression(formulaPrecedence[op])
		if err != nil {
			return nil, err
		}
		n = &formulaNode{token: op, left: n, right: right}
	}
	if min == 0 && p.token == "?" {
		p.next()
		yes, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		if p.token != ":" {
			return nil, errFormulaSyntax
		}
		p.next()
		no, err := p.expression(0)
		if err != nil {
			return nil, err
		}
		n = &formulaNode{token: "?", left: n, right: yes, otherwise: no}
	}
	return n, nil
}

func parseFormula(expr string) (*formulaNode, error) {
	expr = strings.TrimSpace(expr)
	if len(expr) > 255 {
		return nil, errFormulaSyntax
	}
	if expr == "" || strings.EqualFold(expr, "amount") {
		expr = "amount"
	}
	p := formulaParser{rest: expr}
	p.next()
	n, err := p.expression(0)
	if err != nil {
		return nil, err
	}
	if p.token != "" {
		return nil, errFormulaSyntax
	}
	return n, nil
}

// Template validation must not depend on variables supplied at posting time.
func validateFormula(expr string) error {
	_, err := parseFormula(expr)
	return err
}

func (n *formulaNode) eval(vars map[string]string) (*big.Rat, error) {
	if n.left == nil {
		value := n.token
		if !decimalLiteral.MatchString(value) {
			value = vars[value]
		}
		if !decimalLiteral.MatchString(value) {
			return nil, errFormulaValue
		}
		v, ok := new(big.Rat).SetString(value)
		if !ok {
			return nil, errFormulaValue
		}
		return v, nil
	}
	a, err := n.left.eval(vars)
	if err != nil {
		return nil, err
	}
	// Parse both branches, but only resolve the selected branch.
	if n.token == "?" {
		if a.Sign() == 0 {
			return n.otherwise.eval(vars)
		}
		return n.right.eval(vars)
	}
	b, err := n.right.eval(vars)
	if err != nil {
		return nil, err
	}
	switch n.token {
	case "+":
		return a.Add(a, b), nil
	case "-":
		return a.Sub(a, b), nil
	case "*":
		return a.Mul(a, b), nil
	case "/":
		if b.Sign() == 0 {
			return nil, errFormulaValue
		}
		return a.Quo(a, b), nil
	}
	cmp := a.Cmp(b)
	if map[string]bool{">": cmp > 0, "<": cmp < 0, ">=": cmp >= 0, "<=": cmp <= 0, "==": cmp == 0, "!=": cmp != 0}[n.token] {
		return big.NewRat(1, 1), nil
	}
	return new(big.Rat), nil
}

func formula(expr string, vars map[string]string) (string, error) {
	n, err := parseFormula(expr)
	if err != nil {
		return "", err
	}
	// Only a direct variable reference preserves the original decimal scale.
	trimmed := strings.TrimSpace(expr)
	if n.left == nil && (trimmed == "" || formulaIdentifier.MatchString(trimmed)) {
		if value := vars[n.token]; decimalLiteral.MatchString(value) {
			return value, nil
		}
	}
	v, err := n.eval(vars)
	if err != nil {
		return "", err
	}
	return v.FloatString(0), nil
}

func previewFormula(expr, amount string) *string {
	value, err := formula(expr, map[string]string{"amount": amount})
	if err != nil {
		return nil
	}
	return &value
}
