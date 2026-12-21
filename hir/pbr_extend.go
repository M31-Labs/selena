package hir

import (
	"fmt"
	"strings"
)

// PBRModifierField names one optional Surface override. Expr is an ordinary
// Selena expression evaluated in the generated surface hook. Supported names
// are albedo, roughness, metallic, normal, emissive, clearcoat, transmission,
// dispersion, iridescence, sheen, and displace.
type PBRModifierField struct {
	Name string
	Expr string
}

// PBRModifierSpec describes a surface material by its non-default PBR values.
// Fields and Overrides are equivalent; Fields is retained as a concise alias
// for callers that model overrides as a collection. Supplying the same field
// in both is an error. DisplaceExpr is a convenience for the displace override.
type PBRModifierSpec struct {
	Name         string
	Fields       []PBRModifierField
	Overrides    []PBRModifierField
	Params       []Param
	Context      []ContextField
	DisplaceExpr string
}

func isPBRIdentStart(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || b == '_'
}

func isPBRIdentPart(b byte) bool {
	return isPBRIdentStart(b) || (b >= '0' && b <= '9')
}

func isPBRModifierIdent(s string) bool {
	if s == "" || !isPBRIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isPBRIdentPart(s[i]) {
			return false
		}
	}
	return true
}

func extractPBRModifierIdents(expr string) []string {
	var ids []string
	for i := 0; i < len(expr); {
		if !isPBRIdentStart(expr[i]) {
			i++
			continue
		}
		j := i + 1
		for j < len(expr) && isPBRIdentPart(expr[j]) {
			j++
		}
		ids = append(ids, expr[i:j])
		i = j
	}
	return ids
}

var pbrModifierSetters = map[string]string{
	"albedo":       "withBaseColor",
	"roughness":    "withRoughness",
	"metallic":     "withMetallic",
	"normal":       "withNormal",
	"emissive":     "withEmissive",
	"clearcoat":    "withClearcoat",
	"transmission": "withTransmission",
	"dispersion":   "withDispersion",
	"iridescence":  "withIridescence",
	"sheen":        "withSheen",
}

// BuildPBRModifierSource creates a standalone KindSurface Selena material.
// Expressions are intentionally source strings so callers can reuse the
// language's full expression syntax without constructing HIR expression trees.
func BuildPBRModifierSource(spec PBRModifierSpec) (string, error) {
	name := spec.Name
	if name == "" {
		name = "PBRModifier"
	}
	if !isPBRModifierIdent(name) {
		return "", fmt.Errorf("PBR modifier name %q is not a Selena identifier", name)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "material %s kind surface {\n", name)
	for _, p := range spec.Params {
		if !isPBRModifierIdent(p.Name) || p.Type == "" {
			return "", fmt.Errorf("invalid PBR modifier param %q", p.Name)
		}
		fmt.Fprintf(&b, "    param %s : %s\n", p.Name, p.Type)
	}
	if len(spec.Context) != 0 {
		b.WriteString("    context {\n")
		for _, c := range spec.Context {
			if !isPBRModifierIdent(c.Name) || c.Type == "" {
				return "", fmt.Errorf("invalid PBR modifier context field %q", c.Name)
			}
			fmt.Fprintf(&b, "        %s : %s\n", c.Name, c.Type)
		}
		b.WriteString("    }\n")
	}
	b.WriteString("    surface(geo) -> Surface {\n")
	b.WriteString("        var surface = pbr(vec3f(1.0, 1.0, 1.0), 0.5, 0.0)\n")

	fields := append(append([]PBRModifierField(nil), spec.Fields...), spec.Overrides...)
	if spec.DisplaceExpr != "" {
		fields = append(fields, PBRModifierField{Name: "displace", Expr: spec.DisplaceExpr})
	}
	seen := make(map[string]bool, len(fields))
	displace := ""
	for _, field := range fields {
		if field.Expr == "" {
			return "", fmt.Errorf("PBR modifier override %q has an empty expression", field.Name)
		}
		if seen[field.Name] {
			return "", fmt.Errorf("duplicate PBR modifier override %q", field.Name)
		}
		seen[field.Name] = true
		if field.Name == "displace" {
			displace = field.Expr
			continue
		}
		setter, ok := pbrModifierSetters[field.Name]
		if !ok {
			return "", fmt.Errorf("unknown PBR modifier override %q", field.Name)
		}
		switch field.Name {
		case "clearcoat":
			fmt.Fprintf(&b, "        surface = %s(surface, %s, 0.03)\n", setter, field.Expr)
		case "iridescence":
			fmt.Fprintf(&b, "        surface = %s(surface, %s, 1.3, 400.0)\n", setter, field.Expr)
		default:
			fmt.Fprintf(&b, "        surface = %s(surface, %s)\n", setter, field.Expr)
		}
	}
	b.WriteString("        return surface\n    }\n")
	if displace != "" {
		fmt.Fprintf(&b, "    vertex(geo) -> Displace {\n        return displace(geo.position + (%s), geo.normal)\n    }\n", displace)
	}
	b.WriteString("}\n")
	return b.String(), nil
}

// PBRModifierMotionVectorsRequired reports whether a displacement expression
// depends on time or a material uniform. It deliberately recognizes identifiers
// in expressions rather than searching substrings (for example, `timer` does
// not count as `time`).
func PBRModifierMotionVectorsRequired(expr string, params []Param, context []ContextField) bool {
	if expr == "" {
		return false
	}
	ids := extractPBRModifierIdents(expr)
	uniforms := map[string]bool{"time": true}
	for _, p := range params {
		uniforms[p.Name] = true
	}
	for _, c := range context {
		uniforms[c.Name] = true
	}
	for _, id := range ids {
		if uniforms[id] {
			return true
		}
	}
	return false
}
