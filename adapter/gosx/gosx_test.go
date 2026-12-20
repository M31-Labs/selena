package gosx

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	gscene "m31labs.dev/gosx/scene"
	"m31labs.dev/gosx/scene/capability"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/parse"
	"m31labs.dev/selena/result"
)

// TestSelenaMaterialServesAllBackends runs the real GoSX WebGPU honesty-gate
// resolver on a selena-produced IRMaterial and proves every backend is served:
// because selena fills both the GLSL and WGSL slots from one source, the gate
// never degrades the material.
func TestSelenaMaterialServesAllBackends(t *testing.T) {
	im, layout, err := Material(hir.DirectionalDiffuse(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if im.Kind != "custom" || im.Name != "DirectionalDiffuse" {
		t.Fatalf("unexpected IRMaterial header: kind=%q name=%q", im.Kind, im.Name)
	}
	for name, v := range map[string]string{
		"CustomVertex":       im.CustomVertex,
		"CustomFragment":     im.CustomFragment,
		"CustomVertexWGSL":   im.CustomVertexWGSL,
		"CustomFragmentWGSL": im.CustomFragmentWGSL,
	} {
		if v == "" {
			t.Errorf("%s is empty — that backend would be degraded by the honesty gate", name)
		}
	}
	if layout.UniformBlock.Size != 144 {
		t.Errorf("descriptor uniform block = %d bytes, want 144", layout.UniformBlock.Size)
	}
	if im.ShaderBackend != "selena" {
		t.Errorf("ShaderBackend = %q, want %q", im.ShaderBackend, "selena")
	}
	for _, target := range []string{"wgsl", "glsl", "metal"} {
		if _, ok := im.ShaderProgram(target); !ok {
			t.Errorf("ShaderProgram(%q) missing or empty", target)
		}
	}

	src := capability.CustomMaterialSources{
		GLSL: im.CustomVertex != "" || im.CustomFragment != "",
		WGSL: im.CustomVertexWGSL != "" || im.CustomFragmentWGSL != "",
	}
	served := capability.PresenceResolver{}.Serves(src)
	if len(served) == 0 {
		t.Fatal("resolver returned no backends")
	}
	for b, ok := range served {
		if !ok {
			t.Errorf("backend %v NOT served — the gate would degrade this selena material", b)
		}
	}
}

func TestTexturedAdapts(t *testing.T) {
	im, _, err := Material(hir.Textured(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if im.CustomFragmentWGSL == "" || im.CustomFragment == "" {
		t.Fatalf("textured material slots not filled: %+v", im.Name)
	}
}

func TestDefaultsPopulateCustomUniforms(t *testing.T) {
	im, layout, err := Material(hir.Defaults(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(layout.UniformBlock.Defaults) != 2 {
		t.Fatalf("descriptor defaults = %+v, want 2", layout.UniformBlock.Defaults)
	}
	if got := im.CustomUniforms["gain"]; got != float32(1) {
		t.Fatalf("gain default = %#v, want float32(1)", got)
	}
	wantColor := []float32{0.78, 0.42, 0.98}
	if got := im.CustomUniforms["baseColor"]; !reflect.DeepEqual(got, wantColor) {
		t.Fatalf("baseColor default = %#v, want %#v", got, wantColor)
	}
}

// contextDefaultMaterial declares a context field with a fallback default —
// the "context uniform" design's §3.1 native/test-oracle fallback, which must
// NEVER surface as an author-facing customUniforms default (C9): unlike a
// param default, a context default only backstops a host that omits the
// field, and shipping it in customUniforms could shadow a real per-frame
// host-supplied value.
func contextDefaultMaterial() hir.Material {
	return hir.Material{
		Name: "ContextDefaultMaterial",
		Context: []hir.ContextField{
			{Name: "gridResolution", Type: hir.Float, Default: hir.Lit{Value: 64.0}},
		},
		Surface: hir.Func{
			Geo: "geo",
			Result: hir.Call{Func: "rgb", Args: []hir.Expr{
				hir.Ref{Name: "gridResolution"},
				hir.Ref{Name: "gridResolution"},
				hir.Ref{Name: "gridResolution"},
			}},
		},
	}
}

func TestContextDefaultsNeverPopulateCustomUniforms(t *testing.T) {
	im, layout, err := Material(contextDefaultMaterial(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(layout.UniformBlock.Defaults) != 0 {
		t.Fatalf("context field default leaked into UniformBlock.Defaults: %+v", layout.UniformBlock.Defaults)
	}
	if im.CustomUniforms != nil {
		t.Fatalf("context field default leaked into CustomUniforms: %+v", im.CustomUniforms)
	}
	// Sanity: the field itself IS present in the uniform block and tagged context
	// (a context field always occupies a uniform-block slot even with no host
	// value supplied — only its DEFAULT is excluded from customUniforms).
	found := false
	for _, f := range layout.UniformBlock.Fields {
		if f.Name == "gridResolution" {
			found = true
			if f.Class != "context" {
				t.Fatalf("gridResolution.Class = %q, want %q", f.Class, "context")
			}
		}
	}
	if !found {
		t.Fatal("gridResolution not found in uniform block fields")
	}
	if len(layout.Context) != 1 || layout.Context[0] != "gridResolution" {
		t.Fatalf("layout.Context = %v, want [\"gridResolution\"]", layout.Context)
	}
}

const testSurfaceMaterialSrc = `material TestRock {
    param albedo : texture2d
    param detail : texture2d
    param tint : color = rgb(0.9, 0.85, 0.8)
    context { time : float }

    surface(geo) -> Surface {
        let c = sample(albedo, geo.uv).rgb * tint * sample(detail, geo.uv).r
        return pbr(c, 0.6 + 0.1 * sin(time), 0.0)
    }
}`

const testSurfaceDisplaceSrc = `material TestDisplaced {
    param tint : color = rgb(0.8, 0.5, 0.3)
    param amp : float = 0.25

    vertex(geo) -> vec3 {
        return geo.position + geo.normal * (amp * sin(geo.uv.x * 6.28318))
    }

    surface(geo) -> Surface {
        return pbr(tint, 0.4, 0.1)
    }
}`

func TestSurfaceMaterialMetalAndMetadata(t *testing.T) {
	m, err := parse.Material([]byte(testSurfaceMaterialSrc))
	if err != nil {
		t.Fatal(err)
	}
	im, layout, err := Material(m, nil)
	if err != nil {
		t.Fatalf("Material(surface) failed: %v", err)
	}
	if layout.Kind != bindings.SurfaceKindSurface || layout.Surface == nil {
		t.Fatalf("expected surface layout, got kind=%q surface=%v", layout.Kind, layout.Surface)
	}
	wantMetal := bindings.ComputeMetalSurfaceBinding(len(layout.Textures))
	if !reflect.DeepEqual(layout.Surface.Metal, &wantMetal) {
		t.Fatalf("layout.Surface.Metal = %+v, want %+v", layout.Surface.Metal, &wantMetal)
	}
	if layout.Surface.ABI != bindings.SurfaceABI || layout.Surface.Function != "selenaSurface" {
		t.Fatalf("unexpected surface hook header: %+v", layout.Surface)
	}
	for _, target := range []string{"wgsl", "metal"} {
		if _, ok := im.ShaderProgram(target); !ok {
			t.Errorf("ShaderProgram(%q) missing or invalid", target)
		}
	}
	// Surface hooks without vertex displacement emit a fragment-only GLES
	// artifact; GoSX's ShaderProgramFromLayout reports ok=false when Vertex is
	// empty, so assert the retained fragment payload directly.
	glesProg, glesOK := im.ShaderProgram("gles")
	if glesOK {
		t.Errorf("expected fragment-only GLES surface hook to have ok=false from ShaderProgram, got %+v", glesProg)
	}
	if glesProg.Fragment == "" || glesProg.Vertex != "" || im.CustomFragment != glesProg.Fragment {
		t.Fatalf("unexpected GLES surface hook payload: %+v (CustomFragment len=%d)", glesProg, len(im.CustomFragment))
	}
	metalProg, ok := im.ShaderProgram("metal")
	if !ok {
		t.Fatal("missing metal program")
	}
	for _, want := range []string{
		"struct SelenaSurfaceParams {",
		"SelenaSurface selenaSurface(",
		"[[buffer(2)]]",
	} {
		if !strings.Contains(metalProg.Source, want) {
			t.Errorf("Metal surface source missing %q:\n%s", want, metalProg.Source)
		}
	}
	if im.CustomFragment == "" || im.CustomFragmentWGSL == "" {
		t.Fatalf("expected GLES and WGSL fragment hooks populated")
	}

	surfaceMap, ok := im.ShaderLayout["surface"].(map[string]any)
	if !ok {
		t.Fatalf("ShaderLayout[surface] missing or wrong type: %#v", im.ShaderLayout["surface"])
	}
	metalMap, ok := surfaceMap["metal"].(map[string]any)
	if !ok {
		t.Fatalf("ShaderLayout[surface][metal] missing: %#v", surfaceMap)
	}
	if got := metalMap["paramsBuffer"]; got != float64(bindings.SurfaceMetalParamsBuffer) {
		t.Fatalf("surface.metal.paramsBuffer = %#v, want %d", got, bindings.SurfaceMetalParamsBuffer)
	}
	texList, ok := metalMap["textures"].([]any)
	if !ok || len(texList) != len(layout.Textures) {
		t.Fatalf("surface.metal.textures = %#v, want len %d", metalMap["textures"], len(layout.Textures))
	}

	// Verify JSON round-trip keeps Metal program and surface.metal metadata.
	raw, err := json.Marshal(im)
	if err != nil {
		t.Fatal(err)
	}
	var decoded gscene.IRMaterial
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	decodedMetal, ok := decoded.ShaderProgram("metal")
	if !ok || decodedMetal.Source != metalProg.Source {
		t.Fatalf("JSON round-trip lost Metal program: ok=%v", ok)
	}
	decodedSurface, _ := decoded.ShaderLayout["surface"].(map[string]any)
	if _, ok := decodedSurface["metal"].(map[string]any); !ok {
		t.Fatalf("JSON round-trip lost surface.metal metadata: %#v", decodedSurface)
	}
}

func TestSurfaceMaterialDisplacementMetadata(t *testing.T) {
	m, err := parse.Material([]byte(testSurfaceDisplaceSrc))
	if err != nil {
		t.Fatal(err)
	}
	im, layout, err := Material(m, nil)
	if err != nil {
		t.Fatalf("Material(displaced surface) failed: %v", err)
	}
	if layout.Surface == nil || layout.Surface.Metal == nil {
		t.Fatalf("missing surface/metal metadata: %+v", layout.Surface)
	}
	surfaceMap, _ := im.ShaderLayout["surface"].(map[string]any)
	if surfaceMap["displace"] != true {
		t.Fatalf("surface.displace = %#v, want true", surfaceMap["displace"])
	}
	if !strings.Contains(im.CustomVertexWGSL, "selenaDisplace") {
		t.Fatalf("CustomVertexWGSL missing selenaDisplace:\n%s", im.CustomVertexWGSL)
	}
	if !strings.Contains(im.CustomVertex, "selenaDisplace") {
		t.Fatalf("CustomVertex missing selenaDisplace:\n%s", im.CustomVertex)
	}
	if glesProg, ok := im.ShaderProgram("gles"); !ok || !strings.Contains(glesProg.Vertex, "selenaDisplace") {
		t.Fatalf("ShaderProgram(gles) missing displace vertex: ok=%v prog=%+v", ok, glesProg)
	}
	metalProg, ok := im.ShaderProgram("metal")
	if !ok {
		t.Fatal("missing metal program")
	}
	if !strings.Contains(metalProg.Source, "selenaSurface") || !strings.Contains(metalProg.Source, "selenaDisplace") {
		t.Fatalf("Metal source missing surface/displace entries:\n%s", metalProg.Source)
	}
}

func TestMaterialWithTargetsMetalOnlyAndNoMetal(t *testing.T) {
	m, err := parse.Material([]byte(testSurfaceMaterialSrc))
	if err != nil {
		t.Fatal(err)
	}
	metalOnly, metalLayout, err := MaterialWithTargets(m, nil, result.TargetMetal)
	if err != nil {
		t.Fatalf("MaterialWithTargets(metal) failed: %v", err)
	}
	if _, ok := metalOnly.ShaderProgram("metal"); !ok {
		t.Fatal("expected metal program")
	}
	if _, ok := metalOnly.ShaderProgram("wgsl"); ok {
		t.Fatal("unexpected wgsl program in metal-only emit")
	}
	if metalOnly.CustomVertex != "" || metalOnly.CustomFragment != "" || metalOnly.CustomVertexWGSL != "" || metalOnly.CustomFragmentWGSL != "" {
		t.Fatal("expected WebGL/WebGPU slots empty for metal-only emit")
	}
	if metalLayout.Surface == nil || metalLayout.Surface.Metal == nil {
		t.Fatal("expected Metal surface binding metadata for metal-only emit")
	}

	noMetal, noMetalLayout, err := MaterialWithTargets(m, nil, result.TargetWGSL, result.TargetGLES)
	if err != nil {
		t.Fatalf("MaterialWithTargets(wgsl, gles) failed: %v", err)
	}
	if _, ok := noMetal.ShaderProgram("metal"); ok {
		t.Fatal("unexpected metal program when metal was not requested")
	}
	if noMetalLayout.Surface == nil || noMetalLayout.Surface.Metal != nil {
		t.Fatalf("expected Surface.Metal nil when metal not requested, got %+v", noMetalLayout.Surface)
	}
	surfaceMap, _ := noMetal.ShaderLayout["surface"].(map[string]any)
	if _, exists := surfaceMap["metal"]; exists {
		t.Fatalf("expected surface.metal omitted when metal not requested: %#v", surfaceMap)
	}
}

func TestMaterialWithTargetsUnsupportedErrors(t *testing.T) {
	mesh := hir.DirectionalDiffuse()
	if _, _, err := MaterialWithTargets(mesh, nil, result.Target("spirv")); err == nil || !strings.Contains(err.Error(), "unsupported target") {
		t.Fatalf("unknown target err = %v, want unsupported target", err)
	}
	if _, _, err := MaterialWithTargets(mesh, nil, result.TargetMetal, result.TargetMetal); err == nil || !strings.Contains(err.Error(), "requested more than once") {
		t.Fatalf("duplicate target err = %v, want duplicate error", err)
	}

	surf, err := parse.Material([]byte(testSurfaceMaterialSrc))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := MaterialWithTargets(surf, nil, result.TargetGLSL); err == nil || !strings.Contains(err.Error(), "surface hook") {
		t.Fatalf("surface+glsl err = %v, want clean surface hook error", err)
	}
}

func TestShaderLayoutMapPublishesIROptInMetadata(t *testing.T) {
	layout := bindings.Layout{}
	programs := map[string]any{"wgsl": "shader"}
	plain, err := shaderLayoutMap(layout, ir.Module{}, programs)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := plain["capabilities"]; ok {
		t.Fatalf("empty capabilities unexpectedly published: %#v", plain["capabilities"])
	}
	if _, ok := plain["resourceArrays"]; ok {
		t.Fatalf("empty resource arrays unexpectedly published: %#v", plain["resourceArrays"])
	}

	mod := ir.Module{
		Capabilities: ir.CapabilityF16 | ir.CapabilityRayQueries | ir.CapabilityMeshStages,
		ResourceArrays: []ir.ResourceArray{{
			Name: "images", Kind: ir.ResourceTexture2D, Count: 8, Binding: 3, DescriptorIndexing: true,
		}},
	}
	got, err := shaderLayoutMap(layout, mod, programs)
	if err != nil {
		t.Fatal(err)
	}
	wantCaps := []string{"f16", "rayQueries", "meshStages"}
	if !reflect.DeepEqual(got["capabilities"], wantCaps) {
		t.Fatalf("capabilities = %#v, want %#v", got["capabilities"], wantCaps)
	}
	wantResources := []map[string]any{{
		"name": "images", "kind": ir.ResourceTexture2D, "count": 8, "binding": 3, "descriptorIndexing": true,
	}}
	if !reflect.DeepEqual(got["resourceArrays"], wantResources) {
		t.Fatalf("resourceArrays = %#v, want %#v", got["resourceArrays"], wantResources)
	}
}
