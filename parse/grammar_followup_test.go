package parse

import (
	"strings"
	"testing"

	"m31labs.dev/selena/hir"
)

func TestScientificNumbersInMaterialDefaults(t *testing.T) {
	src := `material Scale {
  param small: float = 2.5e-3
  param half: float = .5
  param large: float = 2E+2
  surface(geo) -> color { return rgb(small, half, large) }
}`
	mat, err := Material([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []float64{0.0025, 0.5, 200}
	if len(mat.Params) != len(want) {
		t.Fatalf("params = %v", mat.Params)
	}
	for i, param := range mat.Params {
		if value, ok := param.Default.(hir.Lit); !ok || value.Value != want[i] {
			t.Errorf("%s default = %#v, want %v", param.Name, param.Default, want[i])
		}
	}
}

func TestBlockCommentsRespectDivisionAndDiagnostics(t *testing.T) {
	source := `/* lead */
material Scale {
  /* between members */
  param scale: float = 2.0
  surface(geo) -> color {
    let v = scale / 2.0 /* another / and // */
    return rgb(v, v, v)
  }
}
`
	program, err := Program([]byte(source))
	if err != nil || len(program.Materials) != 1 || len(program.Materials[0].Params) != 1 {
		t.Fatalf("block comments altered the material: %+v, %v", program, err)
	}

	_, err = Material([]byte("/*\nparam wrong : vec4[8]\n*/\nmaterial {\n"))
	if err == nil || strings.Contains(err.Error(), "fixed-size array param") {
		t.Fatalf("diagnostic came from a comment: %v", err)
	}
	if _, err := Program([]byte(source + "/* unclosed")); err == nil {
		t.Fatal("unterminated block comment was accepted")
	}
}

func TestTrailingCommaInFunctionParametersAndArguments(t *testing.T) {
	source := "fn shade(r: float, g: float, b: float,\n) -> color { return rgb(r, g, b,\n) }\n" +
		"material Paint { surface(geo) -> color { return shade(1.0, 0.5, 0.25,\n) } }\n"
	program, err := Program([]byte(source))
	if err != nil || len(program.Materials) != 1 {
		t.Fatalf("trailing commas: %+v, %v", program, err)
	}
}
