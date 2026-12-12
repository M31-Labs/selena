package lsp

import (
	"slices"
	"testing"
)

func TestLoopCompletionScope(t *testing.T) {
	src := `material Loop {
 surface(geo) -> color {
 var total = 0.0
 for (var k = 0i; k < 4i; k += 1i) {
 if (k == 2i) {
 let hidden = 0.5
 /* } */
 total += hidden
 continue
 } else {
 total += 1.0
 }
 }
 total *= 0.25
 return rgb(total, total, total)
 }
 }`
	_, ds := open(t, src)
	if len(ds) > 0 {
		t.Fatal(ds)
	}
	for _, tc := range []struct {
		where           string
		counter, hidden bool
	}{{"/* } */\n total += ", true, true}, {"} else {\n total += ", true, false}, {"total *=", false, false}} {
		choices := completionLabels(t, src, tc.where, 0)
		if slices.Contains(choices, "k") != tc.counter || slices.Contains(choices, "hidden") != tc.hidden || !slices.Contains(choices, "continue") {
			t.Errorf("wrong scope at %q, got %v", tc.where, choices)
		}
	}
}
