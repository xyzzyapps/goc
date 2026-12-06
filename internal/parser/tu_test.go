package parser

import (
	"testing"

	"goc/internal/lexer"
)

func TestMangleTUStaticsRespectsShadowingAndFields(t *testing.T) {
	src := `
struct S { int helper; };
static int counter = 10;
static int helper(int x) { return x + counter; }
int pub(struct S *s, int counter) {
    return helper(counter) + s->helper;
}
`
	p := New(lexer.New(src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	MangleTUStatics(prog.Decls, "__tu1_")

	var foundCounter, foundHelper, foundPub bool
	for _, d := range prog.Decls {
		switch n := d.(type) {
		case *GlobalDecl:
			if n.Name == "__tu1_counter" {
				foundCounter = true
			}
		case *FunctionDecl:
			switch n.Name {
			case "__tu1_helper":
				foundHelper = true
			case "pub":
				foundPub = true
				ret := n.Body.Items[0].Stmt.(*ReturnStmt)
				bin := ret.Expr.(*BinaryExpr)
				call := bin.Left.(*CallExpr)
				if call.Func.(*IdentExpr).Name != "__tu1_helper" {
					t.Fatalf("expected __tu1_helper call, got %v", call.Func)
				}
				// Parameter 'counter' shadows static 'counter'
				if call.Args[0].(*IdentExpr).Name != "counter" {
					t.Fatalf("shadowed param counter was wrongly mangled to %v", call.Args[0])
				}
				// Field 's->helper' must not be mangled
				field := bin.Right.(*BinaryExpr).Right.(*IdentExpr).Name
				if field != "helper" {
					t.Fatalf("field s->helper was wrongly mangled to %q", field)
				}
			}
		}
	}
	if !foundCounter || !foundHelper || !foundPub {
		t.Fatalf("missing decls: counter=%v helper=%v pub=%v", foundCounter, foundHelper, foundPub)
	}
}
