package pipeline

import (
	"bytes"
	"strings"
	"testing"

	computeir "m31labs.dev/selena/compute/ir"
	"m31labs.dev/selena/parse"
)

func TestSplitMixedPreservesPositions(t *testing.T) {
	const src = `// compute { ignored
fn compute(a: float) -> float { return a }
compute /* ignored { /* nested } */ } */ {
    @group(0) @binding(0) storage read_write data: []f32;
    @workgroup(32) kernel advance(id: global_invocation_id) {
        if id.x < arrayLength(&data) {
            data[id.x] = 1.0;
        }
    }
}
material compute {
    // } compute { αβ
    param value : float
    surface(geo) -> color { return rgb(value, value, value) }
}
compute {
    /* } /* ignored { */ */
    @workgroup(8) kernel clear(id: global_invocation_id) {
        data[id.x] = 0.0;
    }
}
`
	input := []byte(strings.ReplaceAll(src, "\n", "\r\n"))
	before := bytes.Clone(input)
	m, k, err := Split(input)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(input, before) {
		t.Fatal("Split modified its input")
	}
	for _, side := range [][]byte{m, k} {
		if len(side) != len(input) {
			t.Fatalf("source length %d, want %d", len(side), len(input))
		}
		for i, c := range input {
			if side[i] != c && (side[i] != ' ' || c == '\n' || c == '\r') {
				t.Fatalf("changed byte %d from %d to %d", i, c, side[i])
			}
		}
	}
	for _, decl := range []string{"fn compute", "material compute"} {
		if bytes.Index(m, []byte(decl)) != bytes.Index(input, []byte(decl)) || bytes.Contains(k, []byte(decl)) {
			t.Errorf("misplaced %q", decl)
		}
	}
	if bytes.Contains(m, []byte("kernel")) || bytes.Contains(k, []byte("compute")) {
		t.Fatal("declarations leaked across stages")
	}
	program, err := parse.Program(m)
	if err != nil {
		t.Fatal(err)
	}
	if len(program.Materials) != 1 || len(program.Funcs) != 1 {
		t.Fatalf("lost material declarations: %s", m)
	}
	mod, err := ParseCompute(k)
	if err != nil {
		t.Fatal(err)
	}
	if len(mod.Kernels) != 2 || len(mod.Bindings) != 1 {
		t.Fatal("expected two kernels sharing one binding")
	}
	got := computeir.StmtSpan(mod.Kernels[1].Body[0])
	prefix, _, ok := bytes.Cut(input, []byte("data[id.x] = 0.0"))
	if !ok {
		t.Fatal("missing test statement")
	}
	line := bytes.Count(prefix, []byte("\n")) + 1
	col := len(prefix) - bytes.LastIndexByte(prefix, '\n')
	if got.Line != line || got.Col != col {
		t.Fatalf("compute location = %+v, want %d:%d", got, line, col)
	}
}

func TestSplitSeparateSources(t *testing.T) {
	const material = `/* compute {} */ material compute_twice { param compute: float }`
	m, k, err := Split([]byte(material))
	if err != nil || string(m) != material || k != nil {
		t.Fatalf("material only: %s, %s, %v", m, k, err)
	}
	m, k, err = Split([]byte("// test\ncompute // { }\n{ @workgroup(1) kernel main() { return; } }"))
	if err != nil || m != nil || !bytes.Contains(k, []byte("kernel main")) {
		t.Fatalf("compute only: %s, %s, %v", m, k, err)
	}
	m, k, err = Split([]byte(" // comment\n/* } */ "))
	if err != nil || m != nil || k != nil {
		t.Fatalf("comments only: %s, %s, %v", m, k, err)
	}
}

func TestSplitMalformed(t *testing.T) {
	for src, want := range map[string]string{
		"compute":                    "1:1: expected",
		"compute\n  fn":              "2:3: expected",
		"compute {}\n}":              "2:1: unexpected",
		"compute { /*":               "1:11: unterminated",
		"compute { /* /* */":         "1:11: unterminated",
		"\ncompute { kernel x() { }": "2:9: unclosed",
		"material Foo {":             "1:14: unclosed",
	} {
		if _, _, err := Split([]byte(src)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Split(%q) error = %v, want %q", src, err, want)
		}
	}
}

func TestParseComputeRejectsInvalidModules(t *testing.T) {
	for _, src := range []string{
		"", "// comment", "compute {}", "compute { @workgroup(1) kernel f() {",
		"compute { @group(0) @binding(0) storage read a: []f32; }",
		"compute { @workgroup(0) kernel main() {} }",
		"compute { @workgroup(1) kernel main() { let v = missing; } }",
		"compute { @workgroup(1) kernel a() {} } compute { @workgroup(1) kernel a() {} }",
		"compute { @group(0) @binding(0) storage read a: []f32; @workgroup(1) kernel a() {} }",
		"compute { @group(0) @binding(0) storage read a: []f32; @group(0) @binding(0) storage read b: []f32; @workgroup(1) kernel f() {} }",
	} {
		_, k, err := Split([]byte(src))
		if err == nil {
			_, err = ParseCompute(k)
		}
		if err == nil {
			t.Errorf("accepted malformed module %q", src)
		}
	}
}
