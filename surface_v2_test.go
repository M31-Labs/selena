package selena

import (
	"slices"
	"strings"
	"testing"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/wgslcheck"
)

func TestSurfaceV2LobesEmitVersionedHooks(t *testing.T) {
	const source = `material Silk {
		surface(geo) -> Surface {
			let s = withSheenColor(pbr(rgb(0.5, 0.2, 0.3), 0.4, 0.1), rgb(0.8, 0.2, 0.1))
			return withAnisotropy(s, 0.6, 0.25)
		}
	}`
	res, err := Compile([]byte(source), CompileOptions{Targets: []Target{TargetWGSL, TargetGLES}})
	if err != nil {
		t.Fatal(err)
	}
	hook := res.Layout.Surface
	if hook == nil || hook.ABI != bindings.SurfaceABIv2 || hook.Version != bindings.SurfaceV2Version {
		t.Fatalf("expected a v2 hook, got %+v", hook)
	}
	for _, field := range []string{"sheenColor", "anisotropy", "anisotropyRotation"} {
		if !slices.Contains(hook.Outputs, field) {
			t.Fatalf("surface descriptor is missing %s: %v", field, hook.Outputs)
		}
	}
	webgpu, ok := res.Artifact(TargetWGSL)
	if !ok || !strings.Contains(webgpu.Source, "anisotropyRotation") {
		t.Fatal("WGSL lacks the v2 surface record")
	}
	if verdict := wgslcheck.Validate(wgsl.SurfaceHarness(webgpu.Source, 0)); !verdict.OK() {
		t.Fatal(verdict.Err())
	}
	gles, ok := res.Artifact(TargetGLES)
	if !ok || !strings.Contains(gles.Fragment, "anisotropyRotation") {
		t.Fatal("GLES lacks the v2 surface record")
	}
}
