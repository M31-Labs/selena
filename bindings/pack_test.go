package bindings

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"

	"m31labs.dev/selena/ir"
)

func TestPackUniformsStd140(t *testing.T) {
	layout := Layout{
		Material: "Packed",
		UniformBlock: ComputeUniformBlock([]NamedType{
			{Name: "mvp", Type: ir.Mat4},
			{Name: "normalMatrix", Type: ir.Mat3},
			{Name: "baseColor", Type: ir.Vec3},
			{Name: "exposure", Type: ir.Float},
		}),
	}

	buf, err := PackUniforms(layout, map[string]any{
		"mvp":          seq(16),
		"normalMatrix": [9]float32{1, 2, 3, 4, 5, 6, 7, 8, 9},
		"baseColor":    []float64{0.25, 0.5, 0.75},
		"exposure":     2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(buf) != layout.UniformBlock.Size {
		t.Fatalf("buffer length = %d, want %d", len(buf), layout.UniformBlock.Size)
	}

	if got := f32(buf, 0); got != 1 {
		t.Fatalf("mvp[0] = %v, want 1", got)
	}
	if got := f32(buf, 60); got != 16 {
		t.Fatalf("mvp[15] = %v, want 16", got)
	}

	// mat3 uses three 16-byte std140 columns, leaving a 4-byte pad per column.
	if got := f32(buf, 64); got != 1 {
		t.Fatalf("normalMatrix col0 row0 = %v, want 1", got)
	}
	if got := f32(buf, 64+8); got != 3 {
		t.Fatalf("normalMatrix col0 row2 = %v, want 3", got)
	}
	if got := f32(buf, 64+12); got != 0 {
		t.Fatalf("normalMatrix col0 padding = %v, want 0", got)
	}
	if got := f32(buf, 64+16); got != 4 {
		t.Fatalf("normalMatrix col1 row0 = %v, want 4", got)
	}
	if got := f32(buf, 64+40); got != 9 {
		t.Fatalf("normalMatrix col2 row2 = %v, want 9", got)
	}

	// The scalar packs into the vec3 tail, matching ComputeUniformBlock.
	if got := f32(buf, 112); got != 0.25 {
		t.Fatalf("baseColor.r = %v, want 0.25", got)
	}
	if got := f32(buf, 124); got != 2 {
		t.Fatalf("exposure = %v, want 2", got)
	}
}

func TestPackUniformsRejectsBadInputs(t *testing.T) {
	block := ComputeUniformBlock([]NamedType{
		{Name: "baseColor", Type: ir.Vec3},
		{Name: "roughness", Type: ir.Float},
	})

	cases := []struct {
		name   string
		values map[string]any
		want   string
	}{
		{
			name:   "missing",
			values: map[string]any{"baseColor": []float32{1, 1, 1}},
			want:   `missing uniform "roughness"`,
		},
		{
			name: "wrong component count",
			values: map[string]any{
				"baseColor": []float32{1, 1},
				"roughness": 0.5,
			},
			want: `vec3 needs 3 components, got 2`,
		},
		{
			name: "unsupported value type",
			values: map[string]any{
				"baseColor": "red",
				"roughness": 0.5,
			},
			want: `unsupported value type string`,
		},
		{
			name: "non finite",
			values: map[string]any{
				"baseColor": []float32{1, 1, 1},
				"roughness": math.Inf(1),
			},
			want: `non-finite value`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := PackUniformBlock(block, tc.values)
			if err == nil {
				t.Fatal("PackUniformBlock succeeded, want error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want substring %q", err, tc.want)
			}
		})
	}
}

func TestPackUniformsWithDefaults(t *testing.T) {
	block := ComputeUniformBlock([]NamedType{
		{Name: "baseColor", Type: ir.Vec3},
		{Name: "roughness", Type: ir.Float},
	})
	block.Defaults = []DefaultValue{
		{Name: "baseColor", Type: "vec3", Values: []float32{0.25, 0.5, 0.75}},
		{Name: "roughness", Type: "float", Values: []float32{0.4}},
	}

	buf, err := PackUniformBlockWithDefaults(block, map[string]any{"roughness": 0.8})
	if err != nil {
		t.Fatal(err)
	}
	if got := f32(buf, 0); got != 0.25 {
		t.Fatalf("baseColor.r = %v, want default 0.25", got)
	}
	if got := f32(buf, 12); got != 0.8 {
		t.Fatalf("roughness = %v, want override 0.8", got)
	}
}

func u32At(buf []byte, off int) uint32 { return binary.LittleEndian.Uint32(buf[off : off+4]) }

func TestPackIntUintBoolScalarAndArray(t *testing.T) {
	block := UniformBlock{Size: 80, Fields: []Field{
		{Name: "i", Type: "int", Offset: 0, Count: 1, Stride: 4},
		{Name: "u", Type: "uint", Offset: 4, Count: 1, Stride: 4},
		{Name: "b", Type: "bool", Offset: 8, Count: 1, Stride: 4},
		{Name: "ia", Type: "int", Offset: 16, Count: 2, Stride: 16},
		{Name: "ua", Type: "uint", Offset: 48, Count: 2, Stride: 8},
		{Name: "ba", Type: "bool", Offset: 64, Count: 2, Stride: 8},
	}}
	buf, err := PackUniformBlock(block, map[string]any{
		"i": -3, "u": uint32(0x80000001), "b": true,
		"ia": []int{7, -1}, "ua": []uint64{1, 0xffffffff}, "ba": []any{false, 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := u32At(buf, 0); got != 0xfffffffd {
		t.Fatalf("int -3 = %#x", got)
	}
	if got := u32At(buf, 4); got != 0x80000001 {
		t.Fatalf("uint = %#x", got)
	}
	if got := u32At(buf, 8); got != 1 {
		t.Fatalf("bool = %d", got)
	}
	if got := u32At(buf, 16); got != 7 {
		t.Fatalf("ia0 = %d", got)
	}
	if got := u32At(buf, 16+16); got != 0xffffffff {
		t.Fatalf("ia1 = %#x", got)
	}
	if got := u32At(buf, 48); got != 1 {
		t.Fatalf("ua0 = %d", got)
	}
	if got := u32At(buf, 56); got != 0xffffffff {
		t.Fatalf("ua1 = %#x", got)
	}
	if got := u32At(buf, 64); got != 0 {
		t.Fatalf("ba0 = %d", got)
	}
	if got := u32At(buf, 72); got != 1 {
		t.Fatalf("ba1 = %d", got)
	}
	// bool false scalar & float64 defaults
	block2 := UniformBlock{Size: 16, Fields: []Field{{Name: "b", Type: "bool", Offset: 0, Count: 1}, {Name: "b2", Type: "bool", Offset: 4, Count: 1}}, Defaults: []DefaultValue{{Name: "b", Type: "bool", Values: []float32{1}}, {Name: "b2", Type: "bool", Values: []float32{0}}}}
	buf2, err := PackUniformBlockWithDefaults(block2, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if u32At(buf2, 0) != 1 || u32At(buf2, 4) != 0 {
		t.Fatalf("bool defaults = %d %d", u32At(buf2, 0), u32At(buf2, 4))
	}
	buf3, err := PackUniformBlock(block, map[string]any{"i": int32(-3), "u": 5, "b": false, "ia": []float64{1, -2}, "ua": []float32{2, 3}, "ba": []float64{1, 0}})
	if err != nil {
		t.Fatal(err)
	}
	_ = buf3
}
func TestPackIntUintBoolErrors(t *testing.T) {
	mk := func(typ string) UniformBlock {
		return UniformBlock{Size: 16, Fields: []Field{{Name: "x", Type: typ, Offset: 0, Count: 1}}}
	}
	cases := []struct {
		typ string
		v   any
	}{{"int", 1.5}, {"int", true}, {"int", math.NaN()}, {"uint", -1}, {"uint", -1.0}, {"uint", 1.2}, {"bool", 2}, {"bool", 2.0}, {"bool", "true"}, {"float", true}}
	for _, tc := range cases {
		if _, err := PackUniformBlock(mk(tc.typ), map[string]any{"x": tc.v}); err == nil {
			t.Fatalf("%s %v succeeded", tc.typ, tc.v)
		}
	}
}

func seq(n int) []float32 {
	out := make([]float32, n)
	for i := range out {
		out[i] = float32(i + 1)
	}
	return out
}

func f32(buf []byte, offset int) float32 {
	return math.Float32frombits(binary.LittleEndian.Uint32(buf[offset : offset+4]))
}

func checkPackedFloats(t *testing.T, buf []byte, offsets []int, want []float64) {
	t.Helper()
	if len(offsets) != len(want) {
		t.Fatalf("offsets/want length mismatch: %d vs %d", len(offsets), len(want))
	}
	for i, w := range want {
		if got := float64(f32(buf, offsets[i])); math.Abs(got-w) > 1e-6 {
			t.Fatalf("component %d at offset %d = %v, want %v", i, offsets[i], got, w)
		}
	}
}

func TestPackHexColorsVec3Vec4(t *testing.T) {
	cases := []struct {
		name  string
		typ   string
		value any
		want  []float64
	}{
		// vec3: #rgb and #rrggbb only, alpha defaults away (no alpha packed).
		{name: "vec3 #rgb", typ: "vec3", value: "#f00", want: []float64{1, 0, 0}},
		{name: "vec3 #rgb nibbles duplicated", typ: "vec3", value: "#abc", want: []float64{170.0 / 255, 187.0 / 255, 204.0 / 255}},
		{name: "vec3 #rgb uppercase", typ: "vec3", value: "#ABC", want: []float64{170.0 / 255, 187.0 / 255, 204.0 / 255}},
		{name: "vec3 #rrggbb", typ: "vec3", value: "#ff8000", want: []float64{1, 128.0 / 255, 0}},
		{name: "vec3 #rrggbb uppercase", typ: "vec3", value: "#FF8000", want: []float64{1, 128.0 / 255, 0}},
		{name: "vec3 #rrggbb mixed case", typ: "vec3", value: "#12aBc3", want: []float64{0x12 / 255.0, 0xab / 255.0, 0xc3 / 255.0}},
		{name: "vec3 black", typ: "vec3", value: "#000000", want: []float64{0, 0, 0}},
		{name: "vec3 white", typ: "vec3", value: "#ffffff", want: []float64{1, 1, 1}},
		// vec4: all four forms; alpha defaults to 1 when omitted.
		{name: "vec4 #rgb alpha defaults", typ: "vec4", value: "#f00", want: []float64{1, 0, 0, 1}},
		{name: "vec4 #rgba", typ: "vec4", value: "#f008", want: []float64{1, 0, 0, 136.0 / 255}},
		{name: "vec4 #rgba nibbles duplicated", typ: "vec4", value: "#abcd", want: []float64{170.0 / 255, 187.0 / 255, 204.0 / 255, 221.0 / 255}},
		{name: "vec4 #rgba uppercase", typ: "vec4", value: "#ABCD", want: []float64{170.0 / 255, 187.0 / 255, 204.0 / 255, 221.0 / 255}},
		{name: "vec4 #rrggbb alpha defaults", typ: "vec4", value: "#00ff00", want: []float64{0, 1, 0, 1}},
		{name: "vec4 #rrggbbaa", typ: "vec4", value: "#ff000080", want: []float64{1, 0, 0, 128.0 / 255}},
		{name: "vec4 #rrggbbaa uppercase", typ: "vec4", value: "#11223344", want: []float64{0x11 / 255.0, 0x22 / 255.0, 0x33 / 255.0, 0x44 / 255.0}},
		{name: "vec4 #RRGGBBAA mixed case", typ: "vec4", value: "#AaBbCcDd", want: []float64{0xaa / 255.0, 0xbb / 255.0, 0xcc / 255.0, 0xdd / 255.0}},
		// A lone hex string in a one-element []any also unpacks as the vec4.
		{name: "vec4 []any single hex", typ: "vec4", value: []any{"#f008"}, want: []float64{1, 0, 0, 136.0 / 255}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			block := UniformBlock{Size: 16, Fields: []Field{{Name: "c", Type: tc.typ, Offset: 0, Count: 1}}}
			buf, err := PackUniformBlock(block, map[string]any{"c": tc.value})
			if err != nil {
				t.Fatal(err)
			}
			offsets := make([]int, len(tc.want))
			for i := range offsets {
				offsets[i] = i * 4
			}
			checkPackedFloats(t, buf, offsets, tc.want)
		})
	}
}

func TestPackHexColorsArrays(t *testing.T) {
	cases := []struct {
		name  string
		typ   ir.Type
		value any
		want  []float64 // flat components, element stride 16 bytes
	}{
		{
			name:  "vec3 array []string #rgb",
			typ:   ir.Vec3,
			value: []string{"#f00", "#00FF00"},
			want:  []float64{1, 0, 0, 0, 1, 0},
		},
		{
			name:  "vec3 array []string #rrggbb",
			typ:   ir.Vec3,
			value: []string{"#ff8000", "#0000ff"},
			want:  []float64{1, 128.0 / 255, 0, 0, 0, 1},
		},
		{
			name:  "vec3 array mixed hex and nested numeric slice",
			typ:   ir.Vec3,
			value: []any{"#ff8000", []float64{0.25, 0.5, 0.75}},
			want:  []float64{1, 128.0 / 255, 0, 0.25, 0.5, 0.75},
		},
		{
			name:  "vec3 array mixed nested []any numeric and hex",
			typ:   ir.Vec3,
			value: []any{[]any{1.0, 0.5, 0.0}, "#0000ff"},
			want:  []float64{1, 0.5, 0, 0, 0, 1},
		},
		{
			name:  "vec3 array mixed flat hex and numeric scalars",
			typ:   ir.Vec3,
			value: []any{"#f00", 0.0, 1.0, 0.0},
			want:  []float64{1, 0, 0, 0, 1, 0},
		},
		{
			name:  "vec4 array []string #rgba and #rrggbbaa",
			typ:   ir.Vec4,
			value: []string{"#f008", "#11223344"},
			want:  []float64{1, 0, 0, 136.0 / 255, 0x11 / 255.0, 0x22 / 255.0, 0x33 / 255.0, 0x44 / 255.0},
		},
		{
			name:  "vec4 array []string #rgb defaults alpha",
			typ:   ir.Vec4,
			value: []string{"#f00", "#00ff00"},
			want:  []float64{1, 0, 0, 1, 0, 1, 0, 1},
		},
		{
			name:  "vec4 array mixed hex and nested numeric slice",
			typ:   ir.Vec4,
			value: []any{"#abc", []any{0.1, 0.2, 0.3, 0.4}},
			want:  []float64{170.0 / 255, 187.0 / 255, 204.0 / 255, 1, 0.1, 0.2, 0.3, 0.4},
		},
		{
			name:  "vec4 array nested slice containing hex",
			typ:   ir.Vec4,
			value: []any{[]string{"#fff"}, "#00000080"},
			want:  []float64{1, 1, 1, 1, 0, 0, 0, 128.0 / 255},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			block := ComputeUniformBlock([]NamedType{{Name: "colors", Type: tc.typ, Count: 2}})
			buf, err := PackUniformBlock(block, map[string]any{"colors": tc.value})
			if err != nil {
				t.Fatal(err)
			}
			compsPerElem := len(tc.want) / 2
			offsets := make([]int, len(tc.want))
			for i := range offsets {
				elem, c := i/compsPerElem, i%compsPerElem
				offsets[i] = elem*16 + c*4
			}
			checkPackedFloats(t, buf, offsets, tc.want)
		})
	}
}

func TestPackHexColorsErrors(t *testing.T) {
	mk := func(typ string, count int) UniformBlock {
		stride := 4
		if count > 1 {
			stride = 16
		}
		return UniformBlock{Size: 64, Fields: []Field{{Name: "x", Type: typ, Offset: 0, Count: count, Stride: stride}}}
	}
	cases := []struct {
		name  string
		typ   string
		count int
		value any
		want  string
	}{
		{name: "vec3 rejects #rgba", typ: "vec3", count: 1, value: "#f008", want: "alpha channel present"},
		{name: "vec3 rejects #rrggbbaa", typ: "vec3", count: 1, value: "#ff000080", want: "vec3 field"},
		{name: "vec3 array rejects alpha element", typ: "vec3", count: 2, value: []string{"#f00", "#f008"}, want: "alpha channel present"},
		{name: "vec3 invalid hex digit short", typ: "vec3", count: 1, value: "#gg0", want: "invalid hex color"},
		{name: "vec3 invalid hex digit long", typ: "vec3", count: 1, value: "#ff00zz", want: "non-hex character"},
		{name: "vec3 wrong length 5", typ: "vec3", count: 1, value: "#12345", want: "invalid hex color"},
		{name: "vec3 wrong length 7", typ: "vec3", count: 1, value: "#1234567", want: "invalid hex color"},
		{name: "vec3 wrong length 2", typ: "vec3", count: 1, value: "#12", want: "invalid hex color"},
		{name: "vec3 empty after hash", typ: "vec3", count: 1, value: "#", want: "invalid hex color"},
		{name: "vec4 wrong length", typ: "vec4", count: 1, value: "#12345", want: "invalid hex color"},
		{name: "vec4 invalid hex digits", typ: "vec4", count: 1, value: "#gggggg", want: "invalid hex color"},
		{name: "vec4 array invalid element", typ: "vec4", count: 2, value: []any{"#f00", "#gg0"}, want: "invalid hex color"},
		{name: "vec3 string without hash", typ: "vec3", count: 1, value: "ff0000", want: "unsupported value type string"},
		{name: "vec3 array named color element", typ: "vec3", count: 2, value: []any{"#f00", "red"}, want: "unsupported component type string"},
		{name: "hex on float", typ: "float", count: 1, value: "#fff", want: "only supported for vec3/vec4 fields, not float"},
		{name: "hex on vec2", typ: "vec2", count: 1, value: "#fff", want: "only supported for vec3/vec4 fields, not vec2"},
		{name: "hex on mat4", typ: "mat4", count: 1, value: "#ffffffff", want: "only supported for vec3/vec4 fields, not mat4"},
		{name: "hex on mat3", typ: "mat3", count: 1, value: "#fff", want: "only supported for vec3/vec4 fields, not mat3"},
		{name: "hex on int", typ: "int", count: 1, value: "#fff", want: "only supported for vec3/vec4 fields, not int"},
		{name: "hex on uint", typ: "uint", count: 1, value: "#fff", want: "only supported for vec3/vec4 fields, not uint"},
		{name: "hex on bool", typ: "bool", count: 1, value: "#fff", want: "only supported for vec3/vec4 fields, not bool"},
		{name: "hex on float array", typ: "float", count: 2, value: []string{"#fff", "#000"}, want: "only supported for vec3/vec4 fields, not float"},
		{name: "hex on vec2 array", typ: "vec2", count: 2, value: []string{"#fff", "#000"}, want: "only supported for vec3/vec4 fields, not vec2"},
		{name: "hex on int array", typ: "int", count: 2, value: []string{"#fff", "#000"}, want: "only supported for vec3/vec4 fields, not int"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := PackUniformBlock(mk(tc.typ, tc.count), map[string]any{"x": tc.value})
			if err == nil {
				t.Fatal("PackUniformBlock succeeded, want error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want substring %q", err, tc.want)
			}
		})
	}
}

func TestParseHexColor(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		want     [4]float64
		channels int
	}{
		{name: "#rgb red", input: "#f00", want: [4]float64{1, 0, 0, 1}, channels: 3},
		{name: "#rgb nibbles duplicated", input: "#abc", want: [4]float64{170.0 / 255, 187.0 / 255, 204.0 / 255, 1}, channels: 3},
		{name: "#rgb uppercase", input: "#ABC", want: [4]float64{170.0 / 255, 187.0 / 255, 204.0 / 255, 1}, channels: 3},
		{name: "#rgb black", input: "#000", want: [4]float64{0, 0, 0, 1}, channels: 3},
		{name: "#rgba", input: "#f008", want: [4]float64{1, 0, 0, 136.0 / 255}, channels: 4},
		{name: "#rgba nibbles duplicated", input: "#abcd", want: [4]float64{170.0 / 255, 187.0 / 255, 204.0 / 255, 221.0 / 255}, channels: 4},
		{name: "#rgba uppercase", input: "#ABCD", want: [4]float64{170.0 / 255, 187.0 / 255, 204.0 / 255, 221.0 / 255}, channels: 4},
		{name: "#rrggbb", input: "#ff8000", want: [4]float64{1, 128.0 / 255, 0, 1}, channels: 3},
		{name: "#rrggbb uppercase", input: "#FF8000", want: [4]float64{1, 128.0 / 255, 0, 1}, channels: 3},
		{name: "#rrggbb mixed case", input: "#12aBc3", want: [4]float64{0x12 / 255.0, 0xab / 255.0, 0xc3 / 255.0, 1}, channels: 3},
		{name: "#rrggbb black", input: "#000000", want: [4]float64{0, 0, 0, 1}, channels: 3},
		{name: "#rrggbb white", input: "#ffffff", want: [4]float64{1, 1, 1, 1}, channels: 3},
		{name: "#rrggbbaa", input: "#ff000080", want: [4]float64{1, 0, 0, 128.0 / 255}, channels: 4},
		{name: "#rrggbbaa uppercase", input: "#11223344", want: [4]float64{0x11 / 255.0, 0x22 / 255.0, 0x33 / 255.0, 0x44 / 255.0}, channels: 4},
		{name: "#rrggbbaa mixed case", input: "#AaBbCcDd", want: [4]float64{0xaa / 255.0, 0xbb / 255.0, 0xcc / 255.0, 0xdd / 255.0}, channels: 4},
		{name: "#rrggbbaa transparent", input: "#12345600", want: [4]float64{0x12 / 255.0, 0x34 / 255.0, 0x56 / 255.0, 0}, channels: 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rgba, channels, err := ParseHexColor(tc.input)
			if err != nil {
				t.Fatal(err)
			}
			if channels != tc.channels {
				t.Fatalf("channels = %d, want %d", channels, tc.channels)
			}
			for i, w := range tc.want {
				if got := float64(rgba[i]); math.Abs(got-w) > 1e-6 {
					t.Fatalf("rgba[%d] = %v, want %v (input %q)", i, got, w, tc.input)
				}
			}
		})
	}
}

func TestParseHexColorErrors(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string // exact error string, matching pre-split parseHexColor
	}{
		{name: "empty", input: "", want: `invalid hex color "": must start with '#'`},
		{name: "missing hash", input: "ff0000", want: `invalid hex color "ff0000": must start with '#'`},
		{name: "named color", input: "red", want: `invalid hex color "red": must start with '#'`},
		{name: "hash only", input: "#", want: `invalid hex color "#": want #rgb, #rgba, #rrggbb or #rrggbbaa`},
		{name: "too short 2", input: "#12", want: `invalid hex color "#12": want #rgb, #rgba, #rrggbb or #rrggbbaa`},
		{name: "wrong length 5", input: "#12345", want: `invalid hex color "#12345": want #rgb, #rgba, #rrggbb or #rrggbbaa`},
		{name: "wrong length 7", input: "#1234567", want: `invalid hex color "#1234567": want #rgb, #rgba, #rrggbb or #rrggbbaa`},
		{name: "too long 9", input: "#123456789", want: `invalid hex color "#123456789": want #rgb, #rgba, #rrggbb or #rrggbbaa`},
		{name: "non-hex short", input: "#gg0", want: `invalid hex color "#gg0": non-hex character 'g'`},
		{name: "non-hex short alpha", input: "#f00g", want: `invalid hex color "#f00g": non-hex character 'g'`},
		{name: "non-hex long hi nibble", input: "#ff00zz", want: `invalid hex color "#ff00zz": non-hex character 'z'`},
		{name: "non-hex long lo nibble", input: "#f0f0f0fg", want: `invalid hex color "#f0f0f0fg": non-hex character 'g'`},
		{name: "non-hex space", input: "#12 456", want: `invalid hex color "#12 456": non-hex character ' '`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rgba, channels, err := ParseHexColor(tc.input)
			if err == nil {
				t.Fatalf("ParseHexColor(%q) succeeded with %v/%d, want error", tc.input, rgba, channels)
			}
			if err.Error() != tc.want {
				t.Fatalf("error = %q, want %q", err.Error(), tc.want)
			}
			if channels != 0 {
				t.Fatalf("channels = %d, want 0 on error", channels)
			}
			if rgba != ([4]float32{}) {
				t.Fatalf("rgba = %v, want zero on error", rgba)
			}
		})
	}
}

func TestParseHexColorZeroAllocs(t *testing.T) {
	for _, input := range []string{"#f00", "#f008", "#FF8000", "#AaBbCcDd", "#12345678"} {
		input := input
		allocs := testing.AllocsPerRun(100, func() {
			_, _, _ = ParseHexColor(input)
		})
		if allocs != 0 {
			t.Fatalf("ParseHexColor(%q): %v allocs per run, want 0", input, allocs)
		}
	}
}
