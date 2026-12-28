package kuda

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"fmt"

	"m31labs.dev/selena/bindings"
)

//go:embed scene.kd
var sceneKD []byte

//go:embed scene.mjs
var sceneJS []byte

// AddScene includes the inline shader, profile digest and descriptor callback
// for x.scene3d's KGPU v2 player. Reject incompatible layouts at build time,
// before a scene producer can write an invalid frame.
func (b Bundle) AddScene() error {
	p := b.Plan
	r, l := p.Render, p.Layout
	if p.Compute != nil || r == nil || l == nil || l.Kind != bindings.SurfaceKindMesh ||
		r.Outputs != nil || r.DepthTest || r.DepthWrite || r.Blend != bindings.BlendOpaque {
		return fmt.Errorf("x.scene3d requires an opaque mesh with one color target and no depth or compute stage")
	}
	if len(r.Buffers) != 1 || r.Buffers[0].StepMode != "instance" || r.Buffers[0].ArrayStride != 16 ||
		len(r.Buffers[0].Attributes) != 1 || r.Buffers[0].Attributes[0] != (Attribute{ShaderLocation: 0, Offset: 0, Format: "float32x4"}) {
		return fmt.Errorf("x.scene3d requires a single vec4 instance attribute at location 0")
	}
	tint := false
	for _, f := range l.UniformBlock.Fields {
		if f.Name == "tint" && f.Type == "vec4" && f.Size == 16 && f.Offset == 112 {
			tint = true
		}
	}
	if !tint || l.UniformBlock.Size != 128 || len(r.Groups) != 1 || len(r.Groups[0]) != 1 ||
		r.Groups[0][0] != (Binding{Name: "uniforms", Kind: "uniform", Binding: 0}) {
		return fmt.Errorf("x.scene3d requires one 128-byte uniform block with tint: vec4 at offset 112")
	}
	if len(b.Files["plan.json"]) == 0 || r.Source == "" {
		return fmt.Errorf("missing x.scene3d shader or plan")
	}
	digest := sha256.Sum256(b.Files["plan.json"])
	b.Files["scene.kd"] = bytes.Clone(sceneKD)
	b.Files["scene.mjs"] = bytes.Clone(sceneJS)
	b.Files["render.wgsl"] = []byte(r.Source)
	b.Files["scene.digest"] = digest[:]
	return nil
}
