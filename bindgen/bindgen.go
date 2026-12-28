// Package bindgen generates strongly typed Go and Kuda uniform bindings for Selena materials.
package bindgen

import (
	"bytes"
	"fmt"
	"go/format"
	"go/token"
	"strconv"
	"strings"
	"unicode"

	"m31labs.dev/selena/artifact"
	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/lower"
	"m31labs.dev/selena/parse"
)

// Options controls the names used in generated source. Empty values select
// package "material", a type derived from the material name, and the last
// material in the source file, respectively.
type Options struct {
	PackageName  string
	TypeName     string
	MaterialName string
}

// GeneratedFile contains source code and a summary of its uniform layout.
type GeneratedFile struct {
	Code       []byte
	StructName string
	ByteSize   int
	FloatCount int
	FieldCount int
}

type generatedField struct {
	layout     bindings.Field
	goName     string
	goType     string
	components int
	defaults   []float32
	hasRange   bool
	rangeMin   float64
	rangeMax   float64
}

// Generate parses and lowers src, then emits a typed binding for the selected
// material. Uniform offsets and block size come directly from lower's binding
// layout, including implicit and context uniforms that precede or follow author
// parameters.
func Generate(src []byte, opts Options) (GeneratedFile, error) {
	program, err := parse.Program(src)
	if err != nil {
		return GeneratedFile{}, err
	}
	return generateProgram(src, program, opts)
}

// GenerateFromModule generates bindings from an already parsed HIR program.
// Source-comment metadata such as @range and @preset is only available through
// Generate, which receives the original source bytes.
func GenerateFromModule(program hir.Program, opts Options) (GeneratedFile, error) {
	return generateProgram(nil, program, opts)
}

func materialIndex(program hir.Program, name string) (int, error) {
	if len(program.Materials) == 0 {
		return 0, fmt.Errorf("source contains no materials")
	}
	if name == "" {
		return len(program.Materials) - 1, nil
	}
	for i := range program.Materials {
		if program.Materials[i].Name == name {
			return i, nil
		}
	}
	return 0, fmt.Errorf("unknown material %q", name)
}

func generateProgram(src []byte, program hir.Program, opts Options) (GeneratedFile, error) {
	idx, err := materialIndex(program, opts.MaterialName)
	if err != nil {
		return GeneratedFile{}, err
	}
	material := &program.Materials[idx]
	_, layout, err := lower.LowerWith(*material, program.Funcs)
	if err != nil {
		return GeneratedFile{}, err
	}
	return generateLayout(src, material.Name, layout, opts)
}

func generateLayout(src []byte, materialName string, layout bindings.Layout, opts Options) (GeneratedFile, error) {
	packageName := opts.PackageName
	if packageName == "" {
		packageName = "material"
	}
	if !validGoIdent(packageName) {
		return GeneratedFile{}, fmt.Errorf("invalid Go package name %q", packageName)
	}
	typeName := opts.TypeName
	if typeName == "" {
		typeName = exportedIdent(materialName)
	}
	if !validGoIdent(typeName) {
		return GeneratedFile{}, fmt.Errorf("invalid Go type name %q", typeName)
	}

	defaults := make(map[string][]float32, len(layout.UniformBlock.Defaults))
	for _, value := range layout.UniformBlock.Defaults {
		defaults[value.Name] = value.Values
	}
	metadata, err := artifact.ParseParamUIMetadata(src)
	if err != nil {
		return GeneratedFile{}, err
	}
	ranges := make(map[string]artifact.ParamUIControl)
	for _, control := range metadata.Controls {
		if control.Material == materialName && control.HasRange {
			ranges[control.Name] = control
		}
	}

	fields := make([]generatedField, 0, len(layout.UniformBlock.Fields))
	usedNames := make(map[string]string, len(layout.UniformBlock.Fields))
	for _, field := range layout.UniformBlock.Fields {
		goName := exportedIdent(field.Name)
		if goName == "" {
			return GeneratedFile{}, fmt.Errorf("uniform %q cannot be represented as a Go field", field.Name)
		}
		if previous, exists := usedNames[goName]; exists {
			return GeneratedFile{}, fmt.Errorf("uniforms %q and %q both map to Go field %s", previous, field.Name, goName)
		}
		usedNames[goName] = field.Name
		if isGeneratedMethod(goName) {
			return GeneratedFile{}, fmt.Errorf("uniform %q conflicts with generated method %s", field.Name, goName)
		}
		components, ok := uniformComponents(field.Type)
		if !ok {
			return GeneratedFile{}, fmt.Errorf("uniform %q has unsupported binding type %q", field.Name, field.Type)
		}
		count := field.Count
		if count <= 1 {
			count = 1
		}
		if field.Count > 1 && (field.Type == "mat3" || field.Type == "mat4") {
			return GeneratedFile{}, fmt.Errorf("uniform %q: arrays of %s are not supported by Selena's uniform layout", field.Name, field.Type)
		}
		goType := "float32"
		if count*components > 1 {
			goType = fmt.Sprintf("[%d]float32", count*components)
		}
		entry := generatedField{
			layout:     field,
			goName:     goName,
			goType:     goType,
			components: components,
			defaults:   defaults[field.Name],
		}
		if control, exists := ranges[field.Name]; exists {
			entry.hasRange = true
			entry.rangeMin = control.Min
			entry.rangeMax = control.Max
		}
		if len(entry.defaults) != 0 && len(entry.defaults) != count*components {
			return GeneratedFile{}, fmt.Errorf("uniform %q default has %d components, want %d", field.Name, len(entry.defaults), count*components)
		}
		fields = append(fields, entry)
	}

	var source bytes.Buffer
	fmt.Fprintf(&source, "package %s\n\n", packageName)
	source.WriteString("import (\n\t\"encoding/binary\"\n\t\"fmt\"\n\t\"math\"\n)\n\n")
	writePresetComments(&source, metadata, materialName)
	fmt.Fprintf(&source, "// %s holds the uniforms for Selena material %q.\ntype %s struct {\n", typeName, materialName, typeName)
	for _, field := range fields {
		fmt.Fprintf(&source, "\t%s %s\n", field.goName, field.goType)
	}
	source.WriteString("}\n\n")

	fmt.Fprintf(&source, "// Default%s returns the declared uniform defaults (zero for unspecified fields).\nfunc Default%s() %s {\n\treturn %s{\n", typeName, typeName, typeName, typeName)
	for _, field := range fields {
		if len(field.defaults) == 0 {
			continue
		}
		fmt.Fprintf(&source, "\t\t%s: %s,\n", field.goName, defaultLiteral(field, field.defaults))
	}
	source.WriteString("\t}\n}\n\n")

	fmt.Fprintf(&source, "// ByteSize reports the std140 uniform block size in bytes.\nfunc (%s) ByteSize() int { return %d }\n\n", typeName, layout.UniformBlock.Size)
	fmt.Fprintf(&source, "// FloatCount reports the number of float32 words in the uniform block.\nfunc (%s) FloatCount() int { return %d }\n\n", typeName, layout.UniformBlock.Size/4)
	writeValidate(&source, typeName, fields)
	writePackInto(&source, typeName, fields, layout.UniformBlock.Size/4)
	writePackBytesInto(&source, typeName, fields, layout.UniformBlock.Size)

	code, err := format.Source(source.Bytes())
	if err != nil {
		return GeneratedFile{}, fmt.Errorf("format generated Go source: %w", err)
	}
	return GeneratedFile{
		Code:       code,
		StructName: typeName,
		ByteSize:   layout.UniformBlock.Size,
		FloatCount: layout.UniformBlock.Size / 4,
		FieldCount: len(fields),
	}, nil
}

func uniformComponents(typ string) (int, bool) {
	switch typ {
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

func defaultLiteral(field generatedField, values []float32) string {
	if field.components == 1 && field.layout.Count <= 1 {
		return floatLiteral(values[0])
	}
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = floatLiteral(value)
	}
	return field.goType + "{" + strings.Join(parts, ", ") + "}"
}

func floatLiteral(value float32) string {
	return strconv.FormatFloat(float64(value), 'g', -1, 32)
}

func writeValidate(source *bytes.Buffer, typeName string, fields []generatedField) {
	fmt.Fprintf(source, "// Validate rejects non-finite values and values outside declared @range bounds.\nfunc (v %s) Validate() error {\n", typeName)
	for _, field := range fields {
		count := field.layout.Count
		if count <= 1 {
			count = 1
		}
		for i := 0; i < count*field.components; i++ {
			value := field.goName
			if field.components*count > 1 {
				value = fmt.Sprintf("%s[%d]", field.goName, i)
			}
			if field.layout.Type == "float" {
				fmt.Fprintf(source, "\tif math.IsNaN(float64(v.%s)) || math.IsInf(float64(v.%s), 0) { return fmt.Errorf(%s) }\n", value, value, strconv.Quote("uniform "+field.layout.Name+" must be finite"))
			} else {
				fmt.Fprintf(source, "\tif math.IsNaN(float64(v.%s)) || math.IsInf(float64(v.%s), 0) { return fmt.Errorf(%s, %d) }\n", value, value, strconv.Quote("uniform "+field.layout.Name+" component %d must be finite"), i)
			}
			if field.hasRange {
				minText := strconv.FormatFloat(field.rangeMin, 'g', -1, 64)
				maxText := strconv.FormatFloat(field.rangeMax, 'g', -1, 64)
				if field.layout.Type == "float" {
					fmt.Fprintf(source, "\tif float64(v.%s) < %s || float64(v.%s) > %s { return fmt.Errorf(%s) }\n", value, minText, value, maxText, strconv.Quote("uniform "+field.layout.Name+" is outside its @range bounds"))
				} else {
					fmt.Fprintf(source, "\tif float64(v.%s) < %s || float64(v.%s) > %s { return fmt.Errorf(%s, %d) }\n", value, minText, value, maxText, strconv.Quote("uniform "+field.layout.Name+" component %d is outside its @range bounds"), i)
				}
			}
		}
	}
	source.WriteString("\treturn nil\n}\n\n")
}

func writePackInto(source *bytes.Buffer, typeName string, fields []generatedField, floatCount int) {
	fmt.Fprintf(source, "// PackInto writes the std140 block into dst, which must contain at least FloatCount words.\nfunc (v %s) PackInto(dst []float32) error {\n", typeName)
	fmt.Fprintf(source, "\tif len(dst) < %d { return fmt.Errorf(%s, len(dst), %d) }\n", floatCount, strconv.Quote("uniform destination has %d float32 words; need at least %d"), floatCount)
	source.WriteString("\tif err := v.Validate(); err != nil { return err }\n")
	fmt.Fprintf(source, "\tfor i := 0; i < %d; i++ { dst[i] = 0 }\n", floatCount)
	for _, field := range fields {
		base := field.layout.Offset / 4
		count := field.layout.Count
		if count > 1 {
			fmt.Fprintf(source, "\tfor elem := 0; elem < %d; elem++ {\n", count)
			fmt.Fprintf(source, "\t\tfor component := 0; component < %d; component++ { dst[%d + elem*%d + component] = v.%s[elem*%d + component] }\n", field.components, base, field.layout.Stride/4, field.goName, field.components)
			source.WriteString("\t}\n")
			continue
		}
		if field.layout.Type == "mat3" {
			fmt.Fprintf(source, "\tfor column := 0; column < 3; column++ { for row := 0; row < 3; row++ { dst[%d + column*4 + row] = v.%s[column*3 + row] } }\n", base, field.goName)
			continue
		}
		for component := 0; component < field.components; component++ {
			value := fmt.Sprintf("v.%s", field.goName)
			if field.components > 1 {
				value += fmt.Sprintf("[%d]", component)
			}
			fmt.Fprintf(source, "\tdst[%d] = %s\n", base+component, value)
		}
	}
	source.WriteString("\treturn nil\n}\n\n")
}

func writePackBytesInto(source *bytes.Buffer, typeName string, fields []generatedField, byteSize int) {
	fmt.Fprintf(source, "// PackBytesInto writes the std140 block in little-endian float32 form.\nfunc (v %s) PackBytesInto(dst []byte) error {\n", typeName)
	fmt.Fprintf(source, "\tif len(dst) < %d { return fmt.Errorf(%s, len(dst), %d) }\n", byteSize, strconv.Quote("uniform destination has %d bytes; need at least %d"), byteSize)
	source.WriteString("\tif err := v.Validate(); err != nil { return err }\n")
	fmt.Fprintf(source, "\tfor i := 0; i < %d; i++ { dst[i] = 0 }\n", byteSize)
	for _, field := range fields {
		base := field.layout.Offset
		count := field.layout.Count
		if count > 1 {
			fmt.Fprintf(source, "\tfor elem := 0; elem < %d; elem++ {\n", count)
			fmt.Fprintf(source, "\t\tfor component := 0; component < %d; component++ { binary.LittleEndian.PutUint32(dst[%d + elem*%d + component*4:], math.Float32bits(v.%s[elem*%d + component])) }\n", field.components, base, field.layout.Stride, field.goName, field.components)
			source.WriteString("\t}\n")
			continue
		}
		if field.layout.Type == "mat3" {
			fmt.Fprintf(source, "\tfor column := 0; column < 3; column++ { for row := 0; row < 3; row++ { binary.LittleEndian.PutUint32(dst[%d + column*16 + row*4:], math.Float32bits(v.%s[column*3 + row])) } }\n", base, field.goName)
			continue
		}
		for component := 0; component < field.components; component++ {
			value := fmt.Sprintf("v.%s", field.goName)
			if field.components > 1 {
				value += fmt.Sprintf("[%d]", component)
			}
			fmt.Fprintf(source, "\tbinary.LittleEndian.PutUint32(dst[%d:], math.Float32bits(%s))\n", base+component*4, value)
		}
	}
	source.WriteString("\treturn nil\n}\n")
}

func writePresetComments(source *bytes.Buffer, schema artifact.ParamUISchema, materialName string) {
	wanted := make(map[string]bool)
	for _, control := range schema.Controls {
		if control.Material != materialName {
			continue
		}
		for _, name := range control.Presets {
			wanted[name] = true
		}
	}
	for _, preset := range schema.Presets {
		if !wanted[preset.Name] {
			continue
		}
		keys := make([]string, 0, len(preset.Values))
		for key := range preset.Values {
			keys = append(keys, key)
		}
		// Insertion sort keeps generated comments deterministic without adding
		// another package dependency to generated code.
		for i := 1; i < len(keys); i++ {
			for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
				keys[j], keys[j-1] = keys[j-1], keys[j]
			}
		}
		var values []string
		for _, key := range keys {
			values = append(values, key+"="+presetCommentValue(preset.Values[key]))
		}
		fmt.Fprintf(source, "// Selena @preset(%s", strconv.Quote(preset.Name))
		if len(values) > 0 {
			fmt.Fprintf(source, ", %s", strings.Join(values, ", "))
		}
		source.WriteString(")\n")
	}
	if len(wanted) > 0 {
		source.WriteByte('\n')
	}
}

func presetCommentValue(value any) string {
	switch v := value.(type) {
	case string:
		return strconv.Quote(v)
	case bool:
		return strconv.FormatBool(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64)
	default:
		return strconv.Quote(fmt.Sprint(v))
	}
}

func validGoIdent(value string) bool {
	return token.IsIdentifier(value) && !token.Lookup(value).IsKeyword()
}

func isGeneratedMethod(name string) bool {
	switch name {
	case "ByteSize", "FloatCount", "Validate", "PackInto", "PackBytesInto":
		return true
	default:
		return false
	}
}

func exportedIdent(value string) string {
	var result strings.Builder
	upper := true
	for _, r := range value {
		if r == '_' || r == '-' || unicode.IsSpace(r) {
			upper = true
			continue
		}
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			upper = true
			continue
		}
		if upper {
			r = unicode.ToUpper(r)
			upper = false
		}
		result.WriteRune(r)
	}
	name := result.String()
	if name == "" {
		return ""
	}
	first := rune(0)
	for _, r := range name {
		first = r
		break
	}
	if unicode.IsDigit(first) || (!unicode.IsLetter(first) && first != '_') {
		name = "N" + name
	}
	return name
}
