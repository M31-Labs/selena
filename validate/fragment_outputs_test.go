package validate

import (
	"os"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/internal/shadertest"
	"m31labs.dev/selena/mslcheck"
)

// Validate the retained goldens themselves, in addition to the corpus test that
// compares them with fresh compiler output. WebGL 1's draw-buffers extension
// is not implemented by glslang; its emitted source remains golden-tested.
func TestFragmentOutputGoldensValidate(t *testing.T) {
	for _, name := range []string{"fragment-two", "fragment-four", "fragment-depth", "fragment-mesh-depth"} {
		t.Run(name, func(t *testing.T) {
			read := func(ext string) string {
				t.Helper()
				data, err := os.ReadFile("../testdata/conformance/golden/" + name + "." + ext)
				if err != nil {
					t.Fatal(err)
				}
				return string(data)
			}
			t.Run("wgsl-naga", func(t *testing.T) { shadertest.Shader(t, "naga", read("wgsl"), ".wgsl", nil) })
			t.Run("gles-vertex-glslang", func(t *testing.T) { shadertest.Shader(t, "glslangValidator", read("gles.vert"), ".vert", nil) })
			t.Run("gles-fragment-glslang", func(t *testing.T) { shadertest.Shader(t, "glslangValidator", read("gles.frag"), ".frag", nil) })
			t.Run("metal-xcrun", func(t *testing.T) {
				r, err := mslcheck.Compile(read("metal"))
				if err != nil {
					t.Fatalf("%v\n%s", err, r.Output)
				}
				if r.Skipped {
					t.Skip("xcrun metal: not installed")
				}
			})
		})
	}
}

func TestFragmentOutputAdditionalVariantsValidate(t *testing.T) {
	cases := map[string]string{
		"integers": `material IDs kind screen {
            output objectID : uint
            output category : int
            depth z : float
            surface(s) -> Fragment { return Fragment(7u, 2i, 0.5) }
        }`,
		"mesh-depth-only":   `material DepthOnly { depth z : float surface(g) -> Fragment { return Fragment(0.5) } }`,
		"screen-depth-only": `material DepthOnly kind screen { depth z : float surface(s) -> Fragment { return Fragment(0.5) } }`,
		"depth-first": `material DepthFirst kind screen {
            depth z : float
            output coverage : float location 3
            output auxiliary : vec2
            surface(s) -> Fragment { return Fragment(0.5, 1.0, s.uv) }
        }`,
		"inherited": `material Base kind screen {
            output albedo : vec4
            output auxiliary : vec2
            surface(s) -> Fragment { return Fragment(vec4f(1.0, 0.0, 0.0, 1.0), s.uv) }
        }
        material Child extends Base kind screen {
            surface(s) -> Fragment { return super.surface(s) }
        }`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			r, err := selena.Compile([]byte(src), selena.CompileOptions{Targets: []selena.Target{selena.TargetWGSL, selena.TargetGLES, selena.TargetMetal}})
			if err != nil {
				t.Fatal(err)
			}
			w, _ := r.Artifact(selena.TargetWGSL)
			g, _ := r.Artifact(selena.TargetGLES)
			t.Run("wgsl", func(t *testing.T) { shadertest.Shader(t, "naga", w.Source, ".wgsl", nil) })
			t.Run("gles-vertex", func(t *testing.T) { shadertest.Shader(t, "glslangValidator", g.Vertex, ".vert", nil) })
			t.Run("gles-fragment", func(t *testing.T) { shadertest.Shader(t, "glslangValidator", g.Fragment, ".frag", nil) })
		})
	}
}
