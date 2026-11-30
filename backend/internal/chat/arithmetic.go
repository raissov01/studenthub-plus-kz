package chat

import (
	"go/ast"
	"go/parser"
	"go/token"
	"math/big"
	"regexp"
	"strings"
)

var arithmeticHead = regexp.MustCompile(`(?i)^\s*(?:(?:есепте|посчитай|вычисли|calculate|compute)\s*:?\s*)?([0-9(][0-9().+*/×÷− \t-]{0,199})(.*)$`)
var arithmeticDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$|^\d{2}-\d{3}-\d{2}-\d{2}$`)

// arithmeticAnswer handles only standalone arithmetic requests. It evaluates a small whitelist of AST nodes,
// without executing code, invoking a shell or asking the language model to guess the result.
func arithmeticAnswer(question string) (string, bool) {
	m := arithmeticHead.FindStringSubmatch(strings.TrimSpace(question))
	if m == nil {
		return "", false
	}
	expr := strings.TrimSpace(strings.NewReplacer("×", "*", "÷", "/", "−", "-").Replace(m[1]))
	tail := strings.ToLower(strings.TrimSpace(m[2]))
	if tail != "" && !strings.HasPrefix(tail, "қанша") && !strings.HasPrefix(tail, "неше") && !strings.HasPrefix(tail, "сколько") && !strings.HasPrefix(tail, "тең") && !strings.HasPrefix(tail, "тек") && !strings.HasPrefix(tail, "равно") && !strings.HasPrefix(tail, "?") && !strings.HasPrefix(tail, "=") {
		return "", false
	}
	if !strings.ContainsAny(expr, "+-*/") || arithmeticDate.MatchString(expr) {
		return "", false
	}
	tree, err := parser.ParseExpr(expr)
	if err != nil {
		return "", false
	}
	value, ok := arithmeticValue(tree, 0)
	if !ok {
		return "", false
	}
	if value.IsInt() {
		return value.Num().String(), true
	}
	// Keep exact fractions when the decimal would repeat.
	denominator := new(big.Int).Set(value.Denom())
	places := 0
	for _, factor := range []int64{2, 5} {
		power := 0
		f := big.NewInt(factor)
		for new(big.Int).Mod(denominator, f).Sign() == 0 {
			denominator.Div(denominator, f)
			power++
		}
		if power > places {
			places = power
		}
	}
	if denominator.Cmp(big.NewInt(1)) != 0 {
		return value.RatString(), true
	}
	return strings.TrimRight(strings.TrimRight(value.FloatString(places), "0"), "."), true
}

func arithmeticValue(node ast.Expr, depth int) (*big.Rat, bool) {
	if depth > 32 {
		return nil, false
	}
	switch n := node.(type) {
	case *ast.BasicLit:
		if n.Kind != token.INT && n.Kind != token.FLOAT {
			return nil, false
		}
		return new(big.Rat).SetString(n.Value)
	case *ast.ParenExpr:
		return arithmeticValue(n.X, depth+1)
	case *ast.UnaryExpr:
		x, ok := arithmeticValue(n.X, depth+1)
		if !ok {
			return nil, false
		}
		if n.Op == token.SUB {
			return x.Neg(x), true
		}
		return x, n.Op == token.ADD
	case *ast.BinaryExpr:
		x, ok := arithmeticValue(n.X, depth+1)
		if !ok {
			return nil, false
		}
		y, ok := arithmeticValue(n.Y, depth+1)
		if !ok {
			return nil, false
		}
		switch n.Op {
		case token.ADD:
			return x.Add(x, y), true
		case token.SUB:
			return x.Sub(x, y), true
		case token.MUL:
			return x.Mul(x, y), true
		case token.QUO:
			if y.Sign() != 0 {
				return x.Quo(x, y), true
			}
		}
	}
	return nil, false
}
