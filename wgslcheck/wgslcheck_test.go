package wgslcheck

import (
	"strconv"
	"strings"
	"testing"
)

func TestValidateCleanComputeAndRenderModules(t *testing.T) {
	compute := `
/* nested /* block */ comment */
const HIDDEN : u32 = 128u;
struct Params {
  count : u32,
  dt : f32,
};
@group(0) @binding(0) var<uniform> params : Params;
@group(0) @binding(1) var<storage, read> pos : array<vec4<f32>>;
@group(0) @binding(2) var<storage, read_write> out_vec : array<vec4<f32>>;
var<workgroup> sh_msg : array<f32, 128>;
var<workgroup> sh_acc : array<f32, 576>;

@compute @workgroup_size(64, 1, 1)
fn main(@builtin(global_invocation_id) gid : vec3<u32>, @builtin(local_invocation_index) lid : u32) {
  let is_valid = gid.x < params.count;
  if (is_valid) {
    sh_msg[lid] = pos[gid.x].x;
  }
  workgroupBarrier();
  if (is_valid) {
    out_vec[gid.x] = vec4<f32>(sh_msg[lid], 0.0, 0.0, 1.0);
  }
}
`
	res := Validate(compute)
	if !res.OK() {
		t.Fatalf("expected clean compute module, got errors:\n%v", res.Err())
	}
	if res.Stats.StorageBuffers != 2 || res.Stats.UniformBuffers != 1 {
		t.Fatalf("unexpected buffer counts: %+v", res.Stats)
	}
	if want := (128 + 576) * 4; res.Stats.WorkgroupMemoryBytes != want {
		t.Fatalf("workgroup bytes = %d, want %d", res.Stats.WorkgroupMemoryBytes, want)
	}
	if len(res.Stats.EntryPoints) != 1 || res.Stats.EntryPoints[0] != "main" {
		t.Fatalf("entry points = %v, want [main]", res.Stats.EntryPoints)
	}
}

func TestValidateRejectsReservedWords(t *testing.T) {
	cases := []struct {
		name string
		src  string
		word string
	}{
		{
			name: "local active",
			src:  `@compute @workgroup_size(32) fn main() { let active = 1u; }`,
			word: "active",
		},
		{
			name: "local filter",
			src:  `@fragment fn fs() -> @location(0) vec4<f32> { let filter = 0.5; return vec4<f32>(filter); }`,
			word: "filter",
		},
		{
			name: "struct field ref",
			src:  `struct S { ref : f32, };`,
			word: "ref",
		},
		{
			name: "param target",
			src:  `fn helper(target : f32) -> f32 { return target; }`,
			word: "target",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := Validate(tc.src)
			if res.OK() {
				t.Fatalf("expected WGSL1001 reserved-word error for %q, got OK", tc.word)
			}
			if !hasCode(res.Errors(), "WGSL1001") || !strings.Contains(res.Err().Error(), tc.word) {
				t.Fatalf("unexpected diagnostics: %v", res.Diagnostics)
			}
		})
	}
}

func TestValidateWebGPUResourceBudgets(t *testing.T) {
	t.Run("storage buffer limit", func(t *testing.T) {
		var b strings.Builder
		for i := 0; i < 9; i++ {
			b.WriteString("@group(0) @binding(")
			b.WriteString(string(rune('0' + i)))
			b.WriteString(") var<storage, read> s")
			b.WriteString(string(rune('0' + i)))
			b.WriteString(" : array<f32>;\n")
		}
		res := Validate(b.String())
		if res.OK() || !hasCode(res.Errors(), "WGSL2001") {
			t.Fatalf("expected WGSL2001 storage budget error, got %+v", res.Diagnostics)
		}
	})

	t.Run("workgroup SRAM limit", func(t *testing.T) {
		src := `var<workgroup> big : array<vec4<f32>, 1025>;`
		res := Validate(src)
		if res.OK() || !hasCode(res.Errors(), "WGSL2005") {
			t.Fatalf("expected WGSL2005 workgroup SRAM error, got %+v", res.Diagnostics)
		}
		if res.Stats.WorkgroupMemoryBytes != 16400 {
			t.Fatalf("workgroup bytes = %d, want 16400", res.Stats.WorkgroupMemoryBytes)
		}
	})

	t.Run("workgroup size limit", func(t *testing.T) {
		src := `@compute @workgroup_size(16, 16, 2) fn main() {}`
		res := Validate(src)
		if res.OK() || !hasCode(res.Errors(), "WGSL2006") {
			t.Fatalf("expected WGSL2006 workgroup size error, got %+v", res.Diagnostics)
		}
	})
}

func TestValidateDuplicateBindingsAndStageRules(t *testing.T) {
	dup := `
@group(0) @binding(0) var<uniform> a : vec4<f32>;
@group(0) @binding(0) var<uniform> b : vec4<f32>;
`
	res := Validate(dup)
	if res.OK() || !hasCode(res.Errors(), "WGSL1003") {
		t.Fatalf("expected WGSL1003 duplicate binding error, got %+v", res.Diagnostics)
	}

	missingWG := `@compute fn step() {}`
	res = Validate(missingWG)
	if res.OK() || !hasCode(res.Errors(), "WGSL3001") {
		t.Fatalf("expected WGSL3001 missing workgroup_size error, got %+v", res.Diagnostics)
	}

	badSample := `
@group(0) @binding(0) var tex : texture_2d<f32>;
@group(0) @binding(1) var samp : sampler;
@compute @workgroup_size(8) fn step() {
  let c = textureSample(tex, samp, vec2<f32>(0.5, 0.5));
}
`
	res = Validate(badSample)
	if res.OK() || !hasCode(res.Errors(), "WGSL3002") {
		t.Fatalf("expected WGSL3002 textureSample-in-compute error, got %+v", res.Diagnostics)
	}

	badBarrier := `@fragment fn fs() -> @location(0) vec4<f32> { workgroupBarrier(); return vec4<f32>(1.0); }`
	res = Validate(badBarrier)
	if res.OK() || !hasCode(res.Errors(), "WGSL3003") {
		t.Fatalf("expected WGSL3003 workgroupBarrier-in-fragment error, got %+v", res.Diagnostics)
	}

	condSample := `
@group(0) @binding(0) var tex : texture_2d<f32>;
@group(0) @binding(1) var samp : sampler;
@fragment fn fs(@location(0) uv : vec2<f32>) -> @location(0) vec4<f32> {
  if (uv.x > 0.5) {
    return textureSample(tex, samp, uv);
  }
  return vec4<f32>(0.0);
}
`
	res = Validate(condSample)
	if !res.OK() {
		t.Fatalf("conditional textureSample should warn, not hard-error: %v", res.Err())
	}
	if !hasCode(res.Warnings(), "WGSL3004") {
		t.Fatalf("expected WGSL3004 non-uniform control flow warning, got %+v", res.Diagnostics)
	}
}

func TestValidateDelimitersAndComments(t *testing.T) {
	if res := Validate("/* unclosed"); res.OK() || !hasCode(res.Errors(), "WGSL0001") {
		t.Fatalf("expected WGSL0001 for unclosed comment, got %+v", res.Diagnostics)
	}
	if res := Validate("fn main() { let x = (1.0 + 2.0; }"); res.OK() || !hasCode(res.Errors(), "WGSL0002") {
		t.Fatalf("expected WGSL0002 for mismatched delimiters, got %+v", res.Diagnostics)
	}
}

func hasCode(diags []Diagnostic, code string) bool {
	for _, d := range diags {
		if d.Code == code {
			return true
		}
	}
	return false
}

// codes returns the sorted-by-appearance diagnostic codes of a result.
func codes(r Result) []string {
	var out []string
	for _, d := range r.Diagnostics {
		out = append(out, d.Code)
	}
	return out
}

func TestShiftTokenInTypesDoesNotHideLaterErrors(t *testing.T) {
	structSrc := func(close string) string {
		return `struct Particles { count: u32, data: array<vec4<f32>` + close + ` }
@group(0) @binding(0) var<storage> active : Particles;
@group(0) @binding(0) var<storage> other : Particles;
@compute @workgroup_size(1)
fn main() { let filter = 1.0; }
`
	}
	paramSrc := func(close string) string {
		return `fn f(p: ptr<function, array<vec2<f32>, 4>` + close + `, q: f32) -> f32 { let filter = 1.0; return q; }
@fragment
fn main() -> @location(0) vec4<f32> { let target = 2.0; return vec4<f32>(1.0); }
`
	}
	for name, mk := range map[string]func(string) string{"struct field": structSrc, "parameter": paramSrc} {
		spaced := Validate(mk(" >"))
		merged := Validate(mk(">"))
		if len(spaced.Errors()) == 0 {
			t.Fatalf("%s: spaced form reported no errors", name)
		}
		if got, want := strings.Join(codes(merged), ","), strings.Join(codes(spaced), ","); got != want {
			t.Errorf("%s: with '>>' got codes %q, with '> >' got %q", name, got, want)
		}
	}
	// Shift operators in expressions keep working and compound `>>=` does not confuse the skippers.
	ok := Validate(`fn f(a: u32) -> u32 { var x = a >> 2u; x >>= 1u; x = x << 1u; return x >= 1u ? x : 0u; }`)
	if !ok.OK() {
		t.Errorf("shift expressions rejected: %v", ok.Err())
	}
	// '>=' after a type: `let x: array<u32, 2>= ...` is not valid WGSL, but a
	// parameter default-free type followed by '>>' with an inner '>=' must not run away.
	if r := Validate(`struct S { a: array<array<u32, 2>>, b: f32 }
fn g() { let filter = 1.0; }`); len(r.Errors()) != 1 {
		t.Errorf("want exactly the 'filter' error, got %v", r.Diagnostics)
	}
}

func TestPerEntryPointLimits(t *testing.T) {
	storage := func(base, n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			b.WriteString("@group(0) @binding(" + itoa(base+i) + ") var<storage, read_write> s" + itoa(base+i) + " : array<f32>;\n")
		}
		return b.String()
	}
	kernel := func(name string, base, n int) string {
		var b strings.Builder
		b.WriteString("@compute @workgroup_size(1)\nfn " + name + "() {\n")
		for i := 0; i < n; i++ {
			b.WriteString("  s" + itoa(base+i) + "[0] = 1.0;\n")
		}
		b.WriteString("}\n")
		return b.String()
	}
	valid := map[string]string{
		"two kernels, five storage buffers each": storage(0, 10) + kernel("a", 0, 5) + kernel("b", 5, 5),
		"two kernels, 12 KiB workgroup each": `var<workgroup> wa : array<f32, 3072>;
var<workgroup> wb : array<f32, 3072>;
@compute @workgroup_size(1) fn a() { wa[0] = 1.0; }
@compute @workgroup_size(1) fn b() { wb[0] = 1.0; }
`,
		"fragment and compute reuse a binding": `@group(0) @binding(0) var<uniform> u : vec4<f32>;
@group(0) @binding(0) var<storage, read_write> s : array<f32>;
@fragment fn f() -> @location(0) vec4<f32> { return u; }
@compute @workgroup_size(1) fn c() { s[0] = 1.0; }
`,
		"sampled and storage textures": func() string {
			var b strings.Builder
			for i := 0; i < 13; i++ {
				b.WriteString("@group(0) @binding(" + itoa(i) + ") var t" + itoa(i) + " : texture_2d<f32>;\n")
			}
			for i := 0; i < 4; i++ {
				b.WriteString("@group(1) @binding(" + itoa(i) + ") var w" + itoa(i) + " : texture_storage_2d<rgba8unorm, write>;\n")
			}
			b.WriteString("@compute @workgroup_size(1) fn c() { textureStore(w0, vec2<i32>(0), vec4<f32>(1.0)); }\n")
			return b.String()
		}(),
		"resources reached through a helper": storage(0, 10) + `fn h0() { s0[0] = 1.0; s1[0] = 1.0; s2[0] = 1.0; s3[0] = 1.0; s4[0] = 1.0; }
fn h1() { s5[0] = 1.0; s6[0] = 1.0; s7[0] = 1.0; s8[0] = 1.0; s9[0] = 1.0; }
@compute @workgroup_size(1) fn a() { h0(); }
@compute @workgroup_size(1) fn b() { h1(); }
`,
	}
	for name, src := range valid {
		if r := Validate(src); !r.OK() {
			t.Errorf("%s: want OK, got %v", name, r.Err())
		}
	}

	// A single entry point keeps the module-wide errors.
	var five strings.Builder
	five.WriteString(storage(0, 9))
	five.WriteString(kernel("a", 0, 9))
	wantCode := func(name, src, code string) {
		t.Helper()
		for _, d := range Validate(src).Errors() {
			if d.Code == code {
				return
			}
		}
		t.Errorf("%s: want %s, got %v", name, code, Validate(src).Diagnostics)
	}
	wantCode("nine storage buffers in one kernel", five.String(), "WGSL2001")
	wantCode("one kernel over workgroup memory", `var<workgroup> w : array<f32, 5000>;
@compute @workgroup_size(1) fn a() { w[0] = 1.0; }`, "WGSL2005")
	wantCode("duplicate binding in one entry point", `@group(0) @binding(0) var<uniform> u : vec4<f32>;
@group(0) @binding(0) var<storage, read_write> s : array<f32>;
@compute @workgroup_size(1) fn c() { s[0] = u.x; }`, "WGSL1003")
	wantCode("two kernels, one reaching 9 storage buffers", storage(0, 9)+kernel("a", 0, 9)+kernel("b", 0, 1), "WGSL2001")
	var tex strings.Builder
	for i := 0; i < 17; i++ {
		tex.WriteString("@group(0) @binding(" + itoa(i) + ") var t" + itoa(i) + " : texture_2d<f32>;\n")
	}
	wantCode("17 sampled textures", tex.String()+"@fragment fn f() -> @location(0) vec4<f32> { return vec4<f32>(1.0); }", "WGSL2003")
	var st strings.Builder
	for i := 0; i < 5; i++ {
		st.WriteString("@group(0) @binding(" + itoa(i) + ") var w" + itoa(i) + " : texture_storage_2d<rgba8unorm, write>;\n")
	}
	wantCode("5 storage textures", st.String()+"@compute @workgroup_size(1) fn c() { }", "WGSL2007")
}

func itoa(n int) string { return strconv.Itoa(n) }
