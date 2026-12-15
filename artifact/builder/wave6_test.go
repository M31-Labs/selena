package builder_test

import (
	"errors"
	"testing"

	"m31labs.dev/selena/artifact/builder"
)

func TestWave6ArtifactBuilderOptimizeRoundTrip(t *testing.T) {
	src := []byte(`material Wave6Opt {
param a : float = 1.5
surface(geo) -> color {
	let v = vec3f(geo.uv.x * a, dpdx(geo.uv).x, dpdy(geo.uv).y)
	return rgb(v.x, a * 0.5, 0.0)
}}`)
	file, err := builder.Build(src, builder.Options{Path: "wave6.sel", Optimize: true})
	if err != nil {
		t.Fatalf("builder.Build Optimize=true: %v", err)
	}
	if !file.Options.Optimize {
		t.Fatal("expected file.Options.Optimize to be true")
	}
	if err := builder.Check(file, src); err != nil {
		t.Fatalf("builder.Check Optimize=true round-trip failed: %v", err)
	}
	stale := append(append([]byte(nil), src...), '\n')
	if err := builder.Check(file, stale); !errors.Is(err, builder.ErrStale) {
		t.Fatalf("expected ErrStale on modified source, got %v", err)
	}
}
