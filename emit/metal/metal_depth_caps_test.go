package metal

import (
	"math"
	"strings"
	"testing"

	"m31labs.dev/selena/ir"
)

func TestNormalizeClipZForMetal(t *testing.T) {
	for _, tc := range []struct {
		gl, metal float32
	}{
		{gl: -1, metal: 0},
		{gl: 0, metal: 0.5},
		{gl: 1, metal: 1},
	} {
		if got := NormalizeClipZForMetal(tc.gl); got != tc.metal {
			t.Errorf("NormalizeClipZForMetal(%g) = %g, want %g", tc.gl, got, tc.metal)
		}
	}
}

func TestScreenDepthNormalizationIsOptIn(t *testing.T) {
	m := ir.Module{
		Kind:     ir.KindScreen,
		Fragment: ir.Stage{Output: ir.Lit{Value: 1}},
		Vertex:   ir.Stage{Output: ir.Lit{Value: 1}},
	}
	src, err := Emit(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(src, "out.position = float4(pos[vid], 0, 1);") {
		t.Fatalf("default screen output changed:\n%s", src)
	}
	if strings.Contains(src, "NormalizeClipZForMetal") {
		t.Fatal("default screen unexpectedly enabled depth normalization")
	}
}

func TestNormalizeClipZForMetalNaN(t *testing.T) {
	if got := NormalizeClipZForMetal(float32(math.NaN())); !math.IsNaN(float64(got)) {
		t.Fatalf("normalizing NaN = %g, want NaN", got)
	}
}
