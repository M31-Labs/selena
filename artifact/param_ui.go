package artifact

import (
	"fmt"
	"math"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ParamUIControl describes editor-facing controls for one Selena param.
type ParamUIControl struct {
	Material string   `json:"material,omitempty"`
	Name     string   `json:"name"`
	Type     string   `json:"type,omitempty"`
	Label    string   `json:"label,omitempty"`
	Group    string   `json:"group,omitempty"`
	Min      float64  `json:"min"`
	Max      float64  `json:"max"`
	HasRange bool     `json:"hasRange,omitempty"`
	Step     float64  `json:"step,omitempty"`
	HasStep  bool     `json:"hasStep,omitempty"`
	Color    bool     `json:"color,omitempty"`
	Presets  []string `json:"presets,omitempty"`
}

// ParamUIPreset is a named collection of param values. Multiple @preset
// annotations with the same name are combined into one Values map.
type ParamUIPreset struct {
	Name   string         `json:"name"`
	Values map[string]any `json:"values"`
}

// ParamUISchema is the UI metadata parsed from Selena param annotations.
type ParamUISchema struct {
	Controls []ParamUIControl `json:"controls"`
	Presets  []ParamUIPreset  `json:"presets"`
}

// AnnotatedPipelineManifest pairs a regular pipeline manifest with its optional
// parameter UI schema. The manifest's canonical format is left unchanged.
type AnnotatedPipelineManifest struct {
	Manifest PipelineManifest `json:"manifest"`
	ParamUI  ParamUISchema    `json:"paramUI"`
}

var (
	paramUIDeclaration = regexp.MustCompile(`^\s*param\s+([A-Za-z_][A-Za-z0-9_]*)\s*:\s*([A-Za-z_][A-Za-z0-9_]*)`)
	paramUIMaterial    = regexp.MustCompile(`^\s*material\s+([A-Za-z_][A-Za-z0-9_]*)\b`)
)

type paramUIAnnotation struct {
	name string
	args string
	has  bool
}

// ParseParamUIMetadata reads UI annotations from // comments immediately before
// param declarations and from trailing // comments on the declaration line.
// It only scans source text; it does not change or depend on Selena's grammar.
func ParseParamUIMetadata(source []byte) (ParamUISchema, error) {
	schema := ParamUISchema{Controls: make([]ParamUIControl, 0), Presets: make([]ParamUIPreset, 0)}
	presetIndex := make(map[string]int)
	var pending []string
	material := ""

	for lineNumber, rawLine := range strings.Split(string(source), "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		code, comment := splitParamUIComment(line)
		trimmed := strings.TrimSpace(code)

		if matches := paramUIMaterial.FindStringSubmatch(code); len(matches) == 2 {
			material = matches[1]
			pending = nil
		}

		if match := paramUIDeclaration.FindStringSubmatch(code); len(match) == 3 {
			control := ParamUIControl{Material: material, Name: match[1], Type: match[2]}
			annotations := append([]string(nil), pending...)
			if strings.Contains(comment, "@") {
				annotations = append(annotations, comment)
			}
			for _, annotationText := range annotations {
				annotationsFound, err := scanParamUIAnnotations(annotationText)
				if err != nil {
					return ParamUISchema{}, fmt.Errorf("param UI line %d: %w", lineNumber+1, err)
				}
				for _, annotation := range annotationsFound {
					if err := applyParamUIAnnotation(&control, annotation, &schema, presetIndex); err != nil {
						return ParamUISchema{}, fmt.Errorf("param UI line %d, param %q: %w", lineNumber+1, control.Name, err)
					}
				}
			}
			schema.Controls = append(schema.Controls, control)
			pending = nil
			continue
		}

		if strings.HasPrefix(strings.TrimSpace(line), "//") {
			commentLine := strings.TrimSpace(line)
			if strings.Contains(commentLine, "@") {
				pending = append(pending, strings.TrimPrefix(commentLine, "//"))
			}
			continue
		}
		if strings.TrimSpace(comment) != "" && strings.Contains(comment, "@") {
			// Inline annotations are only meaningful on param declaration lines.
			pending = nil
		}
		if trimmed == "" {
			pending = nil
			continue
		}
		pending = nil
	}
	return schema, nil
}

// AttachParamUIMetadata returns manifest with UI annotations parsed from source.
// Invalid annotations are ignored here; callers that need diagnostics should
// call ParseParamUIMetadata directly.
func AttachParamUIMetadata(manifest PipelineManifest, source []byte) AnnotatedPipelineManifest {
	schema, _ := ParseParamUIMetadata(source)
	return AnnotatedPipelineManifest{Manifest: manifest, ParamUI: schema}
}

// ExportPresetAsSelena writes a valid Selena comment carrying one @preset
// annotation. The annotation remains grammar-neutral and can be pasted before a
// param declaration (or into a document's leading comments).
func ExportPresetAsSelena(materialName string, values map[string]any) string {
	keys := sortedParamUIKeys(values)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+formatSelenaPresetValue(values[key]))
	}
	args := strconv.Quote(materialName)
	if len(parts) > 0 {
		args += ", " + strings.Join(parts, ", ")
	}
	return "// @preset(" + args + ")\n"
}

// ExportPresetAsGo writes a Go map declaration with deterministic value order.
func ExportPresetAsGo(materialName string, values map[string]any) string {
	name := goIdentifier(materialName) + "Preset"
	keys := sortedParamUIKeys(values)
	var out strings.Builder
	fmt.Fprintf(&out, "var %s = map[string]any{\n", name)
	for _, key := range keys {
		fmt.Fprintf(&out, "\t%s: %s,\n", strconv.Quote(key), formatGoPresetValue(values[key]))
	}
	out.WriteString("}\n")
	return out.String()
}

func splitParamUIComment(line string) (code, comment string) {
	index := strings.Index(line, "//")
	if index < 0 {
		return line, ""
	}
	return line[:index], line[index+2:]
}

func scanParamUIAnnotations(text string) ([]paramUIAnnotation, error) {
	var found []paramUIAnnotation
	for i := 0; i < len(text); {
		if text[i] != '@' {
			i++
			continue
		}
		start := i
		i++
		nameStart := i
		for i < len(text) && (text[i] == '_' || text[i] >= 'a' && text[i] <= 'z' || text[i] >= 'A' && text[i] <= 'Z' || text[i] >= '0' && text[i] <= '9') {
			i++
		}
		if nameStart == i {
			continue
		}
		name := text[nameStart:i]
		for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
			i++
		}
		annotation := paramUIAnnotation{name: name}
		if i < len(text) && text[i] == '(' {
			annotation.has = true
			argStart := i + 1
			depth := 1
			quote := byte(0)
			escaped := false
			i++
			for i < len(text) && depth > 0 {
				c := text[i]
				if quote != 0 {
					if escaped {
						escaped = false
					} else if c == '\\' {
						escaped = true
					} else if c == quote {
						quote = 0
					}
				} else {
					switch c {
					case '"', '\'':
						quote = c
					case '(':
						depth++
					case ')':
						depth--
					}
				}
				if depth > 0 {
					i++
				}
			}
			if depth != 0 {
				return nil, fmt.Errorf("unterminated @%s annotation at byte %d", name, start)
			}
			annotation.args = text[argStart:i]
			i++ // consume the closing parenthesis
		}
		found = append(found, annotation)
	}
	return found, nil
}

func applyParamUIAnnotation(control *ParamUIControl, annotation paramUIAnnotation, schema *ParamUISchema, presetIndex map[string]int) error {
	args, err := splitParamUIArgs(annotation.args)
	if err != nil {
		return fmt.Errorf("@%s: %w", annotation.name, err)
	}
	switch annotation.name {
	case "range":
		if !annotation.has || len(args) != 2 {
			return fmt.Errorf("@range requires two numeric arguments")
		}
		min, err := strconv.ParseFloat(args[0], 64)
		if err != nil || math.IsNaN(min) || math.IsInf(min, 0) {
			return fmt.Errorf("@range minimum %q is not a finite number", args[0])
		}
		max, err := strconv.ParseFloat(args[1], 64)
		if err != nil || math.IsNaN(max) || math.IsInf(max, 0) {
			return fmt.Errorf("@range maximum %q is not a finite number", args[1])
		}
		if min > max {
			return fmt.Errorf("@range minimum %g is greater than maximum %g", min, max)
		}
		control.Min, control.Max, control.HasRange = min, max, true
	case "step":
		if !annotation.has || len(args) != 1 {
			return fmt.Errorf("@step requires one numeric argument")
		}
		step, err := strconv.ParseFloat(args[0], 64)
		if err != nil || math.IsNaN(step) || math.IsInf(step, 0) || step <= 0 {
			return fmt.Errorf("@step value %q must be a finite positive number", args[0])
		}
		control.Step, control.HasStep = step, true
	case "color":
		if annotation.has && len(args) != 0 {
			return fmt.Errorf("@color does not take arguments")
		}
		control.Color = true
	case "group", "label":
		if !annotation.has || len(args) != 1 {
			return fmt.Errorf("@%s requires one quoted string argument", annotation.name)
		}
		value, err := parseParamUIString(args[0])
		if err != nil {
			return fmt.Errorf("@%s: %w", annotation.name, err)
		}
		if annotation.name == "group" {
			control.Group = value
		} else {
			control.Label = value
		}
	case "preset":
		if !annotation.has || len(args) == 0 {
			return fmt.Errorf("@preset requires a quoted name")
		}
		name, err := parseParamUIString(args[0])
		if err != nil {
			return fmt.Errorf("@preset: %w", err)
		}
		index, exists := presetIndex[name]
		if !exists {
			index = len(schema.Presets)
			presetIndex[name] = index
			schema.Presets = append(schema.Presets, ParamUIPreset{Name: name, Values: make(map[string]any)})
		}
		preset := &schema.Presets[index]
		for _, entry := range args[1:] {
			key, rawValue, ok := splitParamUIAssignment(entry)
			if !ok || !validParamUIIdentifier(key) {
				return fmt.Errorf("@preset argument %q must be key=value", entry)
			}
			value, err := parseParamUIPresetValue(rawValue)
			if err != nil {
				return fmt.Errorf("@preset value for %q: %w", key, err)
			}
			preset.Values[key] = value
		}
		if !containsParamUIString(control.Presets, name) {
			control.Presets = append(control.Presets, name)
		}
	}
	return nil
}

func splitParamUIArgs(text string) ([]string, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	var args []string
	start := 0
	quote := byte(0)
	escaped := false
	depth := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if quote != 0 {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
			if depth < 0 {
				return nil, fmt.Errorf("unexpected closing delimiter")
			}
		case ',':
			if depth == 0 {
				args = append(args, strings.TrimSpace(text[start:i]))
				start = i + 1
			}
		}
	}
	if quote != 0 || depth != 0 {
		return nil, fmt.Errorf("unbalanced argument list")
	}
	args = append(args, strings.TrimSpace(text[start:]))
	for _, arg := range args {
		if arg == "" {
			return nil, fmt.Errorf("empty argument")
		}
	}
	return args, nil
}

func parseParamUIString(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 || raw[0] != '"' {
		return "", fmt.Errorf("expected a double-quoted string, got %q", raw)
	}
	value, err := strconv.Unquote(raw)
	if err != nil {
		return "", fmt.Errorf("invalid quoted string %q: %w", raw, err)
	}
	return value, nil
}

func parseParamUIPresetValue(raw string) (any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("empty value")
	}
	if raw[0] == '"' {
		return parseParamUIString(raw)
	}
	if raw == "true" {
		return true, nil
	}
	if raw == "false" {
		return false, nil
	}
	if value, err := strconv.ParseInt(raw, 0, 64); err == nil {
		return value, nil
	}
	if value, err := strconv.ParseFloat(raw, 64); err == nil && !math.IsNaN(value) && !math.IsInf(value, 0) {
		return value, nil
	}
	// Selena expressions (for example rgb(...)) are retained verbatim so an
	// exported preset can be copied back into Selena source.
	return raw, nil
}

func splitParamUIAssignment(text string) (key, value string, ok bool) {
	quote := byte(0)
	escaped := false
	depth := 0
	for i := 0; i < len(text); i++ {
		c := text[i]
		if quote != 0 {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case '=':
			if depth == 0 {
				return strings.TrimSpace(text[:i]), strings.TrimSpace(text[i+1:]), true
			}
		}
	}
	return "", "", false
}

func validParamUIIdentifier(value string) bool {
	if value == "" || !(value[0] == '_' || value[0] >= 'a' && value[0] <= 'z' || value[0] >= 'A' && value[0] <= 'Z') {
		return false
	}
	for i := 1; i < len(value); i++ {
		c := value[i]
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

func containsParamUIString(values []string, value string) bool {
	for _, existing := range values {
		if existing == value {
			return true
		}
	}
	return false
}

func sortedParamUIKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func formatSelenaPresetValue(value any) string {
	switch value := value.(type) {
	case nil:
		return "null"
	case string:
		trimmed := strings.TrimSpace(value)
		if isSelenaExpression(trimmed) {
			return trimmed
		}
		return strconv.Quote(value)
	case bool:
		return strconv.FormatBool(value)
	case int:
		return strconv.Itoa(value)
	case int8, int16, int32, int64:
		return fmt.Sprint(value)
	case uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(value)
	case float32:
		return strconv.FormatFloat(float64(value), 'g', -1, 32)
	case float64:
		return strconv.FormatFloat(value, 'g', -1, 64)
	default:
		return fmt.Sprint(value)
	}
}

func isSelenaExpression(value string) bool {
	if value == "" {
		return false
	}
	if strings.ContainsAny(value, "()") {
		return true
	}
	return value == "true" || value == "false" || value == "null" || value[0] == '-' || value[0] >= '0' && value[0] <= '9'
}

func formatGoPresetValue(value any) string {
	switch value := value.(type) {
	case nil:
		return "nil"
	case string:
		return strconv.Quote(value)
	case bool:
		return strconv.FormatBool(value)
	case int:
		return strconv.Itoa(value)
	case int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(value)
	case float32:
		return formatGoFloat(float64(value), 32)
	case float64:
		return formatGoFloat(value, 64)
	}

	rv := reflect.ValueOf(value)
	if !rv.IsValid() {
		return "nil"
	}
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		values := make([]string, rv.Len())
		for i := range values {
			values[i] = formatGoPresetValue(rv.Index(i).Interface())
		}
		return "[]any{" + strings.Join(values, ", ") + "}"
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return strconv.Quote(fmt.Sprint(value))
		}
		keys := make([]string, 0, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			keys = append(keys, iter.Key().String())
		}
		sort.Strings(keys)
		entries := make([]string, 0, len(keys))
		for _, key := range keys {
			entries = append(entries, strconv.Quote(key)+": "+formatGoPresetValue(rv.MapIndex(reflect.ValueOf(key).Convert(rv.Type().Key())).Interface()))
		}
		return "map[string]any{" + strings.Join(entries, ", ") + "}"
	default:
		return strconv.Quote(fmt.Sprint(value))
	}
}

func formatGoFloat(value float64, bitSize int) string {
	formatted := strconv.FormatFloat(value, 'g', -1, bitSize)
	if !strings.ContainsAny(formatted, ".eE") {
		formatted += ".0"
	}
	return formatted
}

func goIdentifier(value string) string {
	var out strings.Builder
	for i, r := range value {
		valid := r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9'
		if valid {
			out.WriteRune(r)
		} else if i == 0 && r >= '0' && r <= '9' {
			out.WriteByte('_')
			out.WriteRune(r)
		} else {
			out.WriteByte('_')
		}
	}
	if out.Len() == 0 {
		return "Material"
	}
	return out.String()
}
