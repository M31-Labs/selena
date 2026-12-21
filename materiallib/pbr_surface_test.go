package materiallib

import (
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/mslcheck"
	"m31labs.dev/selena/result"
	"m31labs.dev/selena/wgslcheck"
)

func TestPBRSurfaceModuleCompilesAcrossSurfaceTargets(t *testing.T) {
	functions, err := Functions(Module("pbr_surface"))
	if err != nil {
		t.Fatalf("load PBR surface module: %v", err)
	}
	want := []string{
		"mlPBRSurfaceDefault", "mlPBRApplyClearcoat", "mlPBRApplyIridescence",
		"mlPBRApplyTransmission", "mlPBRApplySheen", "mlPBRApplyAnisotropy",
		"mlPBRApplyDisplaceMotion",
	}
	found := make(map[string]bool, len(functions))
	for _, fn := range functions {
		found[fn.Name] = true
	}
	for _, name := range want {
		if !found[name] {
			t.Errorf("module is missing %s", name)
		}
	}

	source := []byte(`material PBRSurfaceModuleProbe kind surface {
    surface(geo) -> Surface {
        let base = mlPBRSurfaceDefault(vec3f(0.7, 0.4, 0.2), 0.35, 0.1)
        let coat = mlPBRApplyClearcoat(base, 0.8, 0.12)
        let film = mlPBRApplyIridescence(coat, 0.35, 1.3, 420.0)
        let glass = mlPBRApplyTransmission(film, 0.2)
        let soft = mlPBRApplySheen(glass, 0.25)
        return mlPBRApplyAnisotropy(soft, 0.3, 0.4)
    }
    vertex(geo) -> Displace {
        return displace(mlPBRApplyDisplaceMotion(geo.position, vec3f(0.0, 0.1, 0.0)), geo.normal)
    }
}`)
	targets := []result.Target{result.TargetWGSL, result.TargetMetal, result.TargetGLES}
	compiled, err := Compile(source, selena.CompileOptions{Targets: targets}, Module("pbr_surface"))
	if err != nil {
		t.Fatalf("compile module helper calls: %v", err)
	}
	if len(compiled.Artifacts) != len(targets) {
		t.Fatalf("got %d artifacts, want %d", len(compiled.Artifacts), len(targets))
	}
	for _, target := range targets {
		artifact, ok := compiled.Artifact(target)
		if !ok {
			t.Fatalf("missing %s artifact", target)
		}
		switch target {
		case result.TargetWGSL:
			if verdict := wgslcheck.Validate(artifact.Source); !verdict.OK() {
				t.Errorf("WGSL validation: %v", verdict.Err())
			}
		case result.TargetMetal:
			if _, err := mslcheck.Compile(artifact.Source); err != nil {
				t.Errorf("Metal validation: %v", err)
			}
		case result.TargetGLES:
			if strings.TrimSpace(artifact.Fragment) == "" {
				t.Error("GLES emitted an empty surface hook")
			}
		}
	}
}

func TestPBRSurfaceModuleNamesDoNotCollide(t *testing.T) {
	program, err := Link(structureProgramForPBR(), Module("pbr_surface"), Surface)
	if err != nil {
		t.Fatalf("link PBR surface helpers with existing surface helpers: %v", err)
	}
	if len(program.Funcs) == 0 {
		t.Fatal("link returned no helper functions")
	}
}

func structureProgramForPBR() hir.Program { return hir.Program{} }
