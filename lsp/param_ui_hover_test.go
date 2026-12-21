package lsp

import (
	"strings"
	"testing"
)

func TestFormatParamUIHover(t *testing.T) {
	for _, name := range []string{"@range", "@step", "@color", "@group", "@label", "@preset"} {
		doc := FormatParamUIHover(name)
		if !strings.Contains(doc, name) || !strings.HasPrefix(doc, "### ") {
			t.Errorf("hover for %s = %q", name, doc)
		}
	}
	if got := FormatParamUIHover("@range(0, 1)"); !strings.Contains(got, "inclusive minimum and maximum") {
		t.Errorf("range hover missing guidance: %q", got)
	}
	if got := FormatParamUIHover("mlCurlNoise3D"); !strings.Contains(got, "curl noise") {
		t.Errorf("creative stdlib hover missing docs: %q", got)
	}
	if got := FormatParamUIHover("unmodified caller documentation"); got != "unmodified caller documentation" {
		t.Errorf("unknown doc = %q", got)
	}
}

func TestCreativeStdlibCompletions(t *testing.T) {
	items := CreativeStdlibCompletions()
	byName := make(map[string]CompletionItem, len(items))
	for _, item := range items {
		if _, exists := byName[item.Label]; exists {
			t.Errorf("duplicate completion %q", item.Label)
		}
		byName[item.Label] = item
		if item.Documentation == nil || item.Documentation.Kind != "markdown" || item.Documentation.Value == "" {
			t.Errorf("completion %q has no Markdown documentation: %+v", item.Label, item)
		}
	}
	for _, name := range []string{"@range", "@color", "@step", "@group", "@label", "@preset"} {
		item, ok := byName[name]
		if !ok || item.Kind != CompletionKeyword || item.InsertText == "" {
			t.Errorf("annotation completion %q missing or incomplete: %+v", name, item)
		}
	}
	creative := []string{
		"mlSimplex3D", "mlCurlNoise3D", "mlVoronoi3D", "mlVoronoiEdge", "mlDomainWarpFBM",
		"mlProceduralCaustics", "mlSDFSmoothUnion", "mlToonShade", "mlHologramShade",
		"mlStudioSoftboxEnv", "mlSunsetDomeEnv", "mlCyberNeonEnv", "mlGalleryRoomEnv",
	}
	for _, name := range creative {
		item, ok := byName[name]
		if !ok || item.Kind != CompletionFunction || item.Detail == "" || !strings.Contains(item.InsertText, name) {
			t.Errorf("creative completion %q missing or incomplete: %+v", name, item)
		}
	}
}
