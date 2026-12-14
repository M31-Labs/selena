package lower

import (
	"fmt"

	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
)

type constValue struct {
	typ  ir.Type
	n    uint8
	data [16]float32
}

func (c constValue) slice() []float32 {
	out := make([]float32, c.n)
	copy(out, c.data[:c.n])
	return out
}

func constDefault(e hir.Expr, want hir.Type) ([]float32, error) {
	v, err := constExpr(e)
	if err != nil {
		return nil, err
	}
	wantIR, ok := hirToIRType(want)
	if !ok {
		return nil, fmt.Errorf("unsupported default type %q", want)
	}
	if v.typ != wantIR {
		return nil, fmt.Errorf("got %s, want %s", v.typ, wantIR)
	}
	return v.slice(), nil
}

// sunDefault evaluates a constant Sun-record default of the form
// sun(dir, ambient), where dir is a constant vec3 and ambient a constant float.
// It returns the host-packable component values keyed by Sun field name, so the
// lowerer can attach one descriptor default per expanded Sun uniform.
func sunDefault(e hir.Expr) (map[string][]float32, error) {
	call, ok := e.(hir.Call)
	if !ok || call.Func != "sun" {
		return nil, fmt.Errorf("Sun default must be sun(dir, ambient)")
	}
	if len(call.Args) != 2 {
		return nil, fmt.Errorf("sun(dir, ambient) expects 2 arguments, got %d", len(call.Args))
	}
	dirV, err := constExpr(call.Args[0])
	if err != nil {
		return nil, err
	}
	if dirV.typ != ir.Vec3 {
		return nil, fmt.Errorf("sun: dir must be vec3, got %s", dirV.typ)
	}
	ambV, err := constExpr(call.Args[1])
	if err != nil {
		return nil, err
	}
	if ambV.typ != ir.Float {
		return nil, fmt.Errorf("sun: ambient must be float, got %s", ambV.typ)
	}
	return map[string][]float32{"dir": dirV.slice(), "ambient": ambV.slice()}, nil
}

func constExpr(e hir.Expr) (constValue, error) {
	switch x := e.(type) {
	case hir.Lit:
		return constValue{typ: ir.Float, n: 1, data: [16]float32{float32(x.Value)}}, nil
	case hir.Call:
		switch x.Func {
		case "rgb":
			if len(x.Args) != 3 && len(x.Args) != 4 {
				return constValue{}, fmt.Errorf("rgb default expects 3 or 4 arguments, got %d", len(x.Args))
			}
			var out constValue
			n, err := constFloatArgs(x.Args, &out.data)
			if err != nil {
				return constValue{}, err
			}
			out.n = uint8(n)
			if n == 4 {
				out.typ = ir.Vec4
			} else {
				out.typ = ir.Vec3
			}
			return out, nil
		case "srgb8":
			var buf [4]float32
			typ, err := srgb8Call(x, &buf)
			if err != nil {
				return constValue{}, err
			}
			out := constValue{typ: typ, n: uint8(len(x.Args))}
			copy(out.data[:], buf[:len(x.Args)])
			return out, nil
		case "vec2", "vec3", "vec4", "vec2f", "vec3f", "vec4f", "mat3", "mat4":
			var out constValue
			var want int
			switch x.Func {
			case "vec2", "vec2f":
				want, out.typ = 2, ir.Vec2
			case "vec3", "vec3f":
				want, out.typ = 3, ir.Vec3
			case "vec4", "vec4f":
				want, out.typ = 4, ir.Vec4
			case "mat3":
				want, out.typ = 9, ir.Mat3
			default:
				want, out.typ = 16, ir.Mat4
			}
			out.n = uint8(want)
			if x.Func != "mat3" && x.Func != "mat4" && len(x.Args) == 1 {
				var scalar [16]float32
				if _, err := constFloatArgs(x.Args, &scalar); err != nil {
					return constValue{}, err
				}
				for i := 0; i < want; i++ {
					out.data[i] = scalar[0]
				}
				return out, nil
			}
			if len(x.Args) != want {
				return constValue{}, fmt.Errorf("%s default expects %d arguments, got %d", x.Func, want, len(x.Args))
			}
			if _, err := constFloatArgs(x.Args, &out.data); err != nil {
				return constValue{}, err
			}
			return out, nil
		default:
			return constValue{}, fmt.Errorf("call %q is not allowed in defaults", x.Func)
		}
	case hir.Binary:
		return constBinary(x)
	case hir.Unary:
		if x.Op != "-" {
			return constValue{}, fmt.Errorf("unsupported unary operator %q in default", x.Op)
		}
		v, err := constExpr(x.E)
		if err != nil {
			return constValue{}, err
		}
		for i := 0; i < int(v.n); i++ {
			v.data[i] = -v.data[i]
		}
		return v, nil
	default:
		return constValue{}, fmt.Errorf("%T is not a constant default expression", e)
	}
}

func constFloatArgs(args []hir.Expr, dst *[16]float32) (int, error) {
	for i, a := range args {
		v, err := constExpr(a)
		if err != nil {
			return 0, err
		}
		if v.typ != ir.Float {
			return 0, fmt.Errorf("argument %d must be float, got %s", i+1, v.typ)
		}
		dst[i] = v.data[0]
	}
	return len(args), nil
}

func constBinary(b hir.Binary) (constValue, error) {
	l, err := constExpr(b.L)
	if err != nil {
		return constValue{}, err
	}
	r, err := constExpr(b.R)
	if err != nil {
		return constValue{}, err
	}
	if l.typ != ir.Float || r.typ != ir.Float {
		return constValue{}, fmt.Errorf("operator %s defaults only support float operands", b.Op)
	}
	var res float32
	switch b.Op {
	case "+":
		res = l.data[0] + r.data[0]
	case "-":
		res = l.data[0] - r.data[0]
	case "*":
		res = l.data[0] * r.data[0]
	case "/":
		if r.data[0] == 0 {
			return constValue{}, fmt.Errorf("division by zero")
		}
		res = l.data[0] / r.data[0]
	default:
		return constValue{}, fmt.Errorf("unsupported operator %q", b.Op)
	}
	return constValue{typ: ir.Float, n: 1, data: [16]float32{res}}, nil
}
