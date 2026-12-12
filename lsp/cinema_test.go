package lsp

import (
	"os"
	"sort"
	"strings"
	"testing"

	"m31labs.dev/selena/materiallib"
)

// cinemaHelpers returns sorted cinema helper names from the library index.
func cinemaHelpers(t *testing.T) []string {
	t.Helper()
	var names []string
	for name, lib := range libraryIndex() {
		if lib.Module == materiallib.Module("cinema") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		t.Fatal("no cinema helpers in library index")
	}
	return names
}

func TestCinemaLibraryHoverCompletionDefinition(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	names := cinemaHelpers(t)
	helper := names[0]
	// Prefer mlWeaveAA when present: it carries useful comments.
	if _, ok := libraryIndex()["mlWeaveAA"]; ok {
		helper = "mlWeaveAA"
	}
	lib := libraryIndex()[helper]
	src := "material M {\n    param c : color = rgb(1.0, 1.0, 1.0)\n    surface(geo) -> color {\n        return " + helper + "(c)\n    }\n}\n"
	uri := "file:///tmp/m.sel"
	s := NewSession(Options{})
	s.Update(uri, src)
	pos := at(t, src, helper+"(", 0, 1)
	h := s.Hover(uri, pos)
	if h == nil {
		t.Fatalf("no hover for cinema helper %s", helper)
	}
	for _, want := range []string{
		funcSignature(lib.Decl),
		"module `cinema`",
		"selena check --modules cinema",
	} {
		if !strings.Contains(h.Contents.Value, want) {
			t.Errorf("hover lacks %q:\n%s", want, h.Contents.Value)
		}
	}
	if doc := libDocText(lib); doc != "" && !strings.Contains(h.Contents.Value, doc) {
		t.Errorf("hover lacks helper comment %q:\n%s", doc, h.Contents.Value)
	}

	// Completion in scope offers the helper once, with module + check example.
	compSrc := "material M {\n    surface(geo) -> color {\n        return " + helper[:2] + "\n    }\n}\n"
	compURI := "file:///tmp/comp.sel"
	s2 := NewSession(Options{})
	s2.Update(compURI, compSrc)
	items := s2.Completion(compURI, at(t, compSrc, "return "+helper[:2], 0, len("return "+helper[:2])))
	found := 0
	for _, it := range items {
		if it.Label == helper {
			found++
			if it.Documentation == nil || !strings.Contains(it.Documentation.Value, "selena check --modules cinema") || !strings.Contains(it.Documentation.Value, "cinema") {
				t.Errorf("completion doc for %s lacks cinema check example: %+v", helper, it.Documentation)
			}
			if doc := libDocText(lib); doc != "" && !strings.Contains(it.Documentation.Value, doc) {
				t.Errorf("completion doc lacks helper comment %q", doc)
			}
		}
	}
	if found != 1 {
		t.Errorf("completion offers %s %d times, want 1", helper, found)
	}

	// Definition jumps to cinema.sel at the fn declaration.
	locs := s.Definition(uri, pos)
	if len(locs) != 1 || !strings.HasSuffix(locs[0].URI, "/selena/materiallib/cinema.sel") {
		t.Fatalf("cinema definition = %+v", locs)
	}
	data, err := os.ReadFile(strings.TrimPrefix(locs[0].URI, "file://"))
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Split(string(data), "\n")[locs[0].Range.Start.Line]
	if !strings.Contains(line, "fn "+helper+"(") {
		t.Fatalf("definition line = %q, want fn %s(", line, helper)
	}
}

func TestCinemaHelperShadowedByUserFn(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	names := cinemaHelpers(t)
	helper := names[0]
	src := "// mine\nfn " + helper + "(x: float) -> float { return x }\nmaterial M {\n    surface(geo) -> color {\n        return rgb(" + helper + "(1.0), 0.0, 0.0)\n    }\n}\n"
	uri := "file:///tmp/m.sel"
	s := NewSession(Options{})
	s.Update(uri, src)
	h := s.Hover(uri, at(t, src, helper+"(1.0", 0, 1))
	if h == nil || !strings.Contains(h.Contents.Value, "mine") || strings.Contains(h.Contents.Value, "selena check --modules cinema") {
		t.Fatalf("shadow hover = %+v, want own fn doc only", h)
	}
	locs := s.Definition(uri, at(t, src, helper+"(1.0", 0, 1))
	if len(locs) != 1 || locs[0].URI != uri {
		t.Fatalf("shadow definition = %+v, want same file", locs)
	}
	// Complete after the typed helper name inside the call.
	items := s.Completion(uri, at(t, src, helper+"(1.0", 0, len(helper)))
	count := 0
	for _, it := range items {
		if it.Label == helper {
			count++
			if it.Documentation != nil && strings.Contains(it.Documentation.Value, "selena check --modules cinema") {
				t.Errorf("shadowed completion carries library doc: %+v", it.Documentation)
			}
		}
	}
	if count != 1 {
		t.Errorf("shadowed helper completion count = %d, want 1 (user fn)", count)
	}
	_ = items
}
