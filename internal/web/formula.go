package web

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"math/big"
	"regexp"
	"strings"
)

var errFormula = errors.New("invalid journal formula")
var decimalLiteral = regexp.MustCompile("^[0-9]+([.][0-9]+)?$")

// Parse only arithmetic expressions. Never evaluate calls, selectors or Go code.
func arithmetic(expr string, vars map[string]string) (*big.Rat, error) {
	tree, err := parser.ParseExpr(expr)
	if err != nil {
		return nil, errFormula
	}
	var eval func(ast.Expr) (*big.Rat, error)
	eval = func(node ast.Expr) (*big.Rat, error) {
		var value string
		switch n := node.(type) {
		case *ast.BasicLit:
			value = n.Value
		case *ast.Ident:
			value = vars[n.Name]
		case *ast.ParenExpr:
			return eval(n.X)
		case *ast.UnaryExpr:
			if n.Op == token.SUB {
				v, e := eval(n.X)
				if e == nil {
					return v.Neg(v), nil
				}
			}
		case *ast.BinaryExpr:
			a, e := eval(n.X)
			if e != nil {
				return nil, e
			}
			b, e := eval(n.Y)
			if e != nil {
				return nil, e
			}
			switch n.Op {
			case token.ADD:
				return a.Add(a, b), nil
			case token.SUB:
				return a.Sub(a, b), nil
			case token.MUL:
				return a.Mul(a, b), nil
			case token.QUO:
				if b.Sign() != 0 {
					return a.Quo(a, b), nil
				}
			case token.GTR, token.LSS, token.GEQ, token.LEQ, token.EQL, token.NEQ:
				cmp := a.Cmp(b)
				if map[token.Token]bool{token.GTR: cmp > 0, token.LSS: cmp < 0, token.GEQ: cmp >= 0, token.LEQ: cmp <= 0, token.EQL: cmp == 0, token.NEQ: cmp != 0}[n.Op] {
					return big.NewRat(1, 1), nil
				}
				return new(big.Rat), nil
			}
		}
		if !decimalLiteral.MatchString(value) {
			return nil, errFormula
		}
		v, ok := new(big.Rat).SetString(value)
		if !ok {
			return nil, errFormula
		}
		return v, nil
	}
	return eval(tree)
}

func formula(expr string, vars map[string]string) (string, error) {
	expr = strings.TrimSpace(expr)
	if len(expr) > 255 {
		return "", errFormula
	}
	if expr == "" || strings.EqualFold(expr, "amount") {
		expr = "amount"
	}
	if val, ok := vars[expr]; ok && money.MatchString(val) {
		return val, nil
	}
	for strings.Contains(expr, "?") {
		i := strings.Index(expr, "?")
		start := strings.LastIndex(expr[:i], "(") + 1
		end := strings.Index(expr[i:], ")")
		if end < 0 {
			end = len(expr)
		} else {
			end += i
		}
		test, err := arithmetic(expr[start:i], vars)
		if err != nil {
			return "", err
		}
		yes, no, ok := strings.Cut(expr[i+1:end], ":")
		if !ok {
			return "", errFormula
		}
		if test.Sign() == 0 {
			yes = no
		}
		expr = expr[:start] + "(" + yes + ")" + expr[end:]
	}
	v, e := arithmetic(expr, vars)
	if e != nil {
		return "", e
	}
	return v.FloatString(0), nil
}
