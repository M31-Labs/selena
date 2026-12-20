package validate

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	selena "m31labs.dev/selena"
	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/materiallib"
	"m31labs.dev/selena/mslcheck"
	"m31labs.dev/selena/parse"
)

// metalMaterial is one corpus material compiled for the Metal target.
type metalMaterial struct {
	name   string
	result selena.Result
	source string
}

// metalCorpus compiles the Metal output of every material in the conformance
// corpus and the examples, including ir.KindSurface hooks. Any compilation
// failure is a regression, so the test fails on it.
func metalCorpus(t *testing.T) []metalMaterial {
	t.Helper()
	var files []string
	for _, pattern := range []string{"../testdata/conformance/*.sel", "../testdata/conformance/material-library/*.sel", "../testdata/instancing/*.sel", "../examples/*.sel", "../examples/material-library/*.sel"} {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matches...)
	}
	sort.Strings(files)
	if len(files) < 40 {
		t.Fatalf("found only %d sources; the corpus moved?", len(files))
	}
	var out []metalMaterial
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		program, err := parse.Program(src)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		linked, err := materiallib.Link(program, materiallib.Modules()...)
		if err != nil {
			linked = program // the file defines a helper name itself
		}
		for _, m := range program.Materials {
			name := filepath.Base(file) + "/" + m.Name
			res, err := selena.CompileProgram(linked, selena.CompileOptions{Material: m.Name, Targets: []selena.Target{selena.TargetMetal}})
			if err != nil {
				t.Errorf("%s: Metal compile failed: %v", name, err)
				continue
			}
			artifact, ok := res.Artifact(selena.TargetMetal)
			if !ok {
				t.Fatalf("%s: no metal artifact", name)
			}
			out = append(out, metalMaterial{name: name, result: res, source: artifact.Source})
		}
	}
	for name, src := range metalExtraSources {
		res, err := selena.Compile([]byte(src), selena.CompileOptions{Targets: []selena.Target{selena.TargetMetal}})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		artifact, _ := res.Artifact(selena.TargetMetal)
		out = append(out, metalMaterial{name: name, result: res, source: artifact.Source})
	}
	return out
}

// metalExtraSources are test-local materials. The host uniform packer cannot
// fill int and uint arrays yet, so they stay out of the conformance corpus,
// but the Metal layout must still match the descriptor. The WGSL target
// still declares float and vec2 uniform arrays with stride 4 or 8, which naga
// rejects, so they stay out of the corpus that naga validates.
var metalExtraSources = map[string]string{
	"inline/IntUintArrays": `material IntUintArrays {
    param gain : float
    param steps : array<int, 4>
    param masks : array<uint, 3>
    param tail : array<vec2, 2>
    surface(geo) -> color {
        var acc = 0.0
        for (var i = 0i; i < 3i; i = i + 1i) {
            acc = acc + float(steps[i]) + float(masks[i]) + tail[0i].x
        }
        return vec3f(acc * gain, 0.0, 0.0)
    }
}`,
	"inline/NarrowMesh": `material NarrowMesh {
    param tint : vec3
    param gain : float
    param weights : array<float, 4>
    param offsets : array<vec2, 4>
    surface(geo) -> color {
        var acc = tint * gain
        for (var i = 0i; i < 4i; i = i + 1i) {
            let o = offsets[i]
            acc = acc + vec3f(weights[i], o.x, o.y)
        }
        return acc
    }
}`,
	"inline/NarrowLevels": `material NarrowLevels kind screen {
    param gain : float
    param levels : array<float, 16>
    surface(screen) -> color {
        let i = int(min(floor(screen.uv.x * 16.0), 15.0))
        return vec3f(levels[i] * gain, 0.0, 0.0)
    }
}`,
}

// TestMetalCompilesWithXcrun compiles the Metal output of every material in
// the conformance corpus and the examples with `xcrun metal`. It skips on
// hosts without the Metal toolchain; see package mslcheck.
//
//	tailnet-run --host george-mbp <selena-worktree> go test ./validate/ -run Metal -v
func TestMetalCompilesWithXcrun(t *testing.T) {
	if _, ok := mslcheck.Find(); !ok {
		t.Skip("no Metal compiler (xcrun metal) on this host")
	}
	mats := metalCorpus(t)
	for _, m := range mats {
		t.Run(m.name, func(t *testing.T) {
			if _, err := mslcheck.Compile(m.source); err != nil {
				t.Fatal(err)
			}
		})
	}
	t.Logf("compiled %d materials with xcrun metal", len(mats))
}

// TestMetalUniformLayoutXcrun proves with Apple's compiler that the Metal
// uniform struct of every corpus material has the member offsets and total
// size of the binding descriptor, the contract a host fills the buffer from.
// It appends one static_assert per member and one for sizeof to the emitted
// source and compiles the result.
func TestMetalUniformLayoutXcrun(t *testing.T) {
	if _, ok := mslcheck.Find(); !ok {
		t.Skip("no Metal compiler (xcrun metal) on this host")
	}
	checked := 0
	for _, m := range metalCorpus(t) {
		block := m.result.Layout.UniformBlock
		if len(block.Fields) == 0 {
			continue
		}
		structName := uniformStructName(t, m)
		src := m.source + "\n"
		for _, f := range block.Fields {
			src += fmt.Sprintf("static_assert(__builtin_offsetof(%s, %s) == %d, \"offset of %s\");\n", structName, f.Name, f.Offset, f.Name)
		}
		src += fmt.Sprintf("static_assert(sizeof(%s) == %d, \"size of %s\");\n", structName, block.Size, structName)
		t.Run(m.name, func(t *testing.T) {
			if _, err := mslcheck.Compile(src); err != nil {
				t.Fatal(err)
			}
		})
		checked++
	}
	if checked == 0 {
		t.Fatal("no material with uniforms was checked")
	}
	t.Logf("checked the uniform layout of %d materials with xcrun metal", checked)
}

// TestMetalLayoutFactsXcrun checks with Apple's compiler the size and
// alignment table that the Go layout test and the emitter rely on.
func TestMetalLayoutFactsXcrun(t *testing.T) {
	if _, ok := mslcheck.Find(); !ok {
		t.Skip("no Metal compiler (xcrun metal) on this host")
	}
	src := "#include <metal_stdlib>\nusing namespace metal;\n"
	for typ, sa := range mslSizeAlign {
		src += fmt.Sprintf("static_assert(sizeof(%s) == %d, \"size of %s\");\n", typ, sa[0], typ)
		src += fmt.Sprintf("static_assert(alignof(%s) == %d, \"alignment of %s\");\n", typ, sa[1], typ)
	}
	// An array of float3 has stride 16; a struct ends at a multiple of its
	// alignment.
	src += "static_assert(sizeof(float3[2]) == 32, \"float3 array stride\");\n"
	if _, err := mslcheck.Compile(src); err != nil {
		t.Fatal(err)
	}
}

// TestMetalSurfaceHooksEmitAndValidate checks that ir.KindSurface shaders emit
// cleanly on Metal with the deterministic resource contract from
// bindings.ComputeMetalSurfaceBinding (params at [[buffer(2)]], texture/sampler
// pairs at [[texture(i)]]/[[sampler(i)]]) and pass mslcheck when the Metal
// toolchain is available.
func TestMetalSurfaceHooksEmitAndValidate(t *testing.T) {
	r, err := selena.Compile([]byte(surfaceSource), selena.CompileOptions{Targets: []selena.Target{selena.TargetMetal}})
	if err != nil {
		t.Fatalf("surface hook failed to compile for Metal: %v", err)
	}
	if r.Module.Kind != ir.KindSurface || r.Layout.Kind != bindings.SurfaceKindSurface {
		t.Fatalf("kind = %q / %q, want surface", r.Module.Kind, r.Layout.Kind)
	}
	art, ok := r.Artifact(selena.TargetMetal)
	if !ok {
		t.Fatal("missing Metal artifact")
	}

	ms := bindings.ComputeMetalSurfaceBinding(len(r.Layout.Textures))
	if ms.ParamsBuffer != bindings.SurfaceMetalParamsBuffer {
		t.Fatalf("params buffer = %d, want %d", ms.ParamsBuffer, bindings.SurfaceMetalParamsBuffer)
	}
	if len(ms.Textures) != len(r.Layout.Textures) {
		t.Fatalf("got %d Metal texture bindings, want %d", len(ms.Textures), len(r.Layout.Textures))
	}
	for i, tex := range r.Layout.Textures {
		want := bindings.MetalTexBinding{Texture: i, Sampler: i}
		if ms.Textures[i] != want {
			t.Errorf("metal surface texture %d = %+v, want %+v", i, ms.Textures[i], want)
		}
		if tex.Metal != want {
			t.Errorf("layout texture %d Metal = %+v, want %+v", i, tex.Metal, want)
		}
	}

	var wantArgs []string
	wantArgs = append(wantArgs, "SelenaSurfaceGeo selenaGeo", "constant SelenaSurfaceParams& selenaParams")
	for i := range ms.Textures {
		name := ir.SurfaceTextureName(i)
		wantArgs = append(wantArgs, "texture2d<float> "+name, "sampler "+name+"Sampler")
	}
	wantSig := "SelenaSurface selenaSurface(" + strings.Join(wantArgs, ", ") + ") {"
	for _, want := range []string{
		fmt.Sprintf("// Host resource slots: params [[buffer(%d)]], texture/sampler pairs [[texture(i)]]/[[sampler(i)]].", ms.ParamsBuffer),
		"struct SelenaSurfaceParams {",
		wantSig,
	} {
		if !strings.Contains(art.Source, want) {
			t.Errorf("Metal surface hook missing %q\n--- got ---\n%s", want, art.Source)
		}
	}
	if _, ok := mslcheck.Find(); ok {
		if _, err := mslcheck.Compile(art.Source); err != nil {
			t.Fatalf("xcrun metal rejected Metal surface hook: %v", err)
		}
	}
}

// TestMetalVsGLClipDepthConventions documents and locks the clip-space depth
// convention mismatch across backends:
//   - Metal and WebGPU (WGSL) map NDC z in [0, 1] to window depth [0, 1], so
//     screen passes place their fullscreen triangle at z = 0.
//   - OpenGL ES (GLSL / GLES) maps NDC z in [-1, 1] to window depth [0, 1], so
//     screen passes place their fullscreen triangle at z = -1.0 to sit at
//     window depth 0 under the default depth range.
//
// Hosts compiling mesh shaders must supply a matching projection matrix for
// each API's clip-depth range.
func TestMetalVsGLClipDepthConventions(t *testing.T) {
	const screenSrc = `material DepthCheck kind screen {
    surface(screen) -> color {
        return vec3f(screen.uv.x, screen.uv.y, 0.0)
    }
}`
	res, err := selena.Compile([]byte(screenSrc), selena.CompileOptions{
		Targets: []selena.Target{selena.TargetMetal, selena.TargetWGSL, selena.TargetGLES, selena.TargetGLSL},
	})
	if err != nil {
		t.Fatal(err)
	}
	metalArt, ok := res.Artifact(selena.TargetMetal)
	if !ok {
		t.Fatal("missing Metal artifact")
	}
	if !strings.Contains(metalArt.Source, "out.position = float4(pos[vid], 0, 1);") {
		t.Errorf("Metal screen pass must emit z=0 for [0,1] clip depth:\n%s", metalArt.Source)
	}
	wgslArt, ok := res.Artifact(selena.TargetWGSL)
	if !ok {
		t.Fatal("missing WGSL artifact")
	}
	if !strings.Contains(wgslArt.Source, "out.position = vec4<f32>(_screenPositions[vi], 0.0, 1.0);") {
		t.Errorf("WGSL screen pass must emit z=0.0 for [0,1] clip depth:\n%s", wgslArt.Source)
	}
	glesArt, ok := res.Artifact(selena.TargetGLES)
	if !ok {
		t.Fatal("missing GLES artifact")
	}
	if !strings.Contains(glesArt.Vertex, "gl_Position = vec4(positions[gl_VertexID], -1.0, 1.0);") {
		t.Errorf("GLES screen pass must emit z=-1.0 for [-1,1] clip depth:\n%s", glesArt.Vertex)
	}
	glslArt, ok := res.Artifact(selena.TargetGLSL)
	if !ok {
		t.Fatal("missing GLSL artifact")
	}
	if !strings.Contains(glslArt.Vertex, "gl_Position = vec4(a_position, -1.0, 1.0);") {
		t.Errorf("GLSL screen pass must emit z=-1.0 for [-1,1] clip depth:\n%s", glslArt.Vertex)
	}
}
