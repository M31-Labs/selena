package kuda

import (
	"fmt"
	"slices"

	"m31labs.dev/selena/compute/ir"
)

// A name is a resource identity. Binding coordinates can differ across stages.
func checkSharing(p Plan, m *ir.Module) error {
	render := map[string]string{}
	for _, g := range p.Render.Groups {
		for _, b := range g {
			render[b.Name] = b.Kind
		}
	}
	inputs := map[string][]ir.Scalar{}
	for _, b := range p.Render.Buffers {
		if _, used := render[b.Name]; used {
			return fmt.Errorf("resource %q conflicts with vertex input", b.Name)
		}
		render[b.Name] = "vertex"
		lanes := make([]ir.Scalar, b.ArrayStride/4)
		for i, a := range b.Attributes {
			end := len(lanes)
			if i+1 < len(b.Attributes) {
				end = b.Attributes[i+1].Offset / 4
			}
			typ := ir.F32
			switch a.Format {
			case "sint32":
				typ = ir.I32
			case "uint32":
				typ = ir.U32
			}
			for j := a.Offset / 4; j < end; j++ {
				lanes[j] = typ
			}
		}
		inputs[b.Name] = lanes
	}
	if m == nil {
		return nil
	}
	for _, b := range m.Bindings {
		use := render[b.Name]
		if use == "" {
			continue
		}
		switch t := b.Type.(type) {
		case ir.StorageTexture:
			if use == "texture" || use == "texture-unfilterable" {
				for _, tex := range p.Layout.Textures {
					if tex.Name != b.Name {
						continue
					}
					format := tex.Format
					if format == "" {
						format = "rgba8unorm"
					}
					if format != t.Format {
						return fmt.Errorf("shared texture %q has compute format %s, render format %s", b.Name, t.Format, format)
					}
				}
				if use == "texture" && (t.Format == "r32float" || t.Format == "rgba32float") {
					return fmt.Errorf("shared texture %q requires an unfilterable render binding", b.Name)
				}
				continue
			}
		case ir.Texture2D:
			if use == "texture" || use == "texture-unfilterable" {
				continue
			}
		case ir.Array:
			if b.Space == ir.Storage && (use == "vertex" || use == "read-only-storage") {
				want := inputs[b.Name]
				if use == "read-only-storage" {
					// ParticleInstance is position.xyz, size, color.rgba.
					want = slices.Repeat([]ir.Scalar{ir.F32}, 8)
				}
				shape, err := recordShape(m, t.Elem, map[string]bool{})
				if err != nil {
					return fmt.Errorf("%s: %w", b.Name, err)
				}
				got := shape.padded()
				if len(got) != len(want) {
					return fmt.Errorf("shared %q has WGSL array stride %d, render stride %d", b.Name, 4*len(got), 4*len(want))
				}
				for i, x := range got {
					if x != want[i] {
						name := x.Name
						if name == "" {
							name = "padding"
						}
						return fmt.Errorf("shared %q at byte %d: compute %s, render %s", b.Name, 4*i, name, want[i].Name)
					}
				}
				continue
			}
		}
		// Each stage has its own uniform packing rules. In particular, the
		// renderer inserts matrices and host-owned values before user fields.
		return fmt.Errorf("resource %q cannot be shared between compute and render (%s)", b.Name, use)
	}
	return nil
}

// Shapes are measured in 32-bit words. A zero scalar marks padding. WGSL
// arrays pad vec3 to four words but a following struct scalar may reuse
// the fourth word. Matching only the final strides would miss this case.
type shape struct {
	words []ir.Scalar
	align int
}

func (s shape) padded() []ir.Scalar {
	return append(s.words, make([]ir.Scalar, (-len(s.words))&(s.align-1))...)
}

func recordShape(m *ir.Module, t ir.Type, visiting map[string]bool) (shape, error) {
	const maxWords = 2048 / 4 // WebGPU portable maximum vertex stride
	switch t := t.(type) {
	case ir.Scalar:
		if t == ir.I32 || t == ir.U32 || t == ir.F32 {
			return shape{[]ir.Scalar{t}, 1}, nil
		}
	case ir.Atomic:
		return recordShape(m, t.Elem, visiting)
	case ir.Vec:
		if t.N >= 2 && t.N <= 4 && t.Elem != ir.Bool {
			return shape{slices.Repeat([]ir.Scalar{t.Elem}, t.N), (t.N + 1) &^ 1}, nil
		}
	case ir.Mat:
		if t.Cols >= 2 && t.Cols <= 4 {
			return recordShape(m, ir.Array{Elem: ir.Vec{N: t.Rows, Elem: t.Elem}, Len: t.Cols}, visiting)
		}
	case ir.Array:
		elem, err := recordShape(m, t.Elem, visiting)
		if err != nil {
			return shape{}, err
		}
		words := elem.padded()
		if t.Len > 0 && t.Len <= maxWords/len(words) {
			return shape{slices.Repeat(words, t.Len), elem.align}, nil
		}
	case ir.Named:
		if visiting[t.Name] {
			return shape{}, fmt.Errorf("recursive storage struct %q", t.Name)
		}
		visiting[t.Name] = true
		defer delete(visiting, t.Name)
		for _, s := range m.Structs {
			if s.Name != t.Name || len(s.Fields) == 0 {
				continue
			}
			r := shape{align: 1}
			for _, f := range s.Fields {
				sub, err := recordShape(m, f.Type, visiting)
				if err != nil {
					return shape{}, err
				}
				r.align = max(r.align, sub.align)
				r.words = append((shape{r.words, sub.align}).padded(), sub.words...)
				if len(r.words) > maxWords {
					return shape{}, fmt.Errorf("vertex stride exceeds 2048 bytes")
				}
			}
			r.words = r.padded()
			return r, nil
		}
	}
	return shape{}, fmt.Errorf("unsupported storage record %T", t)
}
