package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/bindings"
)

const surfaceV1Source = `material Wet {
    param albedo : texture2d
    param wet : float = 0.0
    surface(geo) -> Surface {
        let s = pbr(sample(albedo, geo.uv).rgb, 0.85, 0.0)
        return withRoughness(s, mix(s.roughness, 0.2, wet))
    }
}`

const surfaceV2Source = `material Wet2 {
    param albedo : texture2d
    param wet : float = 0.0
    surface(geo) -> Surface {
        let s = pbr(sample(albedo, geo.uv).rgb, 0.85, 0.0)
        return withSheenColor(withRoughness(s, mix(s.roughness, 0.2, wet)), rgb(1.0, 0.5, 0.25))
    }
}`

func compileSurface(t *testing.T, src string) selena.Result {
	t.Helper()
	res, err := selena.Compile([]byte(src), selena.CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Layout.Kind != bindings.SurfaceKindSurface {
		t.Fatalf("kind = %q, want surface", res.Layout.Kind)
	}
	// Default targets for a surface material are exactly WGSL and GLES.
	if len(res.Artifacts) != 2 {
		t.Fatalf("artifacts = %d, want 2 default (wgsl,gles): %+v", len(res.Artifacts), res.Artifacts)
	}
	if _, ok := res.Artifact(selena.TargetWGSL); !ok {
		t.Fatal("missing default WGSL artifact")
	}
	if _, ok := res.Artifact(selena.TargetGLES); !ok {
		t.Fatal("missing default GLES artifact")
	}
	if len(res.Layout.Textures) != 1 {
		t.Fatalf("textures = %d, want 1", len(res.Layout.Textures))
	}
	return res
}

func checkSurfaceManifest(t *testing.T, name, src string, wantVersion int) selena.Result {
	t.Helper()
	res := compileSurface(t, src)
	if res.Layout.Surface == nil {
		t.Fatal("missing surface hook descriptor")
	}
	if got := res.Layout.Surface.Version; got != wantVersion {
		t.Fatalf("%s surface version = %d, want %d (abi %s)", name, got, wantVersion, res.Layout.Surface.ABI)
	}
	hookEntry := res.Layout.Surface.Function
	if hookEntry == "" {
		hookEntry = "selenaSurface"
	}
	outDir := t.TempDir()
	manifest, err := writeShaderSources(res, outDir, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := surfaceValidationError(res, manifest); err != nil {
		t.Fatalf("%s surface validation error: %v", name, err)
	}
	seen := map[string]bool{}
	for _, e := range manifest.Sources {
		seen[string(e.Target)+"/"+e.Stage] = true
		if e.Stage == "vertex" {
			t.Fatalf("%s: surface manifest must skip absent vertex stage: %+v", name, e)
		}
		if e.Validation == nil {
			t.Fatalf("%s: missing validation for %+v", name, e)
		}
		if len(e.Validation.Entries) != 1 || e.Validation.Entries[0] != hookEntry {
			t.Fatalf("%s: entries = %v, want [%s]", name, e.Validation.Entries, hookEntry)
		}
		if !e.Validation.EntryChecked {
			t.Fatalf("%s: entry %s not checked/present in %+v", name, hookEntry, e)
		}
		raw, err := os.ReadFile(filepath.Join(outDir, e.SourceFile))
		if err != nil {
			t.Fatal(err)
		}
		// Raw output files stay untouched by harness wrapping.
		if strings.Contains(string(raw), "fragmentMain") || strings.Contains(string(raw), "void main") {
			t.Fatalf("%s: raw file %s leaked harness entry:\n%s", name, e.SourceFile, raw)
		}
		switch e.Target {
		case selena.TargetWGSL:
			art, _ := res.Artifact(selena.TargetWGSL)
			if string(raw) != art.Source {
				t.Fatalf("%s: raw WGSL file differs from artifact", name)
			}
			if !e.Validation.BuiltInChecked || e.Validation.BuiltInError != "" {
				t.Fatalf("%s: WGSL validation = %+v, want builtin-checked clean", name, e.Validation)
			}
			// External Naga runs after a successful built-in check
			// (against the harness). A missing naga is truthfully
			// skipped with no error; a present naga must pass.
			if e.Validation.ToolSkipped && e.Validation.ToolError != "" {
				t.Fatalf("%s: skipped WGSL validation carried an error: %+v", name, e.Validation)
			}
			if !e.Validation.ToolSkipped && e.Validation.ToolError != "" {
				t.Fatalf("%s: WGSL naga validation failed: %s", name, e.Validation.ToolError)
			}
		case selena.TargetGLES:
			art, _ := res.Artifact(selena.TargetGLES)
			if string(raw) != art.Fragment {
				t.Fatalf("%s: raw GLES file differs from artifact fragment", name)
			}
			// A missing glslangValidator is recorded as skipped, never as
			// a success-via-error or a failure.
			if e.Validation.ToolSkipped && e.Validation.ToolError != "" {
				t.Fatalf("%s: skipped GLES validation carried an error: %+v", name, e.Validation)
			}
			if !e.Validation.ToolSkipped && e.Validation.ToolError != "" {
				t.Fatalf("%s: GLES validation failed: %s", name, e.Validation.ToolError)
			}
		}
	}
	if !seen["wgsl/module"] || !seen["gles/fragment"] {
		t.Fatalf("%s: manifest sources = %v, want wgsl/module and gles/fragment", name, seen)
	}
	if _, err := os.Stat(filepath.Join(outDir, "gles.vertex.glsl")); !os.IsNotExist(err) {
		t.Fatalf("%s: empty GLES vertex file was written", name)
	}
	return res
}

func TestSurfaceValidationV1(t *testing.T) {
	// Omitted --target stays the default (nil => WGSL,GLES in Compile).
	if targets, err := selectedTargets(""); err != nil || targets != nil {
		t.Fatalf("selectedTargets(\"\") = %v, %v; want nil, nil (default WGSL,GLES)", targets, err)
	}
	checkSurfaceManifest(t, "v1", surfaceV1Source, 0)
}

func TestSurfaceValidationV2(t *testing.T) {
	checkSurfaceManifest(t, "v2", surfaceV2Source, 2)
}

func TestSurfaceValidationInvalidSourceFailsAfterManifest(t *testing.T) {
	res := compileSurface(t, surfaceV1Source)
	// Corrupt the WGSL hook after compilation: still names the entry, but
	// the harness-wrapped validation must genuinely fail.
	for i := range res.Artifacts {
		if res.Artifacts[i].Target == selena.TargetWGSL {
			res.Artifacts[i].Source += "\nfn selenaSurfaceBroken( { nope }\n"
		}
	}
	bundleDir := t.TempDir()
	err := writeCompileBundle(bundleDir, resolvedProgram{}, res, true)
	if err == nil {
		t.Fatal("writeCompileBundle succeeded, want validation error for invalid surface source")
	}
	if !strings.Contains(err.Error(), "validate surface shader") {
		t.Fatalf("error = %v, want surface validation error", err)
	}
	// Manifest is written before the error is returned.
	if _, statErr := os.Stat(filepath.Join(bundleDir, "manifest.json")); statErr != nil {
		t.Fatalf("bundle manifest not written before validation error: %v", statErr)
	}
	data, readErr := os.ReadFile(filepath.Join(bundleDir, "shaders", "wgsl.wgsl"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if strings.Contains(string(data), "fragmentMain") {
		t.Fatalf("raw bundle WGSL leaked harness:\n%s", data)
	}
}

func TestSurfaceValidationInvalidHookDirect(t *testing.T) {
	res := compileSurface(t, surfaceV1Source)
	v := validateSurfaceShaderSource(res, selena.TargetWGSL, "fn selenaSurface( { broken syntax !!!")
	if len(v.Entries) != 1 || v.Entries[0] != "selenaSurface" || !v.EntryChecked {
		t.Fatalf("validation entries = %+v, want selenaSurface checked in raw hook", v)
	}
	if v.BuiltInError == "" {
		t.Fatal("invalid hook passed builtin WGSL validation")
	}
	// Built-in failure short-circuits before Naga, as in the generic path.
	if v.ToolError != v.BuiltInError {
		t.Fatalf("invalid hook ToolError = %q, want built-in %q", v.ToolError, v.BuiltInError)
	}
	manifest := shaderManifest{Sources: []shaderEntry{{Target: selena.TargetWGSL, Stage: "module", Validation: v}}}
	if err := surfaceValidationError(res, manifest); err == nil {
		t.Fatal("surfaceValidationError succeeded for invalid hook")
	}
}
