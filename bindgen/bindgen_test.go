package bindgen

import (
	"bytes"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/lower"
	"m31labs.dev/selena/parse"
)

const testSource = `material Packed {
    // @range(0, 2) @preset("Dim", scalar=0.5)
    param scalar : float = 1.25
    param uv : vec2 = vec2(0.25, 0.75)
    param direction : vec3
    param tint4 : vec4
    param colorValue : color = rgb(0.2, 0.4, 0.6)
    param matrix : mat4
    param weights : array<float, 3>
    surface(geo) -> color {
        return rgb(0.0, 0.0, 0.0)
    }
}`

func TestGeneratePackingParityAndZeroAllocations(t *testing.T) {
	generated, err := Generate([]byte(testSource), Options{PackageName: "generated", TypeName: "PackedUniforms"})
	if err != nil {
		t.Fatal(err)
	}
	if generated.StructName != "PackedUniforms" || generated.ByteSize == 0 || generated.FloatCount != generated.ByteSize/4 {
		t.Fatalf("unexpected generated summary: %+v", generated)
	}
	if generated.FieldCount < 8 {
		t.Fatalf("expected material and implicit uniforms, got %d fields", generated.FieldCount)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "generated.go", generated.Code, parser.AllErrors); err != nil {
		t.Fatalf("generated code does not parse: %v\n%s", err, generated.Code)
	}

	program, err := parse.Program([]byte(testSource))
	if err != nil {
		t.Fatal(err)
	}
	_, layout, err := lower.LowerWith(program.Materials[0], program.Funcs)
	if err != nil {
		t.Fatal(err)
	}
	values := make(map[string]any, len(layout.UniformBlock.Fields))
	assignments := make([]string, 0, len(layout.UniformBlock.Fields))
	for fieldIndex, field := range layout.UniformBlock.Fields {
		components, ok := uniformComponents(field.Type)
		if !ok {
			t.Fatalf("unexpected layout type %q", field.Type)
		}
		count := field.Count
		if count <= 1 {
			count = 1
		}
		fieldValues := make([]float32, components*count)
		for i := range fieldValues {
			fieldValues[i] = float32(fieldIndex*3+i+1) / 7
		}
		values[field.Name] = fieldValues
		goName := testExportedIdent(field.Name)
		assignments = append(assignments, fmt.Sprintf("v.%s = [%d]float32{%s}", goName, len(fieldValues), floatList(fieldValues)))
		if field.Type == "float" && count == 1 {
			assignments[len(assignments)-1] = fmt.Sprintf("v.%s = %s", goName, floatList(fieldValues))
		}
	}
	wantBytes, err := bindings.PackUniforms(layout, values)
	if err != nil {
		t.Fatal(err)
	}
	if len(wantBytes) != generated.ByteSize {
		t.Fatalf("layout pack size=%d generated size=%d", len(wantBytes), generated.ByteSize)
	}
	wantWords := make([]uint32, len(wantBytes)/4)
	for i := range wantWords {
		wantWords[i] = uint32(wantBytes[i*4]) | uint32(wantBytes[i*4+1])<<8 | uint32(wantBytes[i*4+2])<<16 | uint32(wantBytes[i*4+3])<<24
	}

	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module generatedtest\n\ngo 1.20\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "bindgen.go"), generated.Code, 0o644); err != nil {
		t.Fatal(err)
	}
	testCode := generatedPackingTest(assignments, wantBytes, wantWords, generated.FloatCount)
	if err := os.WriteFile(filepath.Join(tmp, "bindgen_test.go"), []byte(testCode), 0o644); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("go", "test", "-count=1", ".")
	command.Dir = tmp
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("generated package test failed: %v\n%s", err, output)
	}
}

func TestGenerateDeterministicAndUsesLayoutOffsets(t *testing.T) {
	first, err := Generate([]byte(testSource), Options{PackageName: "uniforms"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := Generate([]byte(testSource), Options{PackageName: "uniforms"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first.Code, second.Code) {
		t.Fatal("generation is not byte-for-byte deterministic")
	}
	program, err := parse.Program([]byte(testSource))
	if err != nil {
		t.Fatal(err)
	}
	_, layout, err := lower.LowerWith(program.Materials[0], program.Funcs)
	if err != nil {
		t.Fatal(err)
	}
	directionOffset := -1
	for _, field := range layout.UniformBlock.Fields {
		if field.Name == "direction" {
			directionOffset = field.Offset
			if field.Offset%16 != 0 || field.Size != 12 {
				t.Fatalf("vec3 layout does not retain std140 padding: %+v", field)
			}
			if !strings.Contains(string(first.Code), fmt.Sprintf("dst[%d] = v.Direction[2]", field.Offset/4+2)) {
				t.Fatalf("generated packer does not use vec3 offset %d", field.Offset)
			}
		}
		if field.Name == "tint4" {
			if field.Offset%16 != 0 || field.Size != 16 {
				t.Fatalf("vec4 layout does not retain 16-byte size: %+v", field)
			}
			if directionOffset < 0 || field.Offset != directionOffset+16 {
				t.Fatalf("vec3 was not padded to the next 16-byte boundary: vec3=%d vec4=%d", directionOffset, field.Offset)
			}
		}
	}
	if !strings.Contains(string(first.Code), `Selena @preset("Dim", scalar=0.5)`) {
		t.Fatalf("generated source omitted @preset metadata:\n%s", first.Code)
	}
	if !strings.Contains(string(first.Code), "Scalar:") || !strings.Contains(string(first.Code), "1.25") || !strings.Contains(string(first.Code), "Uv:") || !strings.Contains(string(first.Code), "[2]float32{0.25, 0.75}") {
		t.Fatalf("generated defaults are missing:\n%s", first.Code)
	}
}

func TestGenerateRejectsUnknownMaterialAndInvalidNames(t *testing.T) {
	if _, err := Generate([]byte(testSource), Options{MaterialName: "Missing"}); err == nil || !strings.Contains(err.Error(), `unknown material "Missing"`) {
		t.Fatalf("unknown material error = %v", err)
	}
	if _, err := Generate([]byte(testSource), Options{PackageName: "bad-name"}); err == nil {
		t.Fatal("invalid package name was accepted")
	}
}

func generatedPackingTest(assignments []string, wantBytes []byte, wantWords []uint32, floatCount int) string {
	var source strings.Builder
	source.WriteString("package generated\n\nimport (\"bytes\"; \"math\"; \"testing\")\n\nfunc TestPacking(t *testing.T) {\n v := DefaultPackedUniforms()\n")
	for _, assignment := range assignments {
		fmt.Fprintf(&source, " %s\n", assignment)
	}
	fmt.Fprintf(&source, " floats := make([]float32, %d)\n", floatCount)
	source.WriteString(" if err := v.PackInto(floats); err != nil { t.Fatal(err) }\n")
	source.WriteString(" wantWords := []uint32{")
	for _, word := range wantWords {
		fmt.Fprintf(&source, "0x%08x,", word)
	}
	source.WriteString("}\n for i, got := range floats { if math.Float32bits(got) != wantWords[i] { t.Fatalf(\"word %d: got %#08x want %#08x\", i, math.Float32bits(got), wantWords[i]) } }\n")
	source.WriteString(" gotBytes := make([]byte, v.ByteSize())\n if err := v.PackBytesInto(gotBytes); err != nil { t.Fatal(err) }\n")
	source.WriteString(" wantBytes := []byte{")
	for _, value := range wantBytes {
		fmt.Fprintf(&source, "0x%02x,", value)
	}
	source.WriteString("}\n if !bytes.Equal(gotBytes, wantBytes) { t.Fatal(\"PackBytesInto differs from bindings.PackUniforms\") }\n")
	source.WriteString(" if allocations := testing.AllocsPerRun(100, func() { if err := v.PackInto(floats); err != nil { panic(err) } }); allocations != 0 { t.Fatalf(\"PackInto allocated %v times\", allocations) }\n")
	source.WriteString(" bad := v; bad.Scalar = float32(math.NaN()); if bad.Validate() == nil { t.Fatal(\"Validate accepted NaN\") }; bad.Scalar = 2.1; if bad.Validate() == nil { t.Fatal(\"Validate accepted value outside @range\") }\n")
	source.WriteString("}\n")
	return source.String()
}

func floatList(values []float32) string {
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = strconv.FormatFloat(float64(value), 'g', -1, 32)
	}
	return strings.Join(parts, ", ")
}

func testExportedIdent(value string) string {
	parts := strings.FieldsFunc(value, func(r rune) bool { return r == '_' || r == '-' })
	for i, part := range parts {
		if part == "" {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, "")
}
