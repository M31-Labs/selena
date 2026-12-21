package artifact

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/result"
)

func TestBuildPipelineManifestRoundTrips(t *testing.T) {
	manifest, err := BuildPipelineManifest(pipelineManifestTestFile())
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Version != PipelineManifestVersion {
		t.Fatalf("version = %d, want %d", manifest.Version, PipelineManifestVersion)
	}
	if len(manifest.Entries) != 6 {
		t.Fatalf("got %d entries, want 6: %+v", len(manifest.Entries), manifest.Entries)
	}
	if got := manifest.Entries[0].Material; got != "alpha" {
		t.Fatalf("first material = %q, want alpha", got)
	}
	if got := manifest.Entries[0].Stage; got != "fragment" {
		t.Fatalf("first stage = %q, want fragment", got)
	}
	for _, entry := range manifest.Entries {
		if entry.SpecializationConstants == nil || entry.RequiredWebGPUCapabilities == nil || entry.RequiredMetalCapabilities == nil {
			t.Fatalf("entry has non-canonical empty fields: %+v", entry)
		}
		if entry.ShaderSHA256 == "" || entry.BindGroupLayoutSHA256 == "" {
			t.Fatalf("entry has missing digest: %+v", entry)
		}
	}

	encoded, err := manifest.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := UnmarshalPipelineManifest(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded, manifest) {
		t.Fatalf("round-trip mismatch\n got: %#v\nwant: %#v", decoded, manifest)
	}
	var viaJSON PipelineManifest
	if err := json.Unmarshal(encoded, &viaJSON); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(viaJSON, manifest) {
		t.Fatalf("json.Unmarshal mismatch\n got: %#v\nwant: %#v", viaJSON, manifest)
	}
}

func TestPipelineManifestCanonicalJSON(t *testing.T) {
	first := PipelineManifest{
		Version: PipelineManifestVersion,
		Entries: []PipelineManifestEntry{
			pipelineManifestEntry("zeta", "module", result.TargetWGSL, "z", "layout-z"),
			pipelineManifestEntry("alpha", "fragment", result.TargetGLSL, "a-f", "layout-a"),
		},
	}
	first.Entries[0].SpecializationConstants = map[string]string{"z": "9", "a": "1"}
	first.Entries[0].RequiredWebGPUCapabilities = []string{"z-feature", "a-feature", "a-feature"}
	first.Entries[0].RequiredMetalCapabilities = []string{"metal-z", "metal-a"}

	second := PipelineManifest{
		Version: PipelineManifestVersion,
		Entries: []PipelineManifestEntry{
			pipelineManifestEntry("alpha", "fragment", result.TargetGLSL, "a-f", "layout-a"),
			pipelineManifestEntry("zeta", "module", result.TargetWGSL, "z", "layout-z"),
		},
	}
	second.Entries[1].SpecializationConstants = map[string]string{"a": "1", "z": "9"}
	second.Entries[1].RequiredWebGPUCapabilities = []string{"a-feature", "z-feature"}
	second.Entries[1].RequiredMetalCapabilities = []string{"metal-a", "metal-z"}

	got, err := first.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	gotAgain, err := second.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, gotAgain) {
		t.Fatalf("canonical encodings differ\nfirst:  %s\nsecond: %s", got, gotAgain)
	}
	if strings.Index(string(got), `"material":"alpha"`) > strings.Index(string(got), `"material":"zeta"`) {
		t.Fatalf("entries are not sorted: %s", got)
	}
	decoded, err := UnmarshalPipelineManifest(got)
	if err != nil {
		t.Fatal(err)
	}
	entry := decoded.Entries[1]
	if !reflect.DeepEqual(entry.RequiredWebGPUCapabilities, []string{"a-feature", "z-feature"}) {
		t.Fatalf("WebGPU capabilities = %v, want sorted unique values", entry.RequiredWebGPUCapabilities)
	}
	if !reflect.DeepEqual(entry.RequiredMetalCapabilities, []string{"metal-a", "metal-z"}) {
		t.Fatalf("Metal capabilities = %v, want sorted values", entry.RequiredMetalCapabilities)
	}
}

func TestBuildPipelineManifestDeterministicAcrossArtifactOrdering(t *testing.T) {
	firstFile := pipelineManifestTestFile()
	first, err := BuildPipelineManifest(firstFile)
	if err != nil {
		t.Fatal(err)
	}
	secondFile := pipelineManifestTestFile()
	for left, right := 0, len(secondFile.Materials)-1; left < right; left, right = left+1, right-1 {
		secondFile.Materials[left], secondFile.Materials[right] = secondFile.Materials[right], secondFile.Materials[left]
	}
	for i := range secondFile.Materials {
		shaders := secondFile.Materials[i].Shaders
		for left, right := 0, len(shaders)-1; left < right; left, right = left+1, right-1 {
			shaders[left], shaders[right] = shaders[right], shaders[left]
		}
	}
	second, err := BuildPipelineManifest(secondFile)
	if err != nil {
		t.Fatal(err)
	}
	firstJSON, err := first.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	secondJSON, err := second.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(firstJSON, secondJSON) {
		t.Fatalf("artifact ordering changed manifest\nfirst:  %s\nsecond: %s", firstJSON, secondJSON)
	}
	if first.Entries[0].BindGroupLayoutSHA256 != first.Entries[3].BindGroupLayoutSHA256 {
		t.Fatal("material name affected the binding layout signature")
	}
}

func TestDiffPipelineManifestsReportsAllChangeKinds(t *testing.T) {
	oldShader := pipelineManifestEntry("alpha", "module", result.TargetWGSL, "old shader", "old layout")
	newShader := pipelineManifestEntry("alpha", "module", result.TargetWGSL, "new shader", "new layout")
	oldShader.RequiredWebGPUCapabilities = []string{"shader-f16"}
	newShader.RequiredWebGPUCapabilities = []string{"subgroups"}
	removed := pipelineManifestEntry("gone", "module", result.TargetMetal, "removed shader", "removed layout")
	added := pipelineManifestEntry("new", "vertex", result.TargetGLSL, "added shader", "added layout")

	diff := DiffPipelineManifests(
		PipelineManifest{Version: PipelineManifestVersion, Entries: []PipelineManifestEntry{removed, oldShader}},
		PipelineManifest{Version: PipelineManifestVersion, Entries: []PipelineManifestEntry{added, newShader}},
	)
	if !diff.Changed {
		t.Fatal("diff.Changed = false, want true")
	}
	if len(diff.Added) != 1 || diff.Added[0].Material != "new" {
		t.Fatalf("added = %+v, want new entry", diff.Added)
	}
	if len(diff.Removed) != 1 || diff.Removed[0].Material != "gone" {
		t.Fatalf("removed = %+v, want gone entry", diff.Removed)
	}
	if len(diff.ShaderChanged) != 1 || diff.ShaderChanged[0].Previous.ShaderSHA256 != Hash([]byte("old shader")) || diff.ShaderChanged[0].Next.ShaderSHA256 != Hash([]byte("new shader")) {
		t.Fatalf("shader changes = %+v, want old/new alpha entries", diff.ShaderChanged)
	}
	if len(diff.LayoutChanged) != 1 || diff.LayoutChanged[0].Previous.BindGroupLayoutSHA256 != Hash([]byte("old layout")) {
		t.Fatalf("layout changes = %+v, want alpha layout change", diff.LayoutChanged)
	}
	if len(diff.CapabilitiesChanged) != 1 || !reflect.DeepEqual(diff.CapabilitiesChanged[0].Next.RequiredWebGPUCapabilities, []string{"subgroups"}) {
		t.Fatalf("capability changes = %+v, want alpha capability change", diff.CapabilitiesChanged)
	}

	unchanged := DiffPipelineManifests(
		PipelineManifest{Version: PipelineManifestVersion, Entries: []PipelineManifestEntry{newShader}},
		PipelineManifest{Version: PipelineManifestVersion, Entries: []PipelineManifestEntry{newShader}},
	)
	if unchanged.Changed || len(unchanged.ShaderChanged)+len(unchanged.LayoutChanged)+len(unchanged.CapabilitiesChanged) != 0 {
		t.Fatalf("identical manifests diff = %+v, want no changes", unchanged)
	}
}

func TestPipelineManifestRejectsMalformedData(t *testing.T) {
	manifest := PipelineManifest{Version: PipelineManifestVersion, Entries: []PipelineManifestEntry{
		pipelineManifestEntry("same", "module", result.TargetWGSL, "one", "layout"),
		pipelineManifestEntry("same", "module", result.TargetWGSL, "two", "layout"),
	}}
	if _, err := manifest.Marshal(); err == nil || !strings.Contains(err.Error(), "duplicate entry") {
		t.Fatalf("Marshal error = %v, want duplicate entry error", err)
	}
	if _, err := UnmarshalPipelineManifest([]byte(`{"version":1,"entries":[]} {}`)); err == nil {
		t.Fatal("UnmarshalPipelineManifest accepted trailing JSON")
	}
	if _, err := UnmarshalPipelineManifest([]byte(`{"version":2,"entries":[]}`)); err == nil {
		t.Fatal("UnmarshalPipelineManifest accepted unsupported version")
	}
}

func pipelineManifestEntry(material, stage string, target result.Target, shader, layout string) PipelineManifestEntry {
	return PipelineManifestEntry{
		Material:                   material,
		Stage:                      stage,
		Target:                     target,
		ShaderSHA256:               Hash([]byte(shader)),
		SpecializationConstants:    map[string]string{},
		RequiredWebGPUCapabilities: []string{},
		RequiredMetalCapabilities:  []string{},
		BindGroupLayoutSHA256:      Hash([]byte(layout)),
	}
}

func pipelineManifestTestFile() File {
	targets := []result.Target{result.TargetWGSL, result.TargetGLSL}
	return File{
		Schema:  Schema,
		Source:  Source{Path: "pipeline.sel", SHA256: Hash([]byte("source"))},
		Default: "alpha",
		Options: Options{Targets: targets},
		Materials: []Material{
			{
				Name:   "zeta",
				Layout: bindings.Layout{Material: "zeta"},
				Shaders: []Shader{
					{Target: result.TargetGLSL, Vertex: "zeta vertex", Fragment: "zeta fragment"},
					{Target: result.TargetWGSL, Source: "zeta module"},
				},
			},
			{
				Name:   "alpha",
				Layout: bindings.Layout{Material: "alpha"},
				Shaders: []Shader{
					{Target: result.TargetWGSL, Source: "alpha module"},
					{Target: result.TargetGLSL, Vertex: "alpha vertex", Fragment: "alpha fragment"},
				},
			},
		},
	}
}
