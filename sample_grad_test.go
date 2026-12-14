package selena_test

import (
	"slices"
	"strings"
	"testing"

	"m31labs.dev/selena"
	"m31labs.dev/selena/emit/gles"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/internal/shadertest"
	"m31labs.dev/selena/materiallib"
)

func TestSampleGradAllTargetsAndValidations(t *testing.T) {
	src := []byte(`material GradProbe {
param albedo : texture2d
surface(geo) -> color {
	let dx = dpdx(geo.uv)
	let dy = dpdy(geo.uv)
	return sampleGrad(albedo, geo.uv, dx, dy).rgb
}}`)
	res, err := selena.Compile(src, selena.CompileOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(res.Layout.Requires.GLExtensions, "EXT_shader_texture_lod") {
		t.Fatalf("missing EXT_shader_texture_lod requirement: %v", res.Layout.Requires.GLExtensions)
	}
	w, _ := res.Artifact(selena.TargetWGSL)
	if !strings.Contains(w.Source, "textureSampleGrad(albedo, albedoSampler,") {
		t.Fatalf("WGSL missing textureSampleGrad:\n%s", w.Source)
	}
	shadertest.Shader(t, "naga", w.Source, ".wgsl", nil)
	ge, _ := res.Artifact(selena.TargetGLES)
	if !strings.Contains(ge.Fragment, "textureGrad(albedo,") {
		t.Fatalf("GLES missing textureGrad:\n%s", ge.Fragment)
	}
	shadertest.Shader(t, "glslangValidator", ge.Fragment, ".frag", nil)
	gl, _ := res.Artifact(selena.TargetGLSL)
	if !strings.Contains(gl.Fragment, "#extension GL_EXT_shader_texture_lod : enable") || !strings.Contains(gl.Fragment, "texture2DGradEXT(albedo,") {
		t.Fatalf("GLSL missing EXT_shader_texture_lod / texture2DGradEXT:\n%s", gl.Fragment)
	}
	mt, _ := res.Artifact(selena.TargetMetal)
	if !strings.Contains(mt.Source, "gradient2d(") {
		t.Fatalf("Metal missing gradient2d:\n%s", mt.Source)
	}
}

func TestSampleGradRejectsVertexAndFloat32Texture(t *testing.T) {
	vtxSrc := []byte(`material BadVertexGrad {
param h : texture2d
vertex(geo) -> vec4 {
	let c = sampleGrad(h, geo.uv, vec2f(0.0, 0.0), vec2f(0.0, 0.0))
	return vec4f(geo.position, 1.0)
}
surface(geo) -> color { return rgb(1.0, 1.0, 1.0) }
}`)
	if _, err := selena.Compile(vtxSrc, selena.CompileOptions{}); err == nil {
		t.Fatal("expected vertex sampleGrad to be rejected")
	}
	f32Src := []byte(`material BadFloat32Grad {
param dataTex : texture2d format r32float
surface(geo) -> color {
	return sampleGrad(dataTex, geo.uv, vec2f(0.0, 0.0), vec2f(0.0, 0.0)).rgb
}}`)
	if _, err := selena.Compile(f32Src, selena.CompileOptions{}); err == nil {
		t.Fatal("expected r32float sampleGrad to be rejected")
	}
}

func TestTriplanarGradCompilesAcrossSurfaceTargets(t *testing.T) {
	src := []byte(`material TriplanarGradSurf {
param rock : texture2d
surface(geo) -> Surface {
	let c = mlTriplanarGrad(rock, geo.worldPos, geo.worldNormal, 0.5, 4.0)
	return pbr(c.rgb, 0.7, 0.0)
}}`)
	res, err := materiallib.Compile(src, selena.CompileOptions{}, materiallib.Surface)
	if err != nil {
		t.Fatal(err)
	}
	w, _ := res.Artifact(selena.TargetWGSL)
	if !strings.Contains(w.Source, "textureSampleGrad") {
		t.Fatalf("Surface WGSL missing textureSampleGrad:\n%s", w.Source)
	}
	shadertest.Shader(t, "naga", wgsl.SurfaceHarness(w.Source, len(res.Layout.Textures)), ".wgsl", nil)
	ge, _ := res.Artifact(selena.TargetGLES)
	shadertest.Shader(t, "glslangValidator", gles.SurfaceHarness(ge.Fragment, len(res.Layout.Textures)), ".frag", nil)
}
