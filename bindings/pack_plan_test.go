package bindings_test

import (
	"bytes"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/bindings"
)

func TestPackPlanMatchesPackUniformsAndZeroAllocs(t *testing.T) {
	src := []byte(`material PackProbe {
param tint : color = rgb(0.25, 0.5, 0.75)
param scale : float = 2.5
param offset : vec2 = vec2f(0.1, 0.9)
param xform : mat4
surface(geo) -> color { return tint * scale * (offset.x + (xform * vec4f(geo.position, 1.0)).x) }
}`)
	res, err := selena.Compile(src, selena.CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := bindings.NewPackPlan(res.Layout)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Size() != res.Layout.UniformBlock.Size {
		t.Fatalf("plan.Size() = %d, want %d", plan.Size(), res.Layout.UniformBlock.Size)
	}
	vals := map[string]any{
		"mvp":          []float32{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1},
		"normalMatrix": []float32{1, 0, 0, 0, 1, 0, 0, 0, 1},
		"tint":         []float32{0.8, 0.3, 0.1},
		"scale":        float32(3.0),
		"offset":       []float32{0.2, 0.4},
		"xform":        []float32{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1},
	}
	want, err := bindings.PackUniformsWithDefaults(res.Layout, vals)
	if err != nil {
		t.Fatal(err)
	}
	dst := make([]byte, plan.Size())
	if err := plan.PackInto(dst, vals, true); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(dst, want) {
		t.Fatalf("PackInto mismatch:\ngot  %x\nwant %x", dst, want)
	}
	if err := plan.Validate(vals, true); err != nil {
		t.Fatal(err)
	}
	if err := plan.PackInto(make([]byte, plan.Size()-1), vals, true); err == nil {
		t.Fatal("expected error for undersized destination buffer")
	}
	allocs := testing.AllocsPerRun(50, func() {
		_ = plan.PackInto(dst, vals, true)
	})
	if allocs > 0 {
		t.Fatalf("PackInto allocated %.1f times per run, want 0", allocs)
	}
}
