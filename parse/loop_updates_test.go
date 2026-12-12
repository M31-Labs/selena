package parse

import (
	"m31labs.dev/selena/hir"
	"testing"
)

func TestLoopUpdatesKeepPrecedenceAndSpans(t *testing.T) {
	src := `material Updates { surface(geo) -> color {
 var total = 2.0
 total *= 1.0 + 2.0
 for (var i = 0i; i < 4i; i += 1i) {
   if (i == 1i) { continue }
   total /= 2.0
 }
 return rgb(total, total, total)
 } }`
	m, err := Material([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	body := m.Surface.Body
	product := body[1].(hir.Assign).Value.(hir.Binary)
	if product.Op != "*" || product.R.(hir.Binary).Op != "+" || product.L.(hir.Ref).Name != "total" {
		t.Fatalf("wrong grouping: %#v", product)
	}
	loop := body[2].(hir.For)
	update := loop.PostValue.(hir.Binary)
	if update.Op != "+" || update.L.(hir.Ref).Name != "i" {
		t.Fatalf("wrong update: %#v", update)
	}
	skip := loop.Body[0].(hir.If).Then[0].(hir.Continue)
	for span, want := range map[hir.Span]string{product.Span: "total *= 1.0 + 2.0", update.Span: "i += 1i", skip.Span: "continue"} {
		if got := src[span.Start.Offset:span.End.Offset]; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestAssignmentTokensAreNotExpressions(t *testing.T) {
	for _, stmt := range []string{"let z += 1.0", "var z *= 2.0", "x + = 1.0", "x += y += 1.0", "x <<= ", "x /= / 1.0"} {
		if _, err := Material([]byte("material Bad { surface(geo) -> color { var x = 1.0 " + stmt + " return rgb(0, 0, 0) } }")); err == nil {
			t.Errorf("accepted %q", stmt)
		}
	}
}
