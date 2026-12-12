package lower

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/selena/emit/gles"
	"m31labs.dev/selena/emit/glsl"
	"m31labs.dev/selena/emit/metal"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/parse"
)

func srgb8WantLinear(v float64) float32 {
	c := v / 255.0
	if c <= 0.04045 {
		return float32(c / 12.92)
	}
	return float32(math.Pow((c+0.055)/1.055, 2.4))
}

// collectIRConstructs walks arbitrary IR values (via reflection over exported
// structure) gathering every vector construct and call name, so these tests
// can pin the folded shape without depending on statement plumbing details.
func collectIRConstructs(v reflect.Value, constructs *[]ir.Construct, calls *[]string) {
	if !v.IsValid() {
		return
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			collectIRConstructs(v.Elem(), constructs, calls)
		}
	case reflect.Struct:
		if c, ok := v.Interface().(ir.Construct); ok {
			*constructs = append(*constructs, c)
		}
		if c, ok := v.Interface().(ir.Call); ok {
			*calls = append(*calls, c.Func)
		}
		for i := 0; i < v.NumField(); i++ {
			collectIRConstructs(v.Field(i), constructs, calls)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			collectIRConstructs(v.Index(i), constructs, calls)
		}
	}
}

func litFloats(e ir.Expr) ([]float32, bool) {
	n, ok := e.(ir.Lit)
	if !ok {
		return nil, false
	}
	return []float32{float32(n.Value)}, true
}

func constructValues(c ir.Construct) ([]float32, bool) {
	var out []float32
	for _, a := range c.Args {
		// Nested constructs (a vec3 inside a wrapping vec4) are flattened
		// by the caller when it matters; here only scalar args fold.
		vals, ok := litFloats(a)
		if !ok {
			// A nested construct contributes its own scalar args in order.
			if nested, ok := a.(ir.Construct); ok {
				inner, ok := constructValues(nested)
				if !ok {
					return nil, false
				}
				out = append(out, inner...)
				continue
			}
			return nil, false
		}
		out = append(out, vals...)
	}
	return out, true
}

// Lowering srgb8 in a surface body must produce constant constructs holding
// linear RGB (straight alpha) and no surviving srgb8/pow calls in the IR.
func TestLowerSRGB8FoldsToConstantConstructs(t *testing.T) {
	p, err := parse.Program([]byte(`material SRGB8Lower {
    surface(geo) -> color {
        let a = srgb8(255, 128, 10)
        let b = srgb8(0u, 11i, 255, 128)
        return a + b.rgb
    }
}`))
	if err != nil {
		t.Fatal(err)
	}
	mod, _, err := LowerProgram(p, 0)
	if err != nil {
		t.Fatal(err)
	}

	var constructs []ir.Construct
	var calls []string
	collectIRConstructs(reflect.ValueOf(mod.Fragment), &constructs, &calls)
	for _, name := range calls {
		if name == "srgb8" || name == "pow" {
			t.Fatalf("lowered IR still calls %q; srgb8 must fold to constants (calls %v)", name, calls)
		}
	}

	wantVec3 := []float32{srgb8WantLinear(255), srgb8WantLinear(128), srgb8WantLinear(10)}
	wantVec4 := []float32{srgb8WantLinear(0), srgb8WantLinear(11), srgb8WantLinear(255), 128.0 / 255.0}
	found := map[string]bool{}
	for _, c := range constructs {
		vals, ok := constructValues(c)
		if !ok || len(vals) == 0 {
			continue
		}
		match := func(want []float32) bool {
			if len(vals) != len(want) {
				return false
			}
			for i := range want {
				if math.Abs(float64(vals[i]-want[i])) > 1e-6 {
					return false
				}
			}
			return true
		}
		if match(wantVec3) {
			found["vec3"] = true
		}
		if match(wantVec4) {
			found["vec4"] = true
		}
	}
	if !found["vec3"] || !found["vec4"] {
		t.Fatalf("lowered fragment missing folded srgb8 constructs (vec3=%v vec4=%v): %+v", found["vec3"], found["vec4"], constructs)
	}
}

// The type checker validates srgb8 without decoding: the validation-only
// path (dst == nil) must not allocate (no slice, no pow conversion).
func TestSRGB8ValidationOnlyPathAllocs(t *testing.T) {
	call := hir.Call{Func: "srgb8", Args: []hir.Expr{
		hir.Lit{Value: 255},
		hir.IntLit{Value: 128},
		hir.UintLit{Value: 10},
		hir.Lit{Value: 128},
	}}
	if typ, err := srgb8Call(call, nil); err != nil || typ != ir.Vec4 {
		t.Fatalf("srgb8Call validation = %v, %v; want vec4, nil", typ, err)
	}
	allocs := testing.AllocsPerRun(100, func() {
		if _, err := srgb8Call(call, nil); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("validation-only srgb8Call allocated %v times per run, want 0", allocs)
	}
}

// Every backend emitted from the lowered module must be free of pow/srgb8
// executable code; only folded constants may remain.
func TestLowerSRGB8EmittedBackendsHaveNoPowOrSRGB8(t *testing.T) {
	p, err := parse.Program([]byte(`material SRGB8Emit {
    surface(geo) -> color {
        return srgb8(255, 128, 10, 255)
    }
}`))
	if err != nil {
		t.Fatal(err)
	}
	mod, _, err := LowerProgram(p, 0)
	if err != nil {
		t.Fatal(err)
	}

	emit := map[string]func(ir.Module) (string, error){
		"wgsl": wgsl.Emit,
		"glsl": func(m ir.Module) (string, error) {
			v, f, err := glsl.Emit(m)
			return v + f, err
		},
		"metal": metal.Emit,
		"gles": func(m ir.Module) (string, error) {
			v, f, err := gles.Emit(m)
			return v + f, err
		},
	}
	for name, emitOne := range emit {
		src, err := emitOne(mod)
		if err != nil {
			t.Fatalf("emit %s: %v", name, err)
		}
		if src == "" {
			t.Fatalf("emit %s: empty source", name)
		}
		for _, banned := range []string{"pow", "srgb8"} {
			if strings.Contains(src, banned) {
				t.Errorf("%s output contains %q; srgb8 must fold to constants:\n%s", name, banned, src)
			}
		}
	}
}
