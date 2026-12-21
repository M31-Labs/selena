package selena

import (
	"strings"
	"testing"

	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/mslcheck"
	"m31labs.dev/selena/result"
	"m31labs.dev/selena/wgslcheck"
)

func TestCompilePBRModifierAcrossSurfaceTargets(t *testing.T) {
	spec := hir.PBRModifierSpec{
		Name:    "LayeredCoat",
		Params:  []hir.Param{{Name: "tint", Type: hir.Vec3}},
		Context: []hir.ContextField{{Name: "time", Type: hir.Float}},
		Fields: []hir.PBRModifierField{
			{Name: "albedo", Expr: "tint"},
			{Name: "roughness", Expr: "0.27"},
			{Name: "metallic", Expr: "0.1"},
			{Name: "normal", Expr: "normalize(geo.worldNormal)"},
			{Name: "emissive", Expr: "vec3f(0.0, 0.0, 0.0)"},
			{Name: "clearcoat", Expr: "0.8"},
			{Name: "transmission", Expr: "0.2"},
			{Name: "dispersion", Expr: "0.01"},
			{Name: "iridescence", Expr: "0.5"},
			{Name: "sheen", Expr: "0.3"},
		},
		DisplaceExpr: "tint * sin(time) * 0.01",
	}
	compiled, err := CompilePBRModifier(spec, result.TargetWGSL, result.TargetMetal, result.TargetGLES)
	if err != nil {
		t.Fatalf("compile PBR modifier: %v", err)
	}
	if !compiled.MotionVectorsRequired {
		t.Fatal("MotionVectorsRequired = false for time/uniform-driven displacement")
	}
	if len(compiled.Artifacts) != 3 {
		t.Fatalf("got %d artifacts, want WGSL, Metal, GLES", len(compiled.Artifacts))
	}
	for _, target := range []result.Target{result.TargetWGSL, result.TargetMetal, result.TargetGLES} {
		artifact, ok := compiled.Artifact(target)
		if !ok {
			t.Fatalf("missing %s artifact", target)
		}
		switch target {
		case result.TargetWGSL:
			if verdict := wgslcheck.Validate(artifact.Source); !verdict.OK() {
				t.Errorf("WGSL validation: %v", verdict.Err())
			}
		case result.TargetMetal:
			if _, err := mslcheck.Compile(artifact.Source); err != nil {
				t.Errorf("Metal validation: %v", err)
			}
		case result.TargetGLES:
			if strings.TrimSpace(artifact.Vertex) == "" || strings.TrimSpace(artifact.Fragment) == "" {
				t.Error("GLES emitted an empty vertex or fragment shader")
			}
		}
	}
}

func TestPBRModifierMotionVectorDetection(t *testing.T) {
	params := []hir.Param{{Name: "wind", Type: hir.Vec3}}
	context := []hir.ContextField{{Name: "elapsed", Type: hir.Float}}
	for _, tc := range []struct {
		expr string
		want bool
	}{
		{"wind * 0.2", true},
		{"sin(elapsed)", true},
		{"sin(time)", true},
		{"vec3f(0.0, 1.0, 0.0)", false},
		{"timer * 0.2", false},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			got := hir.PBRModifierMotionVectorsRequired(tc.expr, params, context)
			if got != tc.want {
				t.Fatalf("motion-vector detection = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCompilePBRModifierReportsUnsupportedGLSL(t *testing.T) {
	_, err := CompilePBRModifier(hir.PBRModifierSpec{}, result.TargetGLSL)
	if err == nil || !strings.Contains(err.Error(), "no surface hook") {
		t.Fatalf("GLSL error = %v, want explicit unsupported surface-hook error", err)
	}
}
