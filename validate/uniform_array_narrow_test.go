package validate

import (
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/internal/shadertest"
)

// WGSL requires the element stride of an array in the uniform address space
// to be a multiple of 16, so array<f32, N> does not validate. Narrow array
// params (float, vec2, int, uint) must emit vec4 elements on every material
// kind that has a WGSL uniform block, and naga must accept the result.
func TestNarrowUniformArraysValidateWithNaga(t *testing.T) {
	const arrays = `
    param w : array<float, 4>
    param o : array<vec2, 3>
`
	cases := map[string]string{
		"mesh": `material M {` + arrays + `
    surface(geo) -> color {
        let k = 1i
        let p = o[k]
        return rgb(w[k], p.x, p.y)
    }
}`,
		"screen": `material M kind screen {` + arrays + `
    surface(screen) -> color {
        let k = 1i
        let p = o[k]
        return rgb(w[k], p.x, p.y)
    }
}`,
		"post": `material M kind post {` + arrays + `
    surface(post) -> color {
        let k = 1i
        let p = o[k]
        return rgb(w[k], p.x, p.y)
    }
}`,
		"feedback": `material M kind feedback {` + arrays + `
    state s
    feedback(cell) -> vec4 {
        let k = 1i
        let p = o[k]
        return vec4f(w[k], p.x, p.y, 1.0)
    }
}`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			r, err := selena.Compile([]byte(src), selena.CompileOptions{})
			if err != nil {
				t.Fatal(err)
			}
			a, ok := r.Artifact(selena.TargetWGSL)
			if !ok {
				t.Fatal("no WGSL artifact")
			}
			for _, want := range []string{"w : array<vec4<f32>, 4>", "o : array<vec4<f32>, 3>", ".x", ".xy"} {
				if !strings.Contains(a.Source, want) {
					t.Errorf("WGSL lacks %q:\n%s", want, a.Source)
				}
			}
			if strings.Contains(a.Source, "array<f32,") || strings.Contains(a.Source, "array<vec2<f32>, 3>,") {
				t.Errorf("WGSL still has a narrow uniform array:\n%s", a.Source)
			}
			shadertest.Shader(t, "naga", a.Source, ".wgsl", nil)
		})
	}
}
