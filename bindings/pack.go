package bindings

import (
	"encoding/binary"
	"fmt"
	"math"
	"reflect"
	"strings"
)

// PackUniforms packs host values into layout's std140 uniform block.
//
// Values are keyed by descriptor field name. Scalars may be any Go integer or
// float type. Vectors and matrices may be slices or arrays of numeric values.
// vec3/vec4 fields (including arrays of them) may also be given as hex color
// strings: #rgb, #rrggbb, and for vec4 also #rgba and #rrggbbaa.
// Matrix values are expected in column-major order, matching GLSL/WGSL/Metal
// shader convention.
func PackUniforms(layout Layout, values map[string]any) ([]byte, error) {
	return PackUniformBlock(layout.UniformBlock, values)
}

// PackUniformBlock packs host values into block's std140 byte layout.
func PackUniformBlock(block UniformBlock, values map[string]any) ([]byte, error) {
	return packUniformBlock(block, values, false)
}

// PackUniformsWithDefaults packs host values into layout's uniform block,
// filling omitted fields from descriptor defaults when available.
func PackUniformsWithDefaults(layout Layout, values map[string]any) ([]byte, error) {
	return PackUniformBlockWithDefaults(layout.UniformBlock, values)
}

// PackUniformBlockWithDefaults packs host values into block's std140 byte
// layout, filling omitted fields from descriptor defaults when available.
func PackUniformBlockWithDefaults(block UniformBlock, values map[string]any) ([]byte, error) {
	return packUniformBlock(block, values, true)
}

func packUniformBlock(block UniformBlock, values map[string]any, useDefaults bool) ([]byte, error) {
	out := make([]byte, block.Size)
	var defaults map[string]DefaultValue
	if useDefaults && len(block.Defaults) > 0 {
		defaults = make(map[string]DefaultValue, len(block.Defaults))
		for _, d := range block.Defaults {
			defaults[d.Name] = d
		}
	}
	for _, field := range block.Fields {
		value, ok := values[field.Name]
		if !ok {
			d, hasDefault := defaults[field.Name]
			if !hasDefault {
				return nil, fmt.Errorf("missing uniform %q", field.Name)
			}
			value = d.Values
		}
		if isIntLike(field.Type) {
			if hex, ok := firstHexColor(value); ok {
				return nil, fmt.Errorf("uniform %q: hex color %q is only supported for vec3/vec4 fields, not %s", field.Name, hex, field.Type)
			}
			if err := packIntLikeField(out, field, value); err != nil {
				return nil, fmt.Errorf("uniform %q: %w", field.Name, err)
			}
			continue
		}
		floats, err := fieldNumericValues(field, value)
		if err != nil {
			return nil, fmt.Errorf("uniform %q: %w", field.Name, err)
		}
		if err := packField(out, field, floats); err != nil {
			return nil, fmt.Errorf("uniform %q: %w", field.Name, err)
		}
	}
	return out, nil
}

func packField(out []byte, field Field, values []float32) error {
	if field.Count > 1 {
		// Array uniform: pack each element at std140 stride (field.Stride bytes).
		elemComps, ok := componentCount(field.Type)
		if !ok {
			return fmt.Errorf("unsupported array element type %q", field.Type)
		}
		wantTotal := elemComps * field.Count
		if len(values) != wantTotal {
			return fmt.Errorf("%s[%d] needs %d components, got %d", field.Type, field.Count, wantTotal, len(values))
		}
		stride := field.Stride
		for elem := 0; elem < field.Count; elem++ {
			for c := 0; c < elemComps; c++ {
				writeFloat32(out, field.Offset+elem*stride+c*4, values[elem*elemComps+c])
			}
		}
		return nil
	}
	want, ok := componentCount(field.Type)
	if !ok {
		return fmt.Errorf("unsupported type %q", field.Type)
	}
	if len(values) != want {
		return fmt.Errorf("%s needs %d components, got %d", field.Type, want, len(values))
	}
	switch field.Type {
	case "mat3":
		for col := 0; col < 3; col++ {
			for row := 0; row < 3; row++ {
				writeFloat32(out, field.Offset+col*16+row*4, values[col*3+row])
			}
		}
	default:
		for i, v := range values {
			writeFloat32(out, field.Offset+i*4, v)
		}
	}
	return nil
}

func componentCount(t string) (int, bool) {
	switch t {
	case "int", "uint", "bool":
		return 1, true
	case "float":
		return 1, true
	case "vec2":
		return 2, true
	case "vec3":
		return 3, true
	case "vec4":
		return 4, true
	case "mat3":
		return 9, true
	case "mat4":
		return 16, true
	default:
		return 0, false
	}
}

func finiteFloat32(f float64) (float32, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("non-finite value %v", f)
	}
	return float32(f), nil
}

func numericValues(v any) ([]float32, error) {
	switch x := v.(type) {
	case float32:
		f, err := finiteFloat32(float64(x))
		if err != nil {
			return nil, err
		}
		return []float32{f}, nil
	case float64:
		f, err := finiteFloat32(x)
		if err != nil {
			return nil, err
		}
		return []float32{f}, nil
	case int:
		return []float32{float32(x)}, nil
	case int32:
		return []float32{float32(x)}, nil
	case []float32:
		out := make([]float32, len(x))
		for i, elem := range x {
			f, err := finiteFloat32(float64(elem))
			if err != nil {
				return nil, fmt.Errorf("component %d: %w", i, err)
			}
			out[i] = f
		}
		return out, nil
	case []float64:
		out := make([]float32, len(x))
		for i, elem := range x {
			f, err := finiteFloat32(elem)
			if err != nil {
				return nil, fmt.Errorf("component %d: %w", i, err)
			}
			out[i] = f
		}
		return out, nil
	case [2]float32:
		return numericValues(x[:])
	case [3]float32:
		return numericValues(x[:])
	case [4]float32:
		return numericValues(x[:])
	case [16]float32:
		return numericValues(x[:])
	}
	rv := reflect.ValueOf(v)
	if !rv.IsValid() {
		return nil, fmt.Errorf("nil value")
	}
	switch rv.Kind() {
	case reflect.Float32, reflect.Float64, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		f, err := numericValue(rv)
		if err != nil {
			return nil, err
		}
		return []float32{f}, nil
	case reflect.Array, reflect.Slice:
		out := make([]float32, rv.Len())
		for i := 0; i < rv.Len(); i++ {
			f, err := numericValue(rv.Index(i))
			if err != nil {
				return nil, fmt.Errorf("component %d: %w", i, err)
			}
			out[i] = f
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported value type %T", v)
	}
}

func numericValue(v reflect.Value) (float32, error) {
	for v.Kind() == reflect.Interface {
		if v.IsNil() {
			return 0, fmt.Errorf("nil component")
		}
		v = v.Elem()
	}
	var f float64
	switch v.Kind() {
	case reflect.Float32, reflect.Float64:
		f = v.Convert(reflect.TypeOf(float64(0))).Float()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		f = float64(v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		f = float64(v.Uint())
	default:
		return 0, fmt.Errorf("unsupported component type %s", v.Kind())
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("non-finite value %v", f)
	}
	return float32(f), nil
}

// fieldNumericValues resolves a field value to float components. It behaves
// like numericValues except that vec3/vec4 fields may contain hex color
// strings, which expand to 3 (vec3) or 4 (vec4, alpha defaulting to 1 when
// omitted) components in [0..1].
func fieldNumericValues(field Field, value any) ([]float32, error) {
	if hex, ok := firstHexColor(value); ok {
		if field.Type != "vec3" && field.Type != "vec4" {
			return nil, fmt.Errorf("hex color %q is only supported for vec3/vec4 fields, not %s", hex, field.Type)
		}
		return hexColorValues(field.Type, value)
	}
	return numericValues(value)
}

// firstHexColor reports the first string starting with '#' found in value
// (or in a nested slice/array element), if any.
func firstHexColor(value any) (string, bool) {
	switch s := value.(type) {
	case string:
		if strings.HasPrefix(s, "#") {
			return s, true
		}
		return "", false
	case float32, float64, int, int32, int64, uint, uint32, bool,
		[]float32, []float64, []int, [2]float32, [3]float32, [4]float32, [16]float32:
		return "", false
	}
	return firstHexColorValue(reflect.ValueOf(value))
}

func firstHexColorValue(v reflect.Value) (string, bool) {
	v = unwrap(v)
	if !v.IsValid() {
		return "", false
	}
	switch v.Kind() {
	case reflect.String:
		s := v.String()
		if strings.HasPrefix(s, "#") {
			return s, true
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if s, ok := firstHexColorValue(v.Index(i)); ok {
				return s, true
			}
		}
	}
	return "", false
}

// hexColorValues flattens a vec3/vec4 field value, expanding each hex color
// string element to its components and each numeric scalar (or nested slice
// of scalars) to its numeric components.
func hexColorValues(fieldType string, value any) ([]float32, error) {
	rv := unwrap(reflect.ValueOf(value))
	if !rv.IsValid() {
		return nil, fmt.Errorf("nil value")
	}
	var out []float32
	if err := appendColorValues(rv, fieldType, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func appendColorValues(v reflect.Value, fieldType string, out *[]float32) error {
	v = unwrap(v)
	if !v.IsValid() {
		return fmt.Errorf("nil component")
	}
	switch v.Kind() {
	case reflect.String:
		s := v.String()
		if !strings.HasPrefix(s, "#") {
			return fmt.Errorf("unsupported component type string")
		}
		rgba, channels, err := ParseHexColor(s)
		if err != nil {
			return err
		}
		if fieldType == "vec3" && channels == 4 {
			return fmt.Errorf("invalid hex color %q for vec3 field: alpha channel present, want #rgb or #rrggbb", s)
		}
		if fieldType == "vec4" {
			// ParseHexColor defaults omitted alpha to 1.0 in rgba[3].
			*out = append(*out, rgba[:]...)
		} else {
			*out = append(*out, rgba[:channels]...)
		}
		return nil
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			if err := appendColorValues(v.Index(i), fieldType, out); err != nil {
				return fmt.Errorf("component %d: %w", i, err)
			}
		}
		return nil
	default:
		f, err := numericValue(v)
		if err != nil {
			return err
		}
		*out = append(*out, f)
		return nil
	}
}

func isIntLike(t string) bool { return t == "int" || t == "uint" || t == "bool" }

func rawElements(value any) ([]reflect.Value, error) {
	rv := reflect.ValueOf(value)
	if !rv.IsValid() {
		return nil, fmt.Errorf("nil value")
	}
	for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil, fmt.Errorf("nil value")
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Array || rv.Kind() == reflect.Slice {
		out := make([]reflect.Value, rv.Len())
		for i := range out {
			out[i] = rv.Index(i)
		}
		return out, nil
	}
	return []reflect.Value{rv}, nil
}

func unwrap(v reflect.Value) reflect.Value {
	for v.Kind() == reflect.Interface || v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return v
		}
		v = v.Elem()
	}
	return v
}

func packIntLikeField(out []byte, field Field, value any) error {
	elems, err := rawElements(value)
	if err != nil {
		return err
	}
	count := field.Count
	if count <= 0 {
		count = 1
	}
	if len(elems) != count {
		return fmt.Errorf("%s needs %d components, got %d", field.Type, count, len(elems))
	}
	stride := field.Stride
	if stride == 0 {
		stride = 4
	}
	for i, e := range elems {
		var u uint32
		var err error
		switch field.Type {
		case "int":
			u, err = toInt32(e)
		case "uint":
			u, err = toUint32(e)
		case "bool":
			u, err = toBool32(e)
		}
		if err != nil {
			return err
		}
		off := field.Offset
		if field.Count > 1 {
			off += i * stride
		}
		binary.LittleEndian.PutUint32(out[off:off+4], u)
	}
	return nil
}

func toInt32(v reflect.Value) (uint32, error) {
	v = unwrap(v)
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		iv := v.Int()
		if iv < math.MinInt32 || iv > math.MaxInt32 {
			return 0, fmt.Errorf("int value %d out of range", iv)
		}
		return uint32(int32(iv)), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		uv := v.Uint()
		if uv > math.MaxInt32 {
			return 0, fmt.Errorf("int value %d out of range", uv)
		}
		return uint32(int32(uv)), nil
	case reflect.Float32, reflect.Float64:
		f := v.Convert(reflect.TypeOf(float64(0))).Float()
		if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f || f < math.MinInt32 || f > math.MaxInt32 {
			return 0, fmt.Errorf("int value %v out of range or non-integral", f)
		}
		return uint32(int32(f)), nil
	default:
		return 0, fmt.Errorf("unsupported component type %s", v.Kind())
	}
}
func toUint32(v reflect.Value) (uint32, error) {
	v = unwrap(v)
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		iv := v.Int()
		if iv < 0 || iv > math.MaxUint32 {
			return 0, fmt.Errorf("uint value %d out of range", iv)
		}
		return uint32(iv), nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		uv := v.Uint()
		if uv > math.MaxUint32 {
			return 0, fmt.Errorf("uint value %d out of range", uv)
		}
		return uint32(uv), nil
	case reflect.Float32, reflect.Float64:
		f := v.Convert(reflect.TypeOf(float64(0))).Float()
		if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f || f < 0 || f > math.MaxUint32 {
			return 0, fmt.Errorf("uint value %v out of range or non-integral", f)
		}
		return uint32(f), nil
	default:
		return 0, fmt.Errorf("unsupported component type %s", v.Kind())
	}
}
func toBool32(v reflect.Value) (uint32, error) {
	v = unwrap(v)
	switch v.Kind() {
	case reflect.Bool:
		if v.Bool() {
			return 1, nil
		}
		return 0, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if v.Int() == 0 {
			return 0, nil
		}
		if v.Int() == 1 {
			return 1, nil
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		if v.Uint() == 0 {
			return 0, nil
		}
		if v.Uint() == 1 {
			return 1, nil
		}
	case reflect.Float32, reflect.Float64:
		f := v.Convert(reflect.TypeOf(float64(0))).Float()
		if f == 0 {
			return 0, nil
		}
		if f == 1 {
			return 1, nil
		}
		return 0, fmt.Errorf("bool value %v out of range", f)
	}
	return 0, fmt.Errorf("bool value %v out of range", v)
}

func writeFloat32(out []byte, offset int, value float32) {
	binary.LittleEndian.PutUint32(out[offset:offset+4], math.Float32bits(value))
}
