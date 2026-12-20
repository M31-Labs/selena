package mslcheck

import (
	"runtime"
	"strings"
	"testing"
)

func TestFindIsStableAndSkipsOffDarwin(t *testing.T) {
	a, okA := Find()
	b, okB := Find()
	if a != b || okA != okB {
		t.Fatalf("Find is not stable: %+v %v, %+v %v", a, okA, b, okB)
	}
	if runtime.GOOS != "darwin" && okA {
		t.Fatalf("found a Metal compiler on %s: %+v", runtime.GOOS, a)
	}
	if okA && !strings.HasSuffix(a.Path, "/metal") {
		t.Fatalf("unexpected compiler path %q", a.Path)
	}
}

func TestCompileRejectsBadSourceOrSkips(t *testing.T) {
	good := "#include <metal_stdlib>\nusing namespace metal;\nfragment float4 fragmentMain() { return float4(1.0); }\n"
	res, err := Compile(good)
	if res.Skipped {
		t.Skip("no Metal compiler on this host")
	}
	if err != nil {
		t.Fatalf("valid MSL rejected: %v", err)
	}
	if _, err := Compile("fragment float4 fragmentMain() { return nope; }\n"); err == nil {
		t.Fatal("invalid MSL accepted")
	}
}

func TestValidateMetalCapabilities(t *testing.T) {
	valid := `#include <metal_stdlib>
using namespace metal;
half scalar; half2 v2; half3 v3; half4 v4;
array<texture2d<float>, 4> images;
raytracing::intersector<triangle_data> query;
[[mesh]] [[object]] [[max_vertex_count(64)]] [[max_primitive_count(126)]] [[max_total_threads_per_threadgroup(32)]] [[topology("triangle")]]
void kernel() { half x = simd_sum(scalar); x = simd_shuffle(x, 1); x = simd_broadcast(x, 0); }
`
	if err := validateCapabilities(valid); err != nil {
		t.Fatalf("valid capability source rejected: %v", err)
	}
}

func TestCompileRejectsMalformedCapabilityWithoutToolchain(t *testing.T) {
	res, err := Compile("void f() { simd_sum(); }\n")
	if err == nil || !strings.Contains(err.Error(), "simd_sum requires 1 argument") {
		t.Fatalf("Compile malformed capability = %+v, %v", res, err)
	}
	if res.Skipped {
		t.Fatal("malformed capabilities must be diagnosed before toolchain skip")
	}
}

func TestValidateMetalCapabilitiesReportsMalformedUsage(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   string
	}{
		{"half5 value;", "half vector type"},
		{"void f() { simd_sum(); }", "simd_sum requires 1 argument"},
		{"void f() { simd_shuffle(x); }", "simd_shuffle requires 2 argument"},
		{"array<texture2d<float>, 0> images;", "positive integer N"},
		{"array<texture2d<half>, 4> images;", "expected array<texture2d<float>, N>"},
		{"raytracing::intersector query;", "requires a triangle_data or bounding_box_data"},
		{"[[max_vertex_count(0)]] void f();", "max_vertex_count requires a positive integer"},
		{"[[topology(\"hexagon\")]] void f();", "topology requires a supported string value"},
		{"[[mesh(1)]] void f();", "mesh and object stage attributes do not take arguments"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			err := validateCapabilities(tc.source)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("validateCapabilities(%q) error = %v, want diagnostic containing %q", tc.source, err, tc.want)
			}
		})
	}
}
