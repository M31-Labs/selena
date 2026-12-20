package artifact

import (
	"encoding/hex"
	"encoding/json"
	"testing"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/result"
)

func TestDiffClassifiesMaterialChanges(t *testing.T) {
	previous := File{
		Options: Options{Targets: []result.Target{result.TargetGLSL, result.TargetWGSL}},
		Materials: []Material{
			diffMaterial("shader", bindings.Layout{Material: "shader"},
				Shader{Target: result.TargetGLSL, Source: "glsl"},
				Shader{Target: result.TargetWGSL, Source: "old wgsl"}),
			diffMaterial("layout", bindings.Layout{Material: "layout"},
				Shader{Target: result.TargetWGSL, Source: "same"}),
			diffMaterial("unchanged", bindings.Layout{Material: "unchanged"},
				Shader{Target: result.TargetWGSL, Source: "same"}),
			diffMaterial("removed", bindings.Layout{Material: "removed"},
				Shader{Target: result.TargetWGSL, Source: "same"}),
		},
	}
	next := File{
		Options: Options{Targets: []result.Target{result.TargetMetal, result.TargetWGSL, result.TargetGLSL}},
		Materials: []Material{
			diffMaterial("shader", bindings.Layout{Material: "shader"},
				Shader{Target: result.TargetGLSL, Source: "glsl"},
				Shader{Target: result.TargetWGSL, Source: "new wgsl"},
				Shader{Target: result.TargetMetal, Source: "metal"}),
			diffMaterial("layout", bindings.Layout{Material: "layout", WritesDepth: true},
				Shader{Target: result.TargetWGSL, Source: "same"}),
			diffMaterial("unchanged", bindings.Layout{Material: "unchanged"},
				Shader{Target: result.TargetWGSL, Source: "same"}),
			diffMaterial("added", bindings.Layout{Material: "added"},
				Shader{Target: result.TargetWGSL, Source: "new"}),
		},
	}

	diff := Diff(previous, next)
	if !diff.Changed {
		t.Fatal("diff reports no changes")
	}
	if len(diff.AddedTargets) != 1 || diff.AddedTargets[0] != result.TargetMetal || len(diff.RemovedTargets) != 0 {
		t.Fatalf("target changes: added %v removed %v", diff.AddedTargets, diff.RemovedTargets)
	}
	if got, want := len(diff.Materials), 5; got != want {
		t.Fatalf("got %d material diffs, want %d", got, want)
	}

	materials := make(map[string]MaterialDiff, len(diff.Materials))
	for _, material := range diff.Materials {
		materials[material.Name] = material
	}
	if got := materials["shader"]; got.Change != ChangeShaderOnly || got.LayoutChanged || len(got.ChangedShaders) != 2 {
		t.Fatalf("shader-only diff: %+v", got)
	} else {
		if got.ChangedShaders[0].Target != result.TargetMetal || got.ChangedShaders[0].PreviousSHA256 != "" || got.ChangedShaders[0].NextSHA256 == "" {
			t.Fatalf("new target digest: %+v", got.ChangedShaders[0])
		}
		if got.ChangedShaders[1].Target != result.TargetWGSL || got.ChangedShaders[1].PreviousSHA256 == got.ChangedShaders[1].NextSHA256 {
			t.Fatalf("shader digest change: %+v", got.ChangedShaders[1])
		}
		if decoded, err := hex.DecodeString(got.ChangedShaders[1].NextSHA256); err != nil || len(decoded) != 32 {
			t.Fatalf("next shader digest %q is not SHA-256", got.ChangedShaders[1].NextSHA256)
		}
	}
	if got := materials["layout"]; got.Change != ChangeLayoutBreaking || !got.LayoutChanged {
		t.Fatalf("layout diff: %+v", got)
	}
	if got := materials["unchanged"]; got.Change != ChangeUnchanged || got.LayoutChanged || len(got.ChangedShaders) != 0 {
		t.Fatalf("unchanged diff: %+v", got)
	}
	if got := materials["removed"]; got.Change != ChangeLayoutBreaking || got.Previous != true || got.Next || !got.LayoutChanged {
		t.Fatalf("removed material diff: %+v", got)
	}
	if got := materials["added"]; got.Change != ChangeLayoutBreaking || got.Previous || got.Next != true || !got.LayoutChanged {
		t.Fatalf("added material diff: %+v", got)
	}

	encoded, err := json.Marshal(diff)
	if err != nil {
		t.Fatal(err)
	}
	var decoded ArtifactDiff
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Materials) != len(diff.Materials) || decoded.Materials[0].Name != diff.Materials[0].Name {
		t.Fatalf("JSON diff round trip: %+v", decoded)
	}
}

func TestDiffUnchangedIsDeterministic(t *testing.T) {
	file := File{
		Options: Options{Targets: []result.Target{result.TargetWGSL, result.TargetGLSL}},
		Materials: []Material{
			diffMaterial("B", bindings.Layout{Material: "B"}, Shader{Target: result.TargetWGSL, Source: "b"}),
			diffMaterial("A", bindings.Layout{Material: "A"}, Shader{Target: result.TargetGLSL, Source: "a"}),
		},
	}
	got := Diff(file, file)
	if got.Changed || len(got.AddedTargets) != 0 || len(got.RemovedTargets) != 0 {
		t.Fatalf("identical artifact diff: %+v", got)
	}
	if len(got.Materials) != 2 || got.Materials[0].Name != "A" || got.Materials[1].Name != "B" {
		t.Fatalf("material order is not deterministic: %+v", got.Materials)
	}
}

func diffMaterial(name string, layout bindings.Layout, shaders ...Shader) Material {
	return Material{Name: name, Layout: layout, Shaders: shaders}
}
