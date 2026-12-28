package bindgen

import (
	"bytes"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"m31labs.dev/selena/artifact"
	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/lower"
	"m31labs.dev/selena/parse"
)

// GenerateKuda emits a Kuda struct and functions to initialize, validate and
// pack it. Source annotations supply @range checks for the selected material.
func GenerateKuda(src []byte, opts Options) (GeneratedFile, error) {
	program, err := parse.Program(src)
	if err != nil {
		return GeneratedFile{}, err
	}
	i, err := materialIndex(program, opts.MaterialName)
	if err != nil {
		return GeneratedFile{}, err
	}
	_, layout, err := lower.LowerProgram(program, i)
	if err != nil {
		return GeneratedFile{}, err
	}
	ui, err := artifact.ParseParamUIMetadata(src)
	if err != nil {
		return GeneratedFile{}, err
	}
	return generateKuda(layout, opts, ui)
}

// GenerateKudaLayout emits bindings for one already compiled material. It uses
// descriptor defaults and offsets. Source-only @range annotations are absent.
// For a type T, use DefaultT(&mut v) and PackT(&v, dst) with a []mut u8 of
// at least TByteSize bytes. PackT returns false before writing on any error.
func GenerateKudaLayout(layout bindings.Layout, opts Options) (GeneratedFile, error) {
	return generateKuda(layout, opts, artifact.ParamUISchema{})
}

var kudaIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func validKudaIdent(name string) bool {
	if !kudaIdent.MatchString(name) {
		return false
	}
	switch name {
	case "_", "after", "all", "alt", "any", "arena", "as", "at", "before", "bench",
		"bind", "bool", "break", "cap", "capability", "chan", "const", "continue", "ctl",
		"defer", "dir", "e2e", "each", "else", "enum", "errdefer", "exec", "expect",
		"extern", "fail", "false", "file", "for", "func", "given", "guard", "if", "impl",
		"import", "in", "integration", "let", "linear", "match", "matches", "module",
		"mount", "mut", "none", "null", "par", "pkg", "property", "reject", "return",
		"rfork", "ro", "rw", "stat", "str", "struct", "table", "test", "then", "timeout",
		"trait", "true", "type", "unit", "uses", "var", "verify", "void", "when", "while", "wo",
		"Arena", "Bytes", "Duration", "Fid", "Money", "mat4f", "vec4f", "vec4i", "vec16u8",
		"f32", "f64", "usize", "isize", "u8", "u16", "u32", "u64", "u128", "i8", "i16", "i32",
		"i64", "i128", "u16be", "u16le", "u32be", "u32le", "u64be", "u64le", "i16be", "i16le",
		"i32be", "i32le", "i64be", "i64le":
		return false
	}
	return true
}

type kudaField struct {
	field        bindings.Field
	name, scalar string
	width, count int // logical component width and total components
	defaults     []float32
	control      artifact.ParamUIControl
}

// Check the layout before embedding offsets in generated code. In particular,
// an array of matrices cannot fit the descriptor's 16-byte element stride.
func kudaFields(block bindings.UniformBlock) ([]kudaField, error) {
	if block.Size < 0 || uint64(block.Size) > math.MaxUint32 {
		return nil, fmt.Errorf("invalid Kuda uniform block size %d", block.Size)
	}
	types := make([]bindings.NamedType, len(block.Fields))
	fields := make([]kudaField, len(block.Fields))
	index := make(map[string]int)
	names := make(map[string]string)
	for i, field := range block.Fields {
		name := exportedIdent(field.Name)
		if !validKudaIdent(name) {
			return nil, fmt.Errorf("uniform %q cannot be represented as a Kuda field", field.Name)
		}
		if prev, ok := names[name]; ok {
			return nil, fmt.Errorf("uniforms %q and %q both map to Kuda field %s", prev, field.Name, name)
		}
		names[name] = field.Name
		index[field.Name] = i
		width, ok := uniformComponents(field.Type)
		scalar := "f32"
		if !ok {
			width = 1
			switch field.Type {
			case "int":
				scalar = "i32"
			case "uint":
				scalar = "u32"
			case "bool":
				scalar = "bool"
			default:
				return nil, fmt.Errorf("uniform %q has unsupported binding type %q", field.Name, field.Type)
			}
		}
		if field.Count < 0 || (field.Count > 1 && (width > 4 || field.Count > block.Size/16)) {
			return nil, fmt.Errorf("invalid Kuda array layout for uniform %q", field.Name)
		}
		types[i] = bindings.NamedType{Name: field.Name, Type: ir.Type(field.Type), Count: field.Count}
		fields[i] = kudaField{field: field, name: name, scalar: scalar, width: width, count: width * max(1, field.Count)}
	}
	want := bindings.ComputeUniformBlock(types)
	if want.Size != block.Size {
		return nil, fmt.Errorf("uniform block size %d does not match std140 size %d", block.Size, want.Size)
	}
	for i, f := range block.Fields {
		expected := want.Fields[i]
		if f.Name != expected.Name || f.Offset != expected.Offset || f.Size != expected.Size || f.Stride != expected.Stride {
			return nil, fmt.Errorf("uniform %q does not match its std140 layout", f.Name)
		}
	}
	for _, d := range block.Defaults {
		i, ok := index[d.Name]
		if !ok {
			return nil, fmt.Errorf("unknown uniform default %q", d.Name)
		}
		f := &fields[i]
		if f.defaults != nil || (d.Type != "" && d.Type != f.field.Type) || len(d.Values) != f.count {
			return nil, fmt.Errorf("invalid default for uniform %q", d.Name)
		}
		for _, v := range d.Values {
			n := float64(v)
			if math.IsInf(n, 0) || math.IsNaN(n) ||
				f.scalar == "bool" && n != 0 && n != 1 ||
				f.scalar == "i32" && (n < math.MinInt32 || n > math.MaxInt32 || n != math.Trunc(n)) ||
				f.scalar == "u32" && (n < 0 || n > math.MaxUint32 || n != math.Trunc(n)) {
				return nil, fmt.Errorf("invalid %s default for uniform %q", f.scalar, d.Name)
			}
		}
		f.defaults = d.Values
	}
	return fields, nil
}

func generateKuda(layout bindings.Layout, opts Options, ui artifact.ParamUISchema) (GeneratedFile, error) {
	pkg := opts.PackageName
	if pkg == "" {
		pkg = "material"
	}
	for _, part := range strings.Split(pkg, ".") {
		if !validKudaIdent(part) {
			return GeneratedFile{}, fmt.Errorf("invalid Kuda package name %q", pkg)
		}
	}
	name := opts.TypeName
	if name == "" {
		name = exportedIdent(layout.Material)
	}
	if !validKudaIdent(name) {
		return GeneratedFile{}, fmt.Errorf("invalid Kuda type name %q", name)
	}
	block := layout.UniformBlock
	fields, err := kudaFields(block)
	if err != nil {
		return GeneratedFile{}, err
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "pkg %s\n\nconst %sByteSize: usize = %d\n", pkg, name, block.Size)
	for _, f := range fields {
		fmt.Fprintf(&b, "const %s%sOffset: usize = %d\n", name, f.name, f.field.Offset)
	}
	b.WriteString("\n// Vectors, column-major matrices and arrays use contiguous components.\n")
	fmt.Fprintf(&b, "struct %s {\n", name)
	for i, f := range fields {
		for _, c := range ui.Controls {
			if c.Material == layout.Material && c.Name == f.field.Name {
				fields[i].control = c
			}
		}
		fmt.Fprintf(&b, "    %s: ", f.name)
		if f.count > 1 {
			fmt.Fprintf(&b, "[%d]", f.count)
		}
		fmt.Fprintf(&b, "%s,\n", f.scalar)
	}
	b.WriteString("}\n")
	writeKudaDefaults(&b, name, fields)
	writeKudaValidate(&b, name, fields)
	writeKudaPack(&b, name, fields)
	return GeneratedFile{Code: b.Bytes(), StructName: name, ByteSize: block.Size, FloatCount: block.Size / 4, FieldCount: len(fields)}, nil
}

func kudaFloat(n float64, bits int) string {
	lit := strconv.FormatFloat(n, 'f', -1, bits)
	if !strings.Contains(lit, ".") {
		lit += ".0"
	}
	return lit + "f" + strconv.Itoa(bits)
}

func kudaLiteral(scalar string, v float32) string {
	switch scalar {
	case "i32":
		return strconv.FormatInt(int64(v), 10)
	case "u32":
		return strconv.FormatUint(uint64(v), 10) + "u32"
	case "bool":
		return strconv.FormatBool(v != 0)
	default:
		return kudaFloat(float64(v), 32)
	}
}

func writeKudaDefaults(b *bytes.Buffer, name string, fields []kudaField) {
	fmt.Fprintf(b, "\nfunc Default%s(v: &mut %s) {\n", name, name)
	for _, f := range fields {
		if len(f.defaults) == 0 {
			f.emit(b, "$value = "+kudaLiteral(f.scalar, 0))
			continue
		}
		for i, v := range f.defaults {
			dst := "v." + f.name
			if f.count > 1 {
				dst += fmt.Sprintf("[%d]", i)
			}
			fmt.Fprintf(b, "    %s = %s\n", dst, kudaLiteral(f.scalar, v))
		}
	}
	b.WriteString("}\n")
}

// emit uses a loop for composite fields so code size is independent of the
// length of an array. $value is the scalar component at index i in such loops.
func (f kudaField) emit(b *bytes.Buffer, statement string) {
	if f.count == 1 {
		fmt.Fprintf(b, "    %s\n", strings.ReplaceAll(statement, "$value", "v."+f.name))
		return
	}
	fmt.Fprintf(b, "    for i in 0..%d {\n        %s\n    }\n", f.count, strings.ReplaceAll(statement, "$value", "v."+f.name+"[i]"))
}

func writeKudaValidate(b *bytes.Buffer, name string, fields []kudaField) {
	fmt.Fprintf(b, "\nfunc Validate%s(v: &%s) -> bool {\n", name, name)
	for _, f := range fields {
		if f.scalar == "f32" {
			f.emit(b, "if (math.f32_bits($value) & 0x7f800000) == 0x7f800000 { return false }")
		}
		if c := f.control; c.HasRange && f.scalar != "bool" {
			f.emit(b, fmt.Sprintf("if ($value as f64) < %s || ($value as f64) > %s { return false }", kudaFloat(c.Min, 64), kudaFloat(c.Max, 64)))
		}
	}
	b.WriteString("    return true\n}\n")
}

func writeKudaPack(b *bytes.Buffer, name string, fields []kudaField) {
	if len(fields) > 0 {
		fmt.Fprintf(b, `
func selenaPut%s(mut b: []mut u8, p: usize, w: u32) {
    b[p] = w as u8
    b[p+1] = (w >> 8) as u8
    b[p+2] = (w >> 16) as u8
    b[p+3] = (w >> 24) as u8
}
`, name)
	}
	fmt.Fprintf(b, "\n// Pack%s writes little-endian std140 bytes and leaves dst intact on failure.\n", name)
	fmt.Fprintf(b, "func Pack%s(v: &%s, mut dst: []mut u8) -> bool {\n", name, name)
	if len(fields) > 0 {
		fmt.Fprintf(b, "    if dst.len < %sByteSize || !Validate%s(v) { return false }\n", name, name)
		fmt.Fprintf(b, "    for i in 0..%sByteSize { dst[i] = 0 }\n", name)
	}
	for _, f := range fields {
		address := name + f.name + "Offset"
		switch {
		case f.field.Count > 1:
			address += fmt.Sprintf(" + (i / %d)*%d + (i %% %d)*4", f.width, f.field.Stride, f.width)
		case f.field.Type == "mat3":
			address += " + (i / 3)*16 + (i % 3)*4"
		case f.count > 1:
			address += " + i*4"
		}
		word := "math.f32_bits($value)"
		switch f.scalar {
		case "i32":
			word = "$value as u32"
		case "u32":
			word = "$value"
		case "bool":
			f.emit(b, fmt.Sprintf("if $value { selenaPut%s(dst, %s, 1) }", name, address))
			continue
		}
		f.emit(b, fmt.Sprintf("selenaPut%s(dst, %s, %s)", name, address, word))
	}
	b.WriteString("    return true\n}\n")
}
