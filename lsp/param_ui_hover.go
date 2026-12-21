package lsp

import (
	"fmt"
	"strings"
)

type paramUIDoc struct {
	signature   string
	description string
}

var paramUIAnnotationDocs = map[string]paramUIDoc{
	"@range":  {"@range(min, max)", "Constrains a numeric parameter to an inclusive minimum and maximum in an editor control."},
	"@step":   {"@step(amount)", "Sets the increment used when adjusting a numeric parameter."},
	"@color":  {"@color", "Marks a parameter as a color picker control."},
	"@group":  {"@group(\"name\")", "Places this parameter in the named UI group."},
	"@label":  {"@label(\"text\")", "Overrides the parameter's displayed label."},
	"@preset": {"@preset(\"name\", key=value, ...)", "Declares or contributes values to a named parameter preset."},
}

var creativeStdlibDocs = []struct {
	name        string
	signature   string
	description string
}{
	{"mlSimplex3D", "mlSimplex3D(p: vec3) -> float", "Three-dimensional simplex noise."},
	{"mlCurlNoise3D", "mlCurlNoise3D(p: vec3) -> vec3", "Three-dimensional curl noise, useful for divergence-free flow fields."},
	{"mlVoronoi3D", "mlVoronoi3D(p: vec3) -> float", "Three-dimensional Voronoi cell distance."},
	{"mlVoronoiEdge", "mlVoronoiEdge(p: vec3) -> float", "Distance to a three-dimensional Voronoi cell edge."},
	{"mlDomainWarpFBM", "mlDomainWarpFBM(p: vec3) -> vec3", "Fractal Brownian motion domain warp for layered procedural patterns."},
	{"mlProceduralCaustics", "mlProceduralCaustics(p: vec3, time: float) -> float", "Procedural animated caustic intensity."},
	{"mlSDFSmoothUnion", "mlSDFSmoothUnion(a: float, b: float, k: float) -> float", "Smoothly unions two signed-distance values with blend width k."},
	{"mlToonShade", "mlToonShade(color: vec3, normal: vec3, lightDir: vec3) -> vec3", "Quantized toon lighting for a surface color and light direction."},
	{"mlHologramShade", "mlHologramShade(color: vec3, viewDir: vec3, normal: vec3, time: float) -> vec3", "Holographic color treatment with view-dependent and animated detail."},
	{"mlStudioSoftboxEnv", "mlStudioSoftboxEnv(direction: vec3) -> vec3", "Studio softbox environment lighting for a direction."},
	{"mlSunsetDomeEnv", "mlSunsetDomeEnv(direction: vec3) -> vec3", "Warm sunset-dome environment lighting for a direction."},
	{"mlCyberNeonEnv", "mlCyberNeonEnv(direction: vec3) -> vec3", "High-contrast neon environment lighting for a direction."},
	{"mlGalleryRoomEnv", "mlGalleryRoomEnv(direction: vec3) -> vec3", "Gallery-room environment lighting for a direction."},
}

// FormatParamUIHover formats documentation for a UI annotation or creative
// standard-library function as Markdown. Unknown documentation text is returned
// unchanged so callers can also pass through a preformatted description.
func FormatParamUIHover(doc string) string {
	key := strings.TrimSpace(doc)
	if i := strings.IndexByte(key, '('); i >= 0 {
		key = strings.TrimSpace(key[:i])
	}
	key = strings.Trim(key, "` ")
	if !strings.HasPrefix(key, "@") && paramUIAnnotationDocs["@"+key].signature != "" {
		key = "@" + key
	}
	if annotation, ok := paramUIAnnotationDocs[key]; ok {
		return fmt.Sprintf("### `%s`\n\n%s", annotation.signature, annotation.description)
	}
	for _, item := range creativeStdlibDocs {
		if item.name == key {
			return fmt.Sprintf("### `%s`\n\n%s", item.signature, item.description)
		}
	}
	return doc
}

// CreativeStdlibCompletions returns annotations and creative beauty stdlib
// functions with Markdown documentation and snippets. Items use the same
// protocol type as the rest of the language server.
func CreativeStdlibCompletions() []CompletionItem {
	items := make([]CompletionItem, 0, len(paramUIAnnotationDocs)+len(creativeStdlibDocs))
	annotationNames := []string{"@range", "@color", "@step", "@group", "@label", "@preset"}
	for _, name := range annotationNames {
		doc := paramUIAnnotationDocs[name]
		insert := doc.signature
		if name == "@color" {
			insert = "@color"
		} else {
			insert = strings.ReplaceAll(insert, "min", "${1:min}")
			insert = strings.ReplaceAll(insert, "max", "${2:max}")
			insert = strings.ReplaceAll(insert, "amount", "${1:step}")
			insert = strings.ReplaceAll(insert, "\"name\"", "\"${1:name}\"")
			insert = strings.ReplaceAll(insert, "\"text\"", "\"${1:text}\"")
			insert = strings.ReplaceAll(insert, "key=value", "${2:key}=${3:value}")
		}
		items = append(items, CompletionItem{
			Label: name, Kind: CompletionKeyword, Detail: doc.signature,
			Documentation: ptrMarkdown(FormatParamUIHover(name)), InsertText: insert,
		})
	}
	for _, doc := range creativeStdlibDocs {
		items = append(items, CompletionItem{
			Label: doc.name, Kind: CompletionFunction, Detail: doc.signature,
			Documentation: ptrMarkdown(FormatParamUIHover(doc.name)), InsertText: doc.name + "(${1})",
		})
	}
	return items
}

func ptrMarkdown(value string) *MarkupContent {
	content := markdown(value)
	return &content
}
