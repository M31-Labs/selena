package lsp

import (
	"strings"
	"testing"

	"m31labs.dev/selena/materiallib"
)

func TestFrontierLibraryHoverAndCompletion(t *testing.T) {
	cases := []struct {
		module materiallib.Module
		name   string
		want   string
	}{
		{materiallib.Module("hdr"), "mlEDRShoulder", "extended Reinhard"},
		{materiallib.Module("volumetrics"), "mlPhaseHenyeyGreenstein", "Henyey-Greenstein"},
		{materiallib.Module("splats"), "mlSplatGaussian", "Gaussian"},
		{materiallib.Module("hair"), "mlHairMarschner", "Marschner"},
	}
	for _, tc := range cases {
		t.Run(string(tc.module), func(t *testing.T) {
			src := "material M {\n surface(geo) -> color {\n  return " + tc.name + "(0.0)\n }\n}\n"
			s := NewSession(Options{Modules: []materiallib.Module{tc.module}})
			uri := "file:///tmp/frontier.sel"
			s.Update(uri, src)
			pos := at(t, src, tc.name, 0, 2)
			hover := s.Hover(uri, pos)
			if hover == nil || !strings.Contains(hover.Contents.Value, tc.want) {
				t.Fatalf("hover for %s = %#v, want text containing %q", tc.name, hover, tc.want)
			}

			completionSrc := "material M {\n surface(geo) -> color {\n  return ml\n }\n}\n"
			s.Update(uri, completionSrc)
			items := s.Completion(uri, at(t, completionSrc, "ml", 0, 2))
			found := false
			for _, item := range items {
				if item.Label == tc.name && item.Documentation != nil && item.Documentation.Value != "" {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("completion for %s with docs missing", tc.name)
			}
		})
	}
}

func TestIRCapabilityDocsHoverAndCompletion(t *testing.T) {
	src := "material M {\n surface(geo) -> color {\n  return f16\n }\n}\n"
	s, _ := open(t, src)
	hover := s.Hover("file:///tmp/m.sel", at(t, src, "f16", 0, 1))
	if hover == nil || !strings.Contains(hover.Contents.Value, "IR capability") {
		t.Fatalf("f16 hover = %#v, want IR capability documentation", hover)
	}

	completionSrc := "material M {\n surface(geo) -> color {\n  return sub\n }\n}\n"
	s, _ = open(t, completionSrc)
	items := s.Completion("file:///tmp/m.sel", at(t, completionSrc, "sub", 0, 3))
	for _, item := range items {
		if item.Label == "subgroups" && item.Documentation != nil && strings.Contains(item.Documentation.Value, "subgroup") {
			return
		}
	}
	t.Fatal("subgroups completion with capability docs missing")
}

func TestIRCapabilityDocsCoverRequestedMetadata(t *testing.T) {
	for _, name := range []string{"f16", "subgroups", "rayQueries", "meshStages", "resourceArrays"} {
		if doc := irCapabilityDocs[name]; doc == "" {
			t.Errorf("missing IR capability/metadata docs for %q", name)
		}
	}
}
