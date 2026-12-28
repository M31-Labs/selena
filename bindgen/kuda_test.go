package bindgen

import (
	"bytes"
	"encoding/hex"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/ir"
)

func TestGenerateKuda(t *testing.T) {
	src, err := os.ReadFile("../artifact/builder/testdata/tinted.sel")
	if err != nil {
		t.Fatal(err)
	}
	out, err := GenerateKuda(src, Options{PackageName: "game.materials"})
	if err != nil {
		t.Fatal(err)
	}
	if out.StructName != "Tinted" || out.ByteSize != 160 || out.FloatCount != 40 || out.FieldCount != 6 {
		t.Fatalf("incorrect summary: %+v", out)
	}
	for _, part := range []string{"pkg game.materials", "const TintedTintOffset: usize = 144", "NormalMatrix: [9]f32", "LightAmbient: f32", "func PackTinted(v: &Tinted, mut dst: []mut u8) -> bool"} {
		if !bytes.Contains(out.Code, []byte(part)) {
			t.Fatalf("missing %s in %s", part, out.Code)
		}
	}
	again, err := GenerateKuda(src, Options{PackageName: "game.materials"})
	if err != nil || !bytes.Equal(out.Code, again.Code) {
		t.Fatalf("non-deterministic output: %v", err)
	}
	empty, err := GenerateKudaLayout(bindings.Layout{Material: "Empty"}, Options{})
	if err != nil || empty.ByteSize != 0 || !bytes.Contains(empty.Code, []byte("func PackEmpty(")) {
		t.Fatalf("empty block: %v %s", err, empty.Code)
	}
}

func TestKudaRejectsInvalidLayouts(t *testing.T) {
	for _, tc := range []struct {
		name  string
		opts  Options
		alter func(*bindings.UniformBlock)
	}{
		{"invalid package", Options{PackageName: "bad..pkg"}, nil},
		{"keyword", Options{TypeName: "struct"}, nil},
		{"identifier", Options{TypeName: "Bad\nfunc Init()"}, nil},
		{"name collision", Options{}, func(b *bindings.UniformBlock) { b.Fields[1].Name = "FogColor" }},
		{"overlap", Options{}, func(b *bindings.UniformBlock) { b.Fields[1].Offset = 4 }},
		{"invalid type", Options{}, func(b *bindings.UniformBlock) { b.Fields[1].Type = "texture" }},
		{"matrix array", Options{}, func(b *bindings.UniformBlock) { b.Fields[1].Type = "mat3"; b.Fields[1].Count = 2 }},
		{"invalid block size", Options{}, func(b *bindings.UniformBlock) { b.Size = 0 }},
		{"invalid default", Options{}, func(b *bindings.UniformBlock) {
			b.Defaults = []bindings.DefaultValue{{Name: "amount", Values: []float32{float32(math.NaN())}}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			block := bindings.ComputeUniformBlock([]bindings.NamedType{{Name: "fog_color", Type: ir.Vec3}, {Name: "amount", Type: ir.Float}})
			if tc.alter != nil {
				tc.alter(&block)
			}
			if _, err := GenerateKudaLayout(bindings.Layout{Material: "Bad", UniformBlock: block}, tc.opts); err == nil {
				t.Fatal("expected rejection")
			}
		})
	}
}

// With Kuda and Node installed this compiles the binding to freestanding WASM
// and compares its actual memory writes against the Go reference packer.
func TestKudaWASMPacking(t *testing.T) {
	kuda := os.Getenv("KUDA")
	if kuda == "" {
		var err error
		if kuda, err = exec.LookPath("kuda"); err != nil {
			t.Skip("install kuda or set KUDA to exercise generated bindings")
		}
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is required to run the WebAssembly module")
	}
	block := bindings.ComputeUniformBlock([]bindings.NamedType{
		{Name: "base", Type: ir.Vec3}, {Name: "level", Type: ir.Float},
		{Name: "model", Type: ir.Mat4}, {Name: "normal", Type: ir.Mat3},
		{Name: "offset", Type: ir.Vec2}, {Name: "signed", Type: ir.Int},
		{Name: "enabled", Type: "bool"}, {Name: "flags", Type: ir.Uint, Count: 2},
		{Name: "points", Type: ir.Vec4, Count: 2}, {Name: "weights", Type: ir.Float, Count: 3},
	})
	block.Defaults = []bindings.DefaultValue{
		{Name: "base", Type: "vec3", Values: []float32{0.1, 0.2, 0.3}},
		{Name: "level", Type: "float", Values: []float32{0.5}},
		{Name: "signed", Type: "int", Values: []float32{-4}},
		{Name: "enabled", Type: "bool", Values: []float32{1}},
	}
	want, err := bindings.PackUniformBlockWithDefaults(block, map[string]any{
		"model": [16]float32{0: 2, 15: 1}, "normal": [9]float32{2: 3, 3: -1, 8: 4},
		"offset": [2]float32{}, "flags": []uint32{0, 0xffffffff},
		"points": [8]float32{4: 8, 7: 9}, "weights": [3]float32{0, 1, 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	file, err := GenerateKudaLayout(bindings.Layout{Material: "Probe", UniformBlock: block}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	ranged, err := GenerateKuda([]byte(testSource), Options{})
	if err != nil {
		t.Fatal(err)
	}
	src := string(file.Code) + strings.TrimPrefix(string(ranged.Code), "pkg material") + `
@export("pack")
func TestPack(mut dst: []mut u8, mode: u32) -> bool {
    if mode == 2 {
        var p: Packed
        DefaultPacked(&mut p)
        p.Scalar = 3.0f32
        return PackPacked(&p, dst)
    }
    var v: Probe
    DefaultProbe(&mut v)
    v.Model[0] = 2.0f32
    v.Model[15] = 1.0f32
    v.Normal[2] = 3.0f32
    v.Normal[3] = -1.0f32
    v.Normal[8] = 4.0f32
    v.Flags[1] = 0xffffffff
    v.Points[4] = 8.0f32
    v.Points[7] = 9.0f32
    v.Weights[1] = 1.0f32
    v.Weights[2] = 2.0f32
    if mode == 1 { v.Base[2] = math.f32_from_bits(0x7fc00000) }
    return PackProbe(&v, dst)
}
`
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "main.kd"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(kuda, "build", "--no-cache", "--target=wasm32", "-o", "module.wasm", "main.kd")
	cmd.Dir = tmp
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("kuda build: %v\n%s", err, out)
	}
	cmd = exec.Command(node, "-e", `
const assert = require('node:assert/strict');
const m = new WebAssembly.Module(require('node:fs').readFileSync('module.wasm'));
assert.deepEqual(WebAssembly.Module.imports(m), []);
const {memory,pack} = new WebAssembly.Instance(m).exports;
const want = Buffer.from(process.argv[1],'hex'), start = memory.grow(1)*65536;
const dst=Buffer.from(memory.buffer,start,4096).fill(0xaa);
const slice=n=>BigInt(start) | BigInt(n)<<32n;
for (const [size,mode] of [[want.length-1,0],[4096,1],[4096,2]]) {
  assert.equal(pack(slice(size),mode),0);
  assert.ok(dst.every(x=>x===0xaa));
}
assert.equal(pack(slice(want.length),0),1);
assert.deepEqual(dst.subarray(0,want.length),want);
assert.ok(dst.subarray(want.length).every(x=>x===0xaa));
`, hex.EncodeToString(want))
	cmd.Dir = tmp
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("run generated packer: %v\n%s", err, out)
	}
}
