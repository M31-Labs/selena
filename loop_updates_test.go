package selena

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/selena/parse"
	"m31labs.dev/selena/wgslcheck"
)

func TestCompoundMatchesExpandedShader(t *testing.T) {
	for _, op := range []string{"+", "-", "*", "/", "&", "|", "^", "<<", ">>"} {
		t.Run(op, func(t *testing.T) {
			src := "material Accumulate { surface(geo) -> color { var bits = 9u bits OP (2u + 1u) return rgb(float(bits), 0.0, 0.0) } }"
			compile := func(write string) Result {
				t.Helper()
				res, err := Compile([]byte(strings.Replace(src, "OP", write, 1)), CompileOptions{})
				if err != nil {
					t.Fatal(err)
				}
				return res
			}
			short := compile("/* before */ " + op + "= /* after */")
			long := compile("= bits " + op)
			want := 4
			if strings.ContainsAny(op, "&|^<>") {
				want = 3
				if _, ok := short.Artifact(TargetGLSL); ok {
					t.Fatal("bitwise operators require GLSL ES 3.00")
				}
				if _, err := Compile([]byte(strings.Replace(src, "OP", op+"=", 1)), CompileOptions{Targets: []Target{TargetGLSL}}); err == nil {
					t.Fatal("accepted a bitwise operator for GLSL ES 1.00")
				}
			}
			if len(short.Artifacts) != want || !reflect.DeepEqual(short.Artifacts, long.Artifacts) {
				t.Fatalf("%s= changed generated shaders", op)
			}
		})
	}
}

func TestContinueAcrossTargets(t *testing.T) {
	src, err := os.ReadFile("examples/ripple-bands.sel")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Compile(src, CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wgsl, _ := res.Artifact(TargetWGSL)
	if err := wgslcheck.Validate(wgsl.Source).Err(); err != nil {
		t.Fatal(err)
	}
	for _, target := range AllTargets() {
		a, ok := res.Artifact(target)
		shader := a.Source + a.Fragment
		if !ok || strings.Count(shader, "continue;") != 1 || !strings.Contains(shader, "for (") {
			t.Errorf("%s: missing loop or continue", target)
		}
	}
}

func TestIndexedUpdateEvaluatesSubscriptOnce(t *testing.T) {
	res, err := Compile([]byte(`material Bins {
 surface(geo) -> color {
 var bins : array<float, 2>
 bins[0i] = 0.0
 bins[1i] = 0.0
 let selenaLib0 = 1i
 bins[selenaLib0 - 1i] += 1.0 + 2.0
 return rgb(bins[0i], bins[1i], 0.0)
 }
 }`), CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range res.Artifacts {
		shader := a.Source + a.Fragment
		if strings.Count(shader, "selenaLib0") != 2 || strings.Count(shader, "bins[selenaLib1]") != 2 {
			t.Errorf("%s: index must be bound once and reused:\n%s", a.Target, shader)
		}
	}
}

func TestContinueWithLibraryUpdate(t *testing.T) {
	p, err := parse.Program([]byte(`fn advance(x:int) -> int { return x + 1i }
 material Skip {
 surface(geo) -> color {
 var sum = 0.0
 for (var i = 0i; i < 4i; i = advance(i)) {
 if (i == 1i) { continue }
 sum += 0.1
 }
 return rgb(sum, sum, sum)
 }
 }`))
	if err != nil {
		t.Fatal(err)
	}
	p.Funcs[0].BindLocals = true
	res, err := CompileProgram(p, CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range res.Artifacts {
		src := a.Source + a.Fragment
		entry, update, guard, skip := strings.Index(src, "for ("), strings.Index(src, "i = selenaLib"), strings.Index(src, "break;"), strings.Index(src, "continue;")
		if entry < 0 || update <= entry || guard <= update || skip <= guard || strings.Count(src, "i = selenaLib") != 1 {
			t.Errorf("%s: expected exactly one guarded update on re-entry before the condition and continue:\n%s", a.Target, src)
		}
	}
}

func TestLoopUpdateDiagnostics(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{"continue", "continue is only valid"},
		{"if (true) { continue }", "continue is only valid"},
		{"let x = 0.0 x += 1.0", "immutable"},
		{"var x = 0u x <<= 32u", "out of range"},
		{"var x = 0i x += 1.0", "not defined"},
		{"for (var i = 0i; i < 3i; j = i + 1i) {}", "loop variable"},
		{"var x = false x *= true", "numeric"},
	} {
		_, err := Compile([]byte("material Invalid { surface(geo) -> color { "+tc.body+" return rgb(1,0,0) } }"), CompileOptions{})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %s", tc.body, err, tc.want)
		}
	}
}

func TestLoopBlockScope(t *testing.T) {
	const start = "material Scope { surface(geo) -> color { var total = 0.0 "
	const end = " return rgb(total,total,total) } }"
	const loop = "for (var i = 0i; i < 3i; i += 1i) { let stepSize = 0.1 total += stepSize } "
	for _, src := range []string{loop + loop, "if (total == 0.0) { let v = 0.1 total += v } else { let v = 0.3 total -= v }"} {
		if _, err := Compile([]byte(start+src+end), CompileOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, src := range []string{loop + "i += 1i", loop + "total += stepSize", "if (total == 0.0) { var v = 1.0 } else { v *= 2.0 }", "if (true) { var bins : array<float, 2> } bins[0i] += 1.0"} {
		if _, err := Compile([]byte(start+src+end), CompileOptions{}); err == nil {
			t.Errorf("accepted out of scope reference in %q", src)
		}
	}
}

func TestWebGL1LoopHeaders(t *testing.T) {
	for _, tc := range []struct{ update, want string }{
		{"i += 1i", "i += 1"},
		{"i = i + 1i", "i += 1"},
		{"i -= 2i", "i -= 2"},
		{"i = i - 2i", "i -= 2"},
	} {
		init, cond := "0i", "i < 4i"
		if strings.Contains(tc.update, "-") {
			init, cond = "4i", "i > 0i"
		}
		src := "material Header { surface(geo) -> color { var gain = 0.0 for (var i = " + init + "; " + cond + "; " + tc.update + ") { gain += 0.1 } return rgb(gain,0,0) } }"
		r, err := Compile([]byte(src), CompileOptions{})
		if err != nil {
			t.Fatal(err)
		}
		a, _ := r.Artifact(TargetGLSL)
		if !strings.Contains(a.Fragment, "; "+tc.want+") {") {
			t.Errorf("invalid WebGL 1 update for %q:\n%s", tc.update, a.Fragment)
		}
	}
}

func TestElseIfMatchesNestedBranches(t *testing.T) {
	const src = `material Mask {
 surface(geo) -> color {
 var glow = 0.0
 for (var i = 0i; i < 5i; i += 1i) {
 if (i == 0i) { continue }
 BRANCH
 }
 return rgb(glow, 0.0, 0.0)
 }
 }`
	compile := func(branch string) Result {
		t.Helper()
		res, err := Compile([]byte(strings.Replace(src, "BRANCH", branch, 1)), CompileOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	chain := compile(`else /* dim */ if (i < 2i) { glow += 0.1 }
 else if (i < 4i) { glow += 0.2 } else { break }`)
	nested := compile(`else { if (i < 2i) { glow += 0.1 }
 else { if (i < 4i) { glow += 0.2 } else { break } } }`)
	if !reflect.DeepEqual(chain.Artifacts, nested.Artifacts) {
		t.Fatal("else-if chain changed the generated branches")
	}
}
