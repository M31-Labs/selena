package lower

import (
	"bytes"
	"encoding/binary"
	"math"
	"strings"
	"testing"

	"m31labs.dev/selena/hir"
)

func vectorLit(v float64) hir.Lit { return hir.Lit{Value: v} }

func packVectorFloats(t *testing.T, vals []float32) []byte {
	t.Helper()
	var buf bytes.Buffer
	for _, v := range vals {
		if err := binary.Write(&buf, binary.LittleEndian, math.Float32bits(v)); err != nil {
			t.Fatal(err)
		}
	}
	return buf.Bytes()
}

func TestVectorScalarSplatDefaultsMatchExplicitBytes(t *testing.T) {
	cases := []struct {
		name     string
		typ      hir.Type
		splat    hir.Expr
		explicit hir.Expr
	}{
		{"vec2", hir.Vec2, hir.Call{Func: "vec2", Args: []hir.Expr{vectorLit(0.5)}}, hir.Call{Func: "vec2", Args: []hir.Expr{vectorLit(0.5), vectorLit(0.5)}}},
		{"vec3", hir.Vec3, hir.Call{Func: "vec3", Args: []hir.Expr{vectorLit(0.5)}}, hir.Call{Func: "vec3", Args: []hir.Expr{vectorLit(0.5), vectorLit(0.5), vectorLit(0.5)}}},
		{"vec4", hir.Vec4, hir.Call{Func: "vec4", Args: []hir.Expr{vectorLit(0.5)}}, hir.Call{Func: "vec4", Args: []hir.Expr{vectorLit(0.5), vectorLit(0.5), vectorLit(0.5), vectorLit(0.5)}}},
		{"vec2f splat alias", hir.Vec2, hir.Call{Func: "vec2f", Args: []hir.Expr{vectorLit(0.5)}}, hir.Call{Func: "vec2", Args: []hir.Expr{vectorLit(0.5), vectorLit(0.5)}}},
		{"vec3f splat alias", hir.Vec3, hir.Call{Func: "vec3f", Args: []hir.Expr{vectorLit(0.5)}}, hir.Call{Func: "vec3", Args: []hir.Expr{vectorLit(0.5), vectorLit(0.5), vectorLit(0.5)}}},
		{"vec4f splat alias", hir.Vec4, hir.Call{Func: "vec4f", Args: []hir.Expr{vectorLit(0.5)}}, hir.Call{Func: "vec4", Args: []hir.Expr{vectorLit(0.5), vectorLit(0.5), vectorLit(0.5), vectorLit(0.5)}}},
		{"vec2f explicit alias", hir.Vec2, hir.Call{Func: "vec2f", Args: []hir.Expr{vectorLit(0.5), vectorLit(0.5)}}, hir.Call{Func: "vec2", Args: []hir.Expr{vectorLit(0.5), vectorLit(0.5)}}},
		{"vec3f explicit alias", hir.Vec3, hir.Call{Func: "vec3f", Args: []hir.Expr{vectorLit(0.5), vectorLit(0.5), vectorLit(0.5)}}, hir.Call{Func: "vec3", Args: []hir.Expr{vectorLit(0.5), vectorLit(0.5), vectorLit(0.5)}}},
		{"vec4f explicit alias", hir.Vec4, hir.Call{Func: "vec4f", Args: []hir.Expr{vectorLit(0.5), vectorLit(0.5), vectorLit(0.5), vectorLit(0.5)}}, hir.Call{Func: "vec4", Args: []hir.Expr{vectorLit(0.5), vectorLit(0.5), vectorLit(0.5), vectorLit(0.5)}}},
		{"checked binary splat", hir.Vec3, hir.Call{Func: "vec3", Args: []hir.Expr{hir.Binary{Op: "+", L: vectorLit(0.25), R: vectorLit(0.25)}}}, hir.Call{Func: "vec3", Args: []hir.Expr{vectorLit(0.5), vectorLit(0.5), vectorLit(0.5)}}},
		{"checked unary splat", hir.Vec2, hir.Call{Func: "vec2f", Args: []hir.Expr{hir.Unary{Op: "-", E: vectorLit(-0.5)}}}, hir.Call{Func: "vec2", Args: []hir.Expr{vectorLit(0.5), vectorLit(0.5)}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := constDefault(tc.splat, tc.typ)
			if err != nil {
				t.Fatalf("splat default: %v", err)
			}
			want, err := constDefault(tc.explicit, tc.typ)
			if err != nil {
				t.Fatalf("explicit default: %v", err)
			}
			if gb, wb := packVectorFloats(t, got), packVectorFloats(t, want); !bytes.Equal(gb, wb) {
				t.Errorf("bytes = %x, want explicit %x (values %v vs %v)", gb, wb, got, want)
			}
		})
	}
}

func TestVectorDefaultInvalidInputsFail(t *testing.T) {
	cases := []struct {
		name string
		typ  hir.Type
		expr hir.Expr
		want string
	}{
		{"vec2 zero args", hir.Vec2, hir.Call{Func: "vec2"}, "vec2 default expects 2 arguments, got 0"},
		{"vec2 too many", hir.Vec2, hir.Call{Func: "vec2", Args: []hir.Expr{vectorLit(1), vectorLit(2), vectorLit(3)}}, "vec2 default expects 2 arguments, got 3"},
		{"vec3f too many same width diagnostic spelling", hir.Vec3, hir.Call{Func: "vec3f", Args: []hir.Expr{vectorLit(1), vectorLit(2), vectorLit(3), vectorLit(4)}}, "vec3f default expects 3 arguments, got 4"},
		{"vec4f zero args", hir.Vec4, hir.Call{Func: "vec4f"}, "vec4f default expects 4 arguments, got 0"},
		{"splat non-float", hir.Vec3, hir.Call{Func: "vec3", Args: []hir.Expr{hir.Call{Func: "vec3", Args: []hir.Expr{vectorLit(1), vectorLit(2), vectorLit(3)}}}}, "argument 1 must be float, got vec3"},
		{"splat nonconstant ident", hir.Vec3, hir.Call{Func: "vec3", Args: []hir.Expr{hir.Ref{Name: "x"}}}, "not a constant"},
		{"splat division by zero", hir.Vec2, hir.Call{Func: "vec2", Args: []hir.Expr{hir.Binary{Op: "/", L: vectorLit(1), R: vectorLit(0)}}}, "division by zero"},
		{"mat3 no splat", hir.Mat3, hir.Call{Func: "mat3", Args: []hir.Expr{vectorLit(1)}}, "mat3 default expects 9 arguments, got 1"},
		{"mat4 no splat", hir.Mat4, hir.Call{Func: "mat4", Args: []hir.Expr{vectorLit(1)}}, "mat4 default expects 16 arguments, got 1"},
		{"rgb no splat", hir.Color, hir.Call{Func: "rgb", Args: []hir.Expr{vectorLit(1)}}, "rgb default expects 3 or 4 arguments, got 1"},
		{"width mismatch splat", hir.Vec2, hir.Call{Func: "vec3", Args: []hir.Expr{vectorLit(0.5)}}, "got vec3, want vec2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := constDefault(tc.expr, tc.typ)
			if err == nil {
				t.Fatal("succeeded, want error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want substring %q", err.Error(), tc.want)
			}
		})
	}
}

func TestVectorComponentDefaultsUnchanged(t *testing.T) {
	// Explicit component form (and rgb/matrix) must keep working exactly.
	got, err := constDefault(hir.Call{Func: "vec3", Args: []hir.Expr{vectorLit(0.25), vectorLit(0.5), vectorLit(0.75)}}, hir.Vec3)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(packVectorFloats(t, got), packVectorFloats(t, []float32{0.25, 0.5, 0.75})) {
		t.Errorf("values = %v", got)
	}
}
