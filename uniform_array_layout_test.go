package selena

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The descriptor reports 16 bytes per element for every array param, whatever
// the element type. Each target's uniform struct must agree: WGSL and Metal
// store narrow elements as 4-wide vectors and read them back with .x / .xy.
func TestNarrowUniformArrayDescriptorAndTargets(t *testing.T) {
	const src = `material Narrow kind screen {
    param head : float = 1.0
    param weights : array<float, 4>
    param offsets : array<vec2, 3>
    param counts : array<int, 2>
    param ids : array<uint, 2>
    param rects : array<vec4, 2>
    surface(screen) -> color {
        let k = 1i
        let p = offsets[k]
        return rgb(weights[k] + head, p.x + float(counts[k]) + float(ids[k]), rects[k].x)
    }
}`
	r, err := Compile([]byte(src), CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// name: offset, count, size. Stride is 16 for every array.
	want := []struct {
		name, typ           string
		offset, count, size int
	}{
		{"head", "float", 0, 0, 4},
		{"weights", "float", 16, 4, 64},
		{"offsets", "vec2", 80, 3, 48},
		{"counts", "int", 128, 2, 32},
		{"ids", "uint", 160, 2, 32},
		{"rects", "vec4", 192, 2, 32},
	}
	fields := r.Layout.UniformBlock.Fields
	if len(fields) != len(want) {
		t.Fatalf("got %d fields, want %d: %+v", len(fields), len(want), fields)
	}
	for i, w := range want {
		f := fields[i]
		if f.Name != w.name || f.Type != w.typ || f.Offset != w.offset || f.Count != w.count || f.Size != w.size {
			t.Errorf("field %d = %+v, want %+v", i, f, w)
		}
		if w.count > 1 && f.Stride != 16 {
			t.Errorf("%s stride = %d, want 16", f.Name, f.Stride)
		}
	}
	if got := r.Layout.UniformBlock.Size; got != 224 {
		t.Errorf("block size = %d, want 224", got)
	}

	// The emitted WGSL struct must put 16 bytes behind every array element:
	// each array member is a vec4 array of the descriptor's count.
	w, _ := r.Artifact(TargetWGSL)
	for _, f := range fields {
		if f.Count <= 1 {
			continue
		}
		re := regexp.MustCompile(`\b` + f.Name + ` : array<vec4<(f32|i32|u32)>, ` + strconv.Itoa(f.Count) + `>`)
		if !re.MatchString(w.Source) {
			t.Errorf("WGSL has no 16 byte element array for %s:\n%s", f.Name, w.Source)
		}
	}
	for _, s := range []string{"u.weights[k].x", "u.offsets[k].xy", "u.counts[k].x", "u.ids[k].x"} {
		if !strings.Contains(w.Source, s) {
			t.Errorf("WGSL lacks read %q", s)
		}
	}
	m, _ := r.Artifact(TargetMetal)
	for _, s := range []string{"float4 weights[4];", "float4 offsets[3];", "int4 counts[2];", "uint4 ids[2];"} {
		if !strings.Contains(m.Source, s) {
			t.Errorf("Metal lacks %q", s)
		}
	}
	// GLSL targets set uniforms by name, so their arrays keep the natural type.
	g, _ := r.Artifact(TargetGLES)
	for _, s := range []string{"uniform float weights[4];", "uniform vec2 offsets[3];"} {
		if !strings.Contains(g.Fragment, s) {
			t.Errorf("GLES lacks %q", s)
		}
	}
}
