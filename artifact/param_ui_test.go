package artifact

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseParamUIMetadata(t *testing.T) {
	source := []byte(`material Studio {
    // @range(0, 1) @step(0.05)
    // @group("Lighting")
    // @label("Light intensity")
    param intensity : float = 0.7

    // @color
    // @preset("Warm", intensity=0.8, tint=rgb(1.0, 0.5, 0.2))
    param tint : color // @label("Tint")
    // @preset("Warm", roughness=0.25)
    param roughness : float = 0.5
}
`)

	schema, err := ParseParamUIMetadata(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(schema.Controls) != 3 {
		t.Fatalf("got %d controls, want 3: %+v", len(schema.Controls), schema.Controls)
	}
	intensity := schema.Controls[0]
	if intensity.Material != "Studio" || intensity.Name != "intensity" || intensity.Type != "float" {
		t.Fatalf("unexpected param identity: %+v", intensity)
	}
	if !intensity.HasRange || intensity.Min != 0 || intensity.Max != 1 || !intensity.HasStep || intensity.Step != 0.05 {
		t.Errorf("range/step not parsed: %+v", intensity)
	}
	if intensity.Group != "Lighting" || intensity.Label != "Light intensity" {
		t.Errorf("group/label not parsed: %+v", intensity)
	}
	tint := schema.Controls[1]
	if !tint.Color || tint.Label != "Tint" || tint.Name != "tint" {
		t.Errorf("color/trailing label not parsed: %+v", tint)
	}
	if len(schema.Presets) != 1 || schema.Presets[0].Name != "Warm" {
		t.Fatalf("presets = %+v, want merged Warm preset", schema.Presets)
	}
	preset := schema.Presets[0]
	if preset.Values["intensity"] != float64(0.8) || preset.Values["roughness"] != float64(0.25) || preset.Values["tint"] != "rgb(1.0, 0.5, 0.2)" {
		t.Errorf("preset values were not parsed/merged: %#v", preset.Values)
	}
	if len(tint.Presets) != 1 || tint.Presets[0] != "Warm" || len(schema.Controls[2].Presets) != 1 {
		t.Errorf("preset references missing from controls: %+v", schema.Controls)
	}
}

func TestParseParamUIMetadataDoesNotAttachAcrossBlankOrCode(t *testing.T) {
	source := []byte(`// @color

material Plain {
    // @group("Nope")
    let ignored = 1
    param value : float
}
`)
	schema, err := ParseParamUIMetadata(source)
	if err != nil {
		t.Fatal(err)
	}
	if len(schema.Controls) != 1 {
		t.Fatalf("controls = %+v", schema.Controls)
	}
	if schema.Controls[0].Color || schema.Controls[0].Group != "" {
		t.Errorf("orphan annotations unexpectedly attached: %+v", schema.Controls[0])
	}
}

func TestParseParamUIMetadataRejectsInvalidAnnotations(t *testing.T) {
	for _, source := range []string{
		"// @range(2, 1)\nparam x : float\n",
		"// @step(0)\nparam x : float\n",
		"// @label(unquoted)\nparam x : float\n",
		"// @preset(\"P\", notAnAssignment)\nparam x : float\n",
		"// @range(0, 1\nparam x : float\n",
	} {
		if _, err := ParseParamUIMetadata([]byte(source)); err == nil {
			t.Errorf("ParseParamUIMetadata(%q) succeeded, want an error", source)
		}
	}
}

func TestAttachParamUIMetadataKeepsManifest(t *testing.T) {
	manifest := PipelineManifest{Version: 1, Entries: []PipelineManifestEntry{}}
	got := AttachParamUIMetadata(manifest, []byte("// @color\nparam tint : color\n"))
	if got.Manifest.Version != manifest.Version || len(got.Manifest.Entries) != 0 {
		t.Fatalf("manifest changed: %+v", got.Manifest)
	}
	if len(got.ParamUI.Controls) != 1 || !got.ParamUI.Controls[0].Color {
		t.Fatalf("UI metadata missing: %+v", got.ParamUI)
	}
	encoded, err := json.Marshal(got)
	if err != nil || !strings.Contains(string(encoded), `"paramUI"`) {
		t.Errorf("annotated manifest JSON = %s, err %v", encoded, err)
	}
}

func TestExportPresetFormatsDeterministically(t *testing.T) {
	values := map[string]any{
		"zeta":  0.5,
		"tint":  "rgb(1.0, 0.5, 0.2)",
		"alpha": true,
	}
	selena := ExportPresetAsSelena("Studio", values)
	wantSelena := "// @preset(\"Studio\", alpha=true, tint=rgb(1.0, 0.5, 0.2), zeta=0.5)\n"
	if selena != wantSelena {
		t.Errorf("Selena export\n got: %q\nwant: %q", selena, wantSelena)
	}
	goSource := ExportPresetAsGo("Studio", values)
	wantGo := "var StudioPreset = map[string]any{\n\t\"alpha\": true,\n\t\"tint\": \"rgb(1.0, 0.5, 0.2)\",\n\t\"zeta\": 0.5,\n}\n"
	if goSource != wantGo {
		t.Errorf("Go export\n got: %q\nwant: %q", goSource, wantGo)
	}
	if again := ExportPresetAsGo("Studio", map[string]any{"zeta": 0.5, "alpha": true, "tint": "rgb(1.0, 0.5, 0.2)"}); again != goSource {
		t.Errorf("Go export depends on map insertion order:\n%s\n%s", goSource, again)
	}
}

func TestExportPresetAsGoSanitizesMaterialIdentifier(t *testing.T) {
	got := ExportPresetAsGo("4 fancy-name", map[string]any{})
	if !strings.HasPrefix(got, "var _4_fancy_namePreset = map[string]any{") {
		t.Fatalf("unexpected generated declaration: %q", got)
	}
}
