package internal

import (
	"fmt"
	"strings"

	"m31labs.dev/selena/ir"
)

// WriteFragmentResult declares the result record and its constructor. Keeping
// the constructor as an ordinary IR call lets every existing expression walker
// see texture reads, derivatives, and geometry inside all output values.
func WriteFragmentResult(b *strings.Builder, m ir.Module, r Resolver, backend string) {
	b.WriteString("struct SelenaFragment {\n")
	var params, values []string
	for i, o := range m.FragmentOutputs {
		typ := r.TypeName(o.Type)
		v := fmt.Sprintf("value%d", i)
		values = append(values, v)
		switch backend {
		case "wgsl":
			attr := fmt.Sprintf("@location(%d)", o.Location)
			if o.Depth {
				attr = "@builtin(frag_depth)"
			}
			fmt.Fprintf(b, "  %s %s : %s,\n", attr, o.Name, typ)
			params = append(params, v+" : "+typ)
		case "metal":
			attr := fmt.Sprintf("color(%d)", o.Location)
			if o.Depth {
				attr = "depth(any)"
			}
			fmt.Fprintf(b, "  %s %s [[%s]];\n", typ, o.Name, attr)
			params = append(params, typ+" "+v)
		default:
			fmt.Fprintf(b, "  %s %s;\n", typ, o.Name)
			params = append(params, typ+" "+v)
		}
	}
	b.WriteString("};\n\n")
	args := strings.Join(values, ", ")
	if backend == "wgsl" {
		fmt.Fprintf(b, "fn selenaFragmentResult(%s) -> SelenaFragment {\n  return SelenaFragment(%s);\n}\n\n", strings.Join(params, ", "), args)
	} else if backend == "metal" {
		fmt.Fprintf(b, "SelenaFragment selenaFragmentResult(%s) {\n  return SelenaFragment{%s};\n}\n\n", strings.Join(params, ", "), args)
	} else {
		fmt.Fprintf(b, "SelenaFragment selenaFragmentResult(%s) {\n  return SelenaFragment(%s);\n}\n\n", strings.Join(params, ", "), args)
	}
}

// WriteGLFragment uses a record-returning helper so nested early returns write
// all attachments and depth together. A discard in the helper discards the
// invocation before main can store any result.
func WriteGLFragment(b *strings.Builder, m ir.Module, r Resolver, es300 bool) {
	r.ReturnFn = nil
	if es300 {
		for _, o := range m.FragmentOutputs {
			if !o.Depth {
				fmt.Fprintf(b, "layout(location = %d) out %s selenaTarget%d;\n", o.Location, r.TypeName(o.Type), o.Location)
			}
		}
	}
	b.WriteString("\n")
	WriteFragmentResult(b, m, r, "glsl")
	b.WriteString("SelenaFragment selenaFragmentBody() {\n")
	EmitStmtList(b, m.Fragment.Body, r, "  ", false)
	fmt.Fprintf(b, "  return %s;\n}\n\n", ir.Print(m.Fragment.Output, r))
	b.WriteString("void main() {\n  SelenaFragment selenaFragmentValue = selenaFragmentBody();\n")
	for _, o := range m.FragmentOutputs {
		value := "selenaFragmentValue." + o.Name
		if o.Depth {
			name := "gl_FragDepthEXT"
			if es300 {
				name = "gl_FragDepth"
			}
			fmt.Fprintf(b, "  %s = %s;\n", name, value)
		} else if es300 {
			fmt.Fprintf(b, "  selenaTarget%d = %s;\n", o.Location, value)
		} else {
			// ES 1.00 exposes only vec4 gl_FragData. Extra components are
			// ignored by the host's scalar/vector attachment format.
			switch o.Type {
			case ir.Float:
				value = "vec4(" + value + ", 0.0, 0.0, 1.0)"
			case ir.Vec2:
				value = "vec4(" + value + ", 0.0, 1.0)"
			case ir.Vec3:
				value = "vec4(" + value + ", 1.0)"
			}
			fmt.Fprintf(b, "  gl_FragData[%d] = %s;\n", o.Location, value)
		}
	}
	b.WriteString("}\n")
}

// WriteGLFragmentOutputExtensions must precede precision and declarations.
func WriteGLFragmentOutputExtensions(b *strings.Builder, m ir.Module) {
	if m.FragmentColorCount() > 0 {
		b.WriteString("#extension GL_EXT_draw_buffers : require\n")
	}
	if m.WritesFragmentDepth() {
		b.WriteString("#extension GL_EXT_frag_depth : require\n")
	}
}
