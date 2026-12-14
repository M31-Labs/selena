package bindings

import (
	"fmt"
	"math"
)

type packPlanField struct {
	field       Field
	elemComps   int
	count       int
	stride      int
	intLike     bool
	isMat3      bool
	hasDefault  bool
	defFloats   []float32
	defRaw      []float32
}

// PackPlan precomputes std140 field offsets, validation bounds, and default
// templates so repeated uniform updates avoid default-map construction and
// slice allocations on common typed inputs.
type PackPlan struct {
	size            int
	block           UniformBlock
	fields          []packPlanField
	defaultTemplate []byte
	hasFullTemplate bool
	missingIdx      int
}

// NewPackPlan compiles a reusable std140 packer for layout's uniform block.
func NewPackPlan(layout Layout) (*PackPlan, error) {
	return NewBlockPackPlan(layout.UniformBlock)
}

// NewBlockPackPlan compiles a reusable std140 packer for block.
func NewBlockPackPlan(block UniformBlock) (*PackPlan, error) {
	var defaults map[string]DefaultValue
	if len(block.Defaults) > 0 {
		defaults = make(map[string]DefaultValue, len(block.Defaults))
		for _, d := range block.Defaults {
			defaults[d.Name] = d
		}
	}
	plan := &PackPlan{
		size:            block.Size,
		block:           block,
		fields:          make([]packPlanField, len(block.Fields)),
		defaultTemplate: make([]byte, block.Size),
		hasFullTemplate: true,
		missingIdx:      -1,
	}
	for i, field := range block.Fields {
		elemComps, ok := componentCount(field.Type)
		if !ok {
			return nil, fmt.Errorf("uniform %q: unsupported type %q", field.Name, field.Type)
		}
		count := field.Count
		if count <= 0 {
			count = 1
		}
		stride := field.Stride
		if stride == 0 {
			stride = 4
		}
		pf := packPlanField{
			field:     field,
			elemComps: elemComps,
			count:     count,
			stride:    stride,
			intLike:   isIntLike(field.Type),
			isMat3:    field.Count <= 1 && field.Type == "mat3",
		}
		if d, hasDefault := defaults[field.Name]; hasDefault {
			pf.hasDefault = true
			pf.defRaw = append([]float32(nil), d.Values...)
			if pf.intLike {
				if err := packIntLikeField(plan.defaultTemplate, field, d.Values); err != nil {
					return nil, fmt.Errorf("uniform %q: %w", field.Name, err)
				}
			} else {
				floats, err := fieldNumericValues(field, d.Values)
				if err != nil {
					return nil, fmt.Errorf("uniform %q: %w", field.Name, err)
				}
				pf.defFloats = floats
				if err := packField(plan.defaultTemplate, field, floats); err != nil {
					return nil, fmt.Errorf("uniform %q: %w", field.Name, err)
				}
			}
		} else if plan.missingIdx < 0 {
			plan.hasFullTemplate = false
			plan.missingIdx = i
		}
		plan.fields[i] = pf
	}
	return plan, nil
}

// Size reports the std140 byte length expected by PackInto.
func (p *PackPlan) Size() int { return p.size }

// PackInto packs values into dst using precomputed offsets and default bytes.
func (p *PackPlan) PackInto(dst []byte, values map[string]any, useDefaults bool) error {
	if len(dst) < p.size {
		return fmt.Errorf("destination buffer %d bytes smaller than uniform block %d bytes", len(dst), p.size)
	}
	return p.run(dst[:p.size], values, useDefaults, true)
}

// Validate validates values against the layout without mutating a caller buffer.
func (p *PackPlan) Validate(values map[string]any, useDefaults bool) error {
	return p.run(nil, values, useDefaults, false)
}

func (p *PackPlan) run(dst []byte, values map[string]any, useDefaults, write bool) error {
	if write {
		if useDefaults && p.hasFullTemplate {
			copy(dst, p.defaultTemplate)
		} else {
			clear(dst)
		}
	}
	var fbuf [16]float32
	for i := range p.fields {
		pf := &p.fields[i]
		val, ok := values[pf.field.Name]
		if !ok {
			if !useDefaults || !pf.hasDefault {
				return fmt.Errorf("missing uniform %q", pf.field.Name)
			}
			if write && !p.hasFullTemplate {
				copy(dst[pf.field.Offset:], p.defaultTemplate[pf.field.Offset:fieldSpanEnd(pf)])
			}
			continue
		}
		if pf.intLike {
			if write {
				if hex, isHex := firstHexColor(val); isHex {
					return fmt.Errorf("uniform %q: hex color %q is only supported for vec3/vec4 fields, not %s", pf.field.Name, hex, pf.field.Type)
				}
				if err := packIntLikeField(dst, pf.field, val); err != nil {
					return fmt.Errorf("uniform %q: %w", pf.field.Name, err)
				}
			} else {
				var scratch [64]byte
				fcopy := pf.field
				fcopy.Offset = 0
				if fcopy.Count <= 1 || fcopy.Count*fcopy.Stride <= len(scratch) {
					if hex, isHex := firstHexColor(val); isHex {
						return fmt.Errorf("uniform %q: hex color %q is only supported for vec3/vec4 fields, not %s", pf.field.Name, hex, pf.field.Type)
					}
					if err := packIntLikeField(scratch[:], fcopy, val); err != nil {
						return fmt.Errorf("uniform %q: %w", pf.field.Name, err)
					}
				} else {
					tmp := make([]byte, pf.count*pf.stride)
					if err := packIntLikeField(tmp, fcopy, val); err != nil {
						return fmt.Errorf("uniform %q: %w", pf.field.Name, err)
					}
				}
			}
			continue
		}
		n, handled, err := readFloatFast(val, &fbuf)
		if err != nil {
			return fmt.Errorf("uniform %q: %w", pf.field.Name, err)
		}
		var vals []float32
		if handled {
			vals = fbuf[:n]
		} else {
			vals, err = fieldNumericValues(pf.field, val)
			if err != nil {
				return fmt.Errorf("uniform %q: %w", pf.field.Name, err)
			}
		}
		want := pf.elemComps * pf.count
		if pf.field.Count > 1 {
			if len(vals) != want {
				return fmt.Errorf("uniform %q: %s[%d] needs %d components, got %d", pf.field.Name, pf.field.Type, pf.field.Count, want, len(vals))
			}
			if write {
				for elem := 0; elem < pf.count; elem++ {
					base := pf.field.Offset + elem*pf.stride
					for c := 0; c < pf.elemComps; c++ {
						writeFloat32(dst, base+c*4, vals[elem*pf.elemComps+c])
					}
				}
			}
			continue
		}
		if len(vals) != pf.elemComps {
			return fmt.Errorf("uniform %q: %s needs %d components, got %d", pf.field.Name, pf.field.Type, pf.elemComps, len(vals))
		}
		if write {
			if pf.isMat3 {
				for col := 0; col < 3; col++ {
					for row := 0; row < 3; row++ {
						writeFloat32(dst, pf.field.Offset+col*16+row*4, vals[col*3+row])
					}
				}
			} else {
				for j, v := range vals {
					writeFloat32(dst, pf.field.Offset+j*4, v)
				}
			}
		}
	}
	return nil
}

func fieldSpanEnd(pf *packPlanField) int {
	if pf.field.Count > 1 {
		return pf.field.Offset + (pf.count-1)*pf.stride + pf.elemComps*4
	}
	if pf.isMat3 {
		return pf.field.Offset + 44
	}
	return pf.field.Offset + pf.elemComps*4
}

func readFloatFast(v any, dst *[16]float32) (int, bool, error) {
	switch x := v.(type) {
	case float32:
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return 0, true, fmt.Errorf("non-finite value %v", x)
		}
		dst[0] = x
		return 1, true, nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0, true, fmt.Errorf("non-finite value %v", x)
		}
		dst[0] = float32(x)
		return 1, true, nil
	case int:
		dst[0] = float32(x)
		return 1, true, nil
	case int32:
		dst[0] = float32(x)
		return 1, true, nil
	case []float32:
		if len(x) > len(dst) {
			return 0, false, nil
		}
		for i, elem := range x {
			if math.IsNaN(float64(elem)) || math.IsInf(float64(elem), 0) {
				return 0, true, fmt.Errorf("component %d: non-finite value %v", i, elem)
			}
			dst[i] = elem
		}
		return len(x), true, nil
	case []float64:
		if len(x) > len(dst) {
			return 0, false, nil
		}
		for i, elem := range x {
			if math.IsNaN(elem) || math.IsInf(elem, 0) {
				return 0, true, fmt.Errorf("component %d: non-finite value %v", i, elem)
			}
			dst[i] = float32(elem)
		}
		return len(x), true, nil
	case [2]float32:
		for i, elem := range x {
			if math.IsNaN(float64(elem)) || math.IsInf(float64(elem), 0) {
				return 0, true, fmt.Errorf("component %d: non-finite value %v", i, elem)
			}
			dst[i] = elem
		}
		return 2, true, nil
	case [3]float32:
		for i, elem := range x {
			if math.IsNaN(float64(elem)) || math.IsInf(float64(elem), 0) {
				return 0, true, fmt.Errorf("component %d: non-finite value %v", i, elem)
			}
			dst[i] = elem
		}
		return 3, true, nil
	case [4]float32:
		for i, elem := range x {
			if math.IsNaN(float64(elem)) || math.IsInf(float64(elem), 0) {
				return 0, true, fmt.Errorf("component %d: non-finite value %v", i, elem)
			}
			dst[i] = elem
		}
		return 4, true, nil
	case [16]float32:
		for i, elem := range x {
			if math.IsNaN(float64(elem)) || math.IsInf(float64(elem), 0) {
				return 0, true, fmt.Errorf("component %d: non-finite value %v", i, elem)
			}
			dst[i] = elem
		}
		return 16, true, nil
	}
	return 0, false, nil
}
