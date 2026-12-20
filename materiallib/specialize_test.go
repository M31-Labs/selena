package materiallib

import (
	"strings"
	"testing"

	"m31labs.dev/selena/emit/metal"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/mslcheck"
	"m31labs.dev/selena/wgslcheck"
)

func TestLinkSpecializedPrunesBindingsAndEmitsValidTargets(t *testing.T) {
	source := `material Specialized {
    param choose: float = 1.0
    param dead: float = 8.0
    param deadTex: texture2d
    surface(geo) -> color {
        var color = rgb(0.0, 0.0, 0.0)
        if (choose > 0.0) {
            color = rgb(0.25 + 0.5 * 2.0, 0.1, 0.2)
        } else {
            color = rgb(9.0, 9.0, 9.0)
        }
        return color
    }
}`
	module, layout, err := LinkSpecialized(source, SpecializeOptions{
		Constants: map[string]hir.SpecValue{"choose": hir.SpecFloat(1)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(module.Textures) != 0 || len(layout.Textures) != 0 {
		t.Fatalf("dead texture survived: module=%#v layout=%#v", module.Textures, layout.Textures)
	}
	for _, field := range layout.UniformBlock.Fields {
		if field.Name == "choose" || field.Name == "dead" {
			t.Errorf("dead/specialized uniform %q survived layout", field.Name)
		}
	}
	for _, binding := range module.Uniforms {
		if binding.Name == "choose" || binding.Name == "dead" {
			t.Errorf("dead/specialized uniform %q survived IR", binding.Name)
		}
	}
	wgslSource, err := wgsl.Emit(module)
	if err != nil {
		t.Fatal(err)
	}
	if checked := wgslcheck.Validate(wgslSource); !checked.OK() {
		t.Fatalf("WGSL validation failed: %v\n%s", checked.Errors(), wgslSource)
	}
	if strings.Contains(wgslSource, "9.0") {
		t.Fatal("unreachable branch remains in WGSL")
	}
	metalSource, err := metal.Emit(module)
	if err != nil {
		t.Fatal(err)
	}
	checkedMSL, err := mslcheck.Compile(metalSource)
	if err != nil {
		t.Fatalf("MSL validation failed: %v\n%s", err, checkedMSL.Output)
	}
	if !checkedMSL.Skipped && checkedMSL.Output != "" {
		t.Fatalf("unexpected MSL compiler output: %s", checkedMSL.Output)
	}
}
