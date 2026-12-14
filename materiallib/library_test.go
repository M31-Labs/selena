package materiallib

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/emit/gles"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/internal/shadertest"
	"m31labs.dev/selena/parse"
)

func modules(t *testing.T) []Module {
	t.Helper()
	files, err := sources.ReadDir("modules")
	if err != nil {
		t.Fatal(err)
	}
	var out []Module
	for _, f := range files {
		out = append(out, Module(strings.TrimSuffix(f.Name(), ".sel")))
	}
	return out
}

const lightingContext = `context {
    cameraPos       : vec3
    cameraForward   : vec3
    fog             : vec4
    lightCount      : float
    lights          : array<vec4, 32>
    shadow0         : vec4
    shadow1         : vec4
    shadowSplits0   : vec4
    shadowSplits1   : vec4
    shadowMatrices0 : array<vec4, 16>
    shadowMatrices1 : array<vec4, 16>
    shadowMap0      : textureDepth2dArray
    shadowMap1      : textureDepth2dArray
}
`

// moduleContext is the context block a probe declares for a module whose
// helpers read engine inputs by name.
var moduleContext = map[Module]string{
	Lighting:    lightingContext,
	LightingPBR: lightingContext,
}

// Every helper is called with dynamic parameters so validators cannot hide
// an invalid implementation behind constant folding or an unused branch.
func TestEveryHelperConformsAcrossTargets(t *testing.T) {
	for _, module := range modules(t) {
		functions, err := Functions(module)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range functions {
			t.Run(string(module)+"/"+f.Name, func(t *testing.T) {
				var declarations, args []string
				surfaceProbe := f.Returns == hir.SurfaceT
				for i, p := range f.Params {
					name := fmt.Sprintf("arg%d", i)
					if p.Type == hir.SurfaceT {
						// A Surface argument is built from dynamic params.
						surfaceProbe = true
						declarations = append(declarations, fmt.Sprintf("param %sc : color\nparam %sr : float", name, name))
						args = append(args, fmt.Sprintf("pbr(%sc, %sr, %sr)", name, name, name))
						continue
					}
					declarations = append(declarations, fmt.Sprintf("param %s : %s", name, p.Type))
					args = append(args, name)
				}
				value := f.Name + "(" + strings.Join(args, ", ") + ")"
				if surfaceProbe {
					validateSurfaceProbe(t, module, declarations, value, f.Returns == hir.SurfaceT)
					return
				}
				switch f.Returns {
				case "int":
					value = "rgb(float(" + value + "), 0.0, 0.0)"
				case "float":
					value = "rgb(" + value + ", 0.0, 0.0)"
				case "vec2":
					value = "vec3f(" + value + ", 0.0)"
				}
				source := []byte("material Probe {\n" + moduleContext[module] + strings.Join(declarations, "\n") + "\nsurface(geo) -> color { return " + value + " }\n}")
				res, err := Compile(source, selena.CompileOptions{}, module)
				if err != nil {
					t.Fatal(err)
				}
				validateArtifacts(t, res)
			})
		}
	}
}

// validateSurfaceProbe compiles a surface-kind probe around a helper that
// takes or returns a Surface, then validates both hooks in their harnesses.
func validateSurfaceProbe(t *testing.T, module Module, declarations []string, value string, returnsSurface bool) {
	t.Helper()
	if !returnsSurface {
		value = "pbr(rgb(" + value + ", 0.0, 0.0), 0.5, 0.0)"
	}
	source := []byte("material Probe {\n" + strings.Join(declarations, "\n") + "\nsurface(geo) -> Surface { return " + value + " }\n}")
	res, err := Compile(source, selena.CompileOptions{}, module)
	if err != nil {
		t.Fatal(err)
	}
	w, ok := res.Artifact(selena.TargetWGSL)
	g, ok2 := res.Artifact(selena.TargetGLES)
	if !ok || !ok2 || len(res.Artifacts) != 2 {
		t.Fatalf("surface probe artifacts: %d", len(res.Artifacts))
	}
	shadertest.Shader(t, "naga", wgsl.SurfaceHarness(w.Source, len(res.Layout.Textures)), ".wgsl", nil)
	shadertest.Shader(t, "glslangValidator", gles.SurfaceHarness(g.Fragment, len(res.Layout.Textures)), ".frag", nil)
}

func validateArtifacts(t *testing.T, res selena.Result) {
	t.Helper()
	if len(res.Artifacts) != 4 {
		t.Fatalf("artifacts: %d", len(res.Artifacts))
	}
	if res.Layout.SchemaVersion != "selena.descriptor.v1" || res.Layout.LanguageVersion != "selena.lang.v1" {
		t.Fatal("descriptor contract changed")
	}
	for _, a := range res.Artifacts {
		switch a.Target {
		case selena.TargetWGSL:
			shadertest.Shader(t, "naga", a.Source, ".wgsl", nil)
		case selena.TargetGLSL, selena.TargetGLES:
			shadertest.Shader(t, "glslangValidator", a.Vertex, ".vert", nil)
			shadertest.Shader(t, "glslangValidator", a.Fragment, ".frag", nil)
		case selena.TargetMetal:
			if !strings.Contains(a.Source, "fragmentMain") {
				t.Fatal("missing Metal fragment entry")
			}
		}
	}
}

func TestExamplesConformAcrossTargets(t *testing.T) {
	files, err := filepath.Glob("../examples/material-library/*.sel")
	if err != nil || len(files) == 0 {
		t.Fatal("missing library examples", err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			res, err := Compile(source, selena.CompileOptions{}, modules(t)...)
			if err != nil {
				t.Fatal(err)
			}
			if res.Layout.Kind == bindings.SurfaceKindSurface {
				w, _ := res.Artifact(selena.TargetWGSL)
				g, _ := res.Artifact(selena.TargetGLES)
				shadertest.Shader(t, "naga", wgsl.SurfaceHarness(w.Source, len(res.Layout.Textures)), ".wgsl", nil)
				shadertest.Shader(t, "glslangValidator", gles.SurfaceHarness(g.Fragment, len(res.Layout.Textures)), ".frag", nil)
				return
			}
			validateArtifacts(t, res)
		})
	}
}

func TestCompositionCompatibility(t *testing.T) {
	source := []byte("material Plain { param tint: color = rgb(0.3, 0.4, 0.5) surface(geo) -> color { return tint } }")
	want, err := selena.Compile(source, selena.CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := Compile(source, selena.CompileOptions{}, modules(t)...)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Layout, want.Layout) || !reflect.DeepEqual(got.Artifacts, want.Artifacts) {
		t.Fatal("unused modules change output")
	}
	program, _ := parse.Program(source)
	linked, err := Link(program, BRDF, BRDF)
	if err != nil {
		t.Fatal(err)
	}
	if len(program.Funcs) != 0 {
		t.Fatal("Link mutated input")
	}
	if _, err := Link(linked, BRDF); err == nil {
		t.Fatal("shadowing should fail")
	}
	if _, err := Functions(Module("../brdf")); err == nil {
		t.Fatal("unknown module should fail")
	}
}

func TestLibraryTypesAndCallSiteDiagnostics(t *testing.T) {
	for _, call := range []string{"mlPow5(vec2f(1.0, 2.0))", "mlPow5()"} {
		_, err := Compile([]byte("material Bad {\nsurface(geo) -> color {\nreturn rgb("+call+", 0.0, 0.0)\n}\n}"), selena.CompileOptions{}, BRDF)
		if err == nil {
			t.Fatal("invalid call accepted", call)
		}
		compileError, ok := err.(*selena.CompileError)
		if !ok || len(compileError.Diagnostics) == 0 || compileError.Diagnostics[0].Range.Start.Line != 3 {
			t.Fatalf("lost call-site diagnostic: %v", err)
		}
	}
}

func TestBindingsStayInsideBranchesAndLoopHeaders(t *testing.T) {
	source := []byte(`material Scope {
surface(geo) -> color {
    let selenaLib0 = 0.25
    var result = 0.0
    for (var i = 0.0; mlPow5(i) < 2.0; i = mlPow5(i) + 1.0) {
        if (i > 0.0) { result = result + mlPow5(selenaLib0) }
    }
    return rgb(result, 0.0, 0.0)
}}`)
	res, err := Compile(source, selena.CompileOptions{}, BRDF)
	if err != nil {
		t.Fatal(err)
	}
	validateArtifacts(t, res)
}

// The v2 surface helpers and wave displacement compile as a surface probe
// (WGSL + GLES through naga/glslangValidator) and emit the expected lowering.
func TestSurfaceV2HelpersAndWave(t *testing.T) {
	source := []byte(`material V2 {
param base : color = rgb(0.4, 0.3, 0.2)
surface(geo) -> Surface {
    let coat = mlIridescentCoat(base, 0.3, 0.9, 0.8, 0.1, 0.6, 400.0)
    let metal = mlAnisotropicMetal(base, 0.25, 0.6, 0.3)
    let velvet = mlVelvetSheen(base, 0.9, 0.5, rgb(0.8, 0.2, 0.2), 0.4)
    let banded = mlStylizedBands(geo.uv.x, 4.0, 0.2)
    let waved = mixSurface(coat, mixSurface(metal, velvet, banded), 0.5)
    let n = mlWaveDisplaceNormal(geo.worldPos, geo.worldNormal, vec3f(1.0, 0.0, 0.0), 2.0, 0.05, 0.0)
    let p = mlWaveDisplace(geo.worldPos, geo.worldNormal, vec3f(0.0, 0.0, 0.0), 2.0, 0.05, 0.0)
    return withNormal(withOcclusion(waved, clamp(p.x + n.x + banded, 0.0, 1.0)), n)
}}`)
	res, err := Compile(source, selena.CompileOptions{}, Surface)
	if err != nil {
		t.Fatal(err)
	}
	w, _ := res.Artifact(selena.TargetWGSL)
	g, _ := res.Artifact(selena.TargetGLES)
	if !strings.Contains(strings.ToLower(w.Source), "iridescen") || !strings.Contains(strings.ToLower(g.Fragment), "iridescen") {
		t.Fatal("missing iridescence in V2 output")
	}
	shadertest.Shader(t, "naga", wgsl.SurfaceHarness(w.Source, len(res.Layout.Textures)), ".wgsl", nil)
	shadertest.Shader(t, "glslangValidator", gles.SurfaceHarness(g.Fragment, len(res.Layout.Textures)), ".frag", nil)
}

// LUT strip UVs and chromatic offset compile across all targets; the mix
// fraction is the fractional blue-slice position.
func TestLUTStripAndChromaticHelpers(t *testing.T) {
	source := []byte(`material Grading {
param lut : texture2d
param c : color = rgb(0.2, 0.4, 0.6)
param uv : vec2 = vec2f(0.5, 0.5)
surface(geo) -> color {
    let lo = sample(lut, mlLUTStripSlice0UV(c, 32.0)).rgb
    let hi = sample(lut, mlLUTStripSlice1UV(c, 32.0)).rgb
    let graded = mix(lo, hi, mlLUTStripMix(c, 32.0))
    let off = mlChromaticOffset(uv, vec2f(0.5, 0.5), 0.1)
    let bands = mlStylizedBands(graded.r, 8.0, 0.1)
    return rgb(graded.r + off.x + bands, graded.g, graded.b)
}}`)
	res, err := Compile(source, selena.CompileOptions{}, Cinema, Surface)
	if err != nil {
		t.Fatal(err)
	}
	validateArtifacts(t, res)
	w, _ := res.Artifact(selena.TargetWGSL)
	if !strings.Contains(w.Source, "fract") {
		t.Fatal("missing fract() LUT slice mix in WGSL")
	}
}

// Wave B helpers (procedural/shapes/cinema) all compile and validate across
// every backend target in one material, with dynamic params so no helper can
// hide behind constant folding. TestEveryHelperConformsAcrossTargets also
// probes each helper individually; this test pins the named Wave B set.
func TestWaveBHelpersConformAcrossTargets(t *testing.T) {
	source := []byte(`material WaveB {
param p2 : vec2 = vec2f(0.3, 0.7)
param p3 : vec3 = vec3f(0.1, 0.2, 0.3)
param uv2 : vec2 = vec2f(0.4, 0.6)
param a2 : vec2 = vec2f(-0.5, 0.0)
param b2 : vec2 = vec2f(0.5, 0.2)
param sc2 : vec2 = vec2f(0.6, 0.8)
param period2 : vec2 = vec2f(1.5, 1.5)
param pa : vec3 = vec3f(0.5, 0.5, 0.5)
param pb : vec3 = vec3f(0.5, 0.5, 0.5)
param pc : vec3 = vec3f(1.0, 1.0, 1.0)
param pd : vec3 = vec3f(0.0, 0.33, 0.67)
param neigh : vec4 = vec4f(0.2, 0.4, 0.6, 0.8)
param timeF : float = 1.25
surface(geo) -> color {
    let wor = mlWorley2(p2)
    let warped = mlDomainWarp2(p2, 0.25)
    let curl = mlCurl2(warped)
    let pal = mlCosinePalette(geo.uv.x, pa, pb, pc, pd)
    let n3 = mlValueNoise3(p3) + mlFBm3(p3) + mlHash31(p3)
    let rot = mlSDRotate2(p2, 0.5)
    let rep = mlSDRepeat2(rot, period2)
    let capsule = mlSDCapsule(rep, a2, b2, 0.3)
    let ring = mlSDRing(rep, 0.4, 0.1)
    let arc = mlSDArc(rep, sc2, 0.2, 0.5)
    let sub = mlSDSmoothSubtract(capsule, ring, 0.1)
    let inter = mlSDSmoothIntersection(capsule, ring, 0.1)
    let glow = mlSDFGlow(inter, 0.2, 1.5)
    let grain = mlFilmGrain(uv2, timeF, 0.1)
    let halftone = mlHalftoneDot(uv2, 24.0, 0.7, geo.uv.y)
    let barrel = mlBarrelDistortUV(uv2, 0.2)
    let kuw = mlKuwaharaCross(pal, neigh, 2.0)
    let edge = wor.x - wor.y + sub + arc + barrel.x + barrel.y + rot.x + rep.y + warped.x + warped.y
    return rgb(kuw.r + n3 + capsule + ring + glow + grain + halftone + curl.x + edge, kuw.g + wor.y + curl.y, kuw.b + n3)
}}`)
	res, err := Compile(source, selena.CompileOptions{}, Procedural, Shapes, Cinema)
	if err != nil {
		t.Fatal(err)
	}
	validateArtifacts(t, res)
}

// The effects and surface helpers added for shockwaves, scanlines, energy
// pulses, fresnel rims, triplanar weights, parallax offsets, height blends
// and iridescent coats all compile and validate across their targets with
// dynamic params, so no helper can hide behind constant folding. The seven
// non-Surface helpers run in a color material, which validateArtifacts
// checks on WGSL, GLES3, GLSL and Metal; mlIridescentCoat returns a Surface,
// and surface-kind materials target only WGSL and GLES, so it is validated
// in a surface probe through the naga/glslangValidator harnesses (exactly
// like validateSurfaceProbe). TestEveryHelperConformsAcrossTargets also
// probes each of the eight helpers individually.
func TestWaveCEffectsAndSurfaceHelpersConformAcrossTargets(t *testing.T) {
	source := []byte(`material WaveC {
param uv2 : vec2 = vec2f(0.45, 0.55)
param center2 : vec2 = vec2f(0.5, 0.5)
param nrm3 : vec3 = vec3f(0.2, 0.3, 0.9)
param view3 : vec3 = vec3f(0.1, 0.2, 0.97)
param viewTS : vec3 = vec3f(0.3, -0.2, 0.05)
param radiusF : float = 0.3
param widthF : float = 0.08
param strengthF : float = 0.05
param countF : float = 24.0
param phaseF : float = 0.25
param opacityF : float = 0.35
param coordF : float = 1.7
param timeF : float = 2.3
param speedF : float = 0.8
param periodF : float = 1.5
param sharpF : float = 3.0
param powerF : float = 3.0
param biasF : float = 0.04
param sharpTriF : float = 4.0
param heightF : float = 0.6
param scaleF : float = 0.04
param h1F : float = 0.3
param h2F : float = 0.7
param blendF : float = 0.5
param contrastF : float = 0.08
surface(geo) -> color {
    let shock = mlShockwaveOffset(uv2, center2, radiusF, widthF, strengthF)
    let scan = mlScanlineMask(uv2, countF, phaseF, opacityF)
    let pulse = mlEnergyPulse(coordF, timeF, speedF, periodF, sharpF)
    let rim = mlFresnelRim(nrm3, view3, powerF, biasF)
    let tri = mlTriplanarWeights(nrm3, sharpTriF)
    let par = mlParallaxOffset(uv2, viewTS, heightF, scaleF)
    let hb = mlHeightBlend(h1F, h2F, blendF, contrastF)
    return rgb(shock.x + par.x + tri.x + scan * pulse + rim + hb, shock.y + par.y + tri.y, tri.z + rim * hb)
}}`)
	res, err := Compile(source, selena.CompileOptions{}, Effects, Surface)
	if err != nil {
		t.Fatal(err)
	}
	validateArtifacts(t, res)

	coatSource := []byte(`material WaveCCoat {
param base : color = rgb(0.5, 0.25, 0.15)
param roughF : float = 0.3
param metalF : float = 0.9
param coatF : float = 0.8
param coatRoughF : float = 0.1
param iorF : float = 1.35
surface(geo) -> Surface {
    let coat = mlIridescentClearcoat(base, roughF, metalF, coatF, coatRoughF, iorF)
    return coat
}}`)
	res, err = Compile(coatSource, selena.CompileOptions{}, Surface)
	if err != nil {
		t.Fatal(err)
	}
	w, ok := res.Artifact(selena.TargetWGSL)
	g, ok2 := res.Artifact(selena.TargetGLES)
	if !ok || !ok2 || len(res.Artifacts) != 2 {
		t.Fatalf("surface coat probe artifacts: %d", len(res.Artifacts))
	}
	if !strings.Contains(strings.ToLower(w.Source), "iridescen") || !strings.Contains(strings.ToLower(g.Fragment), "iridescen") {
		t.Fatal("missing iridescence in WaveC coat output")
	}
	shadertest.Shader(t, "naga", wgsl.SurfaceHarness(w.Source, len(res.Layout.Textures)), ".wgsl", nil)
	shadertest.Shader(t, "glslangValidator", gles.SurfaceHarness(g.Fragment, len(res.Layout.Textures)), ".frag", nil)
}
