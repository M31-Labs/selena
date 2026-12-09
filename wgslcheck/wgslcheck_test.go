package wgslcheck

import (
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
