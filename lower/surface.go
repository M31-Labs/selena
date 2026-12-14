package lower

import (
	"fmt"
	"strconv"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
)

// Surface-kind lowering.
//
// A surface material returns the typed Surface record instead of a color:
//
//	surface(geo) -> Surface {
//	    let s = pbr(albedo, 0.8, 0.0)
//	    return withNormal(s, n)
//	}
//
// The record never reaches the IR. desugarSurface rewrites every Surface value
// into one local per ir.SurfaceFields entry (s_baseColor, s_roughness, ...), so
// the rest of lowering, the typer and every IR walker see ordinary scalar and
// vector locals. The fragment body then ends with one selenaOut_<field> local
// per field, named in ir.Module.SurfaceOutputs, which the emitters return as
// the SelenaSurface record.

// surfaceGeoVaryingPrefix names the IR varying that carries one
// SelenaSurfaceGeo field. Emitters spell it as a member of the hook's geo
// parameter (selenaGeo.<field>).
const surfaceGeoVaryingPrefix = "selenaGeo_"

// surfaceOutputPrefix names the trailing fragment local of each Surface field.
const surfaceOutputPrefix = "selenaOut_"

// surfaceGLUniformPrefix is prepended to param uniform names in the GLES hook.
const surfaceGLUniformPrefix = "selena_"

var surfaceGeometry = func() map[string]geometrySpec {
	out := make(map[string]geometrySpec, len(ir.SurfaceGeoFields))
	for _, f := range ir.SurfaceGeoFields {
		out[f.Name] = geometrySpec{typ: f.Type, varying: surfaceGeoVaryingPrefix + f.Name}
	}
	return out
}()

// surfaceBuiltins are the calls that produce a Surface value.
var surfaceBuiltins = map[string]int{
	"pbr":                3, // pbr(baseColor, roughness, metallic)
	"mixSurface":         3, // mixSurface(a, b, t)
	"withBaseColor":      2,
	"withAlpha":          2,
	"withNormal":         2,
	"withRoughness":      2,
	"withMetallic":       2,
	"withOcclusion":      2,
	"withEmissive":       2,
	"withClearcoat":      3, // withClearcoat(s, amount, roughness)
	"withSheen":          2,
	"withSheenColor":     2, // withSheenColor(s, color)            [v2]
	"withSheenRoughness": 2, // withSheenRoughness(s, roughness)    [v2]
	"withIridescence":    4, // withIridescence(s, amount, ior, nm) [v2]
	"withAnisotropy":     3, // withAnisotropy(s, strength, rot)    [v2]
	"withDispersion":     2, // withDispersion(s, amount)           [v2]
	"withTransmission":   2,
}

// surfaceWithField maps a single-value with* builtin to the field it sets.
var surfaceWithField = map[string]string{
	"withBaseColor":      "baseColor",
	"withAlpha":          "alpha",
	"withNormal":         "normal",
	"withRoughness":      "roughness",
	"withMetallic":       "metallic",
	"withOcclusion":      "occlusion",
	"withEmissive":       "emissive",
	"withSheen":          "sheen",
	"withSheenColor":     "sheenColor",
	"withSheenRoughness": "sheenRoughness",
	"withDispersion":     "dispersion",
	"withTransmission":   "transmission",
}

// surfaceV2Builtins lists the calls that promote a surface hook from
// selena.surface.v1 (11 fields) to selena.surface.v2 (19 fields).
var surfaceV2Builtins = map[string]bool{
	"withSheenColor":     true,
	"withSheenRoughness": true,
	"withIridescence":    true,
	"withAnisotropy":     true,
	"withDispersion":     true,
}

// surfaceV2LobeOrder defines the canonical ordering of Wave B lobe names in
// bindings.SurfaceHook.Outputs for selena.surface.v2.
var surfaceV2LobeOrder = []string{
	"clearcoatRoughness",
	"sheenColor",
	"sheenRoughness",
	"iridescence",
	"iridescenceIOR",
	"iridescenceThickness",
	"anisotropy",
	"anisotropyRotation",
	"dispersion",
}

var surfaceV2FieldSet = func() map[string]bool {
	m := make(map[string]bool, len(ir.SurfaceV2ExtraFields))
	for _, f := range ir.SurfaceV2ExtraFields {
		m[f.Name] = true
	}
	return m
}()

func surfaceFieldIndexIn(fields []ir.SurfaceField, name string) (int, bool) {
	for i, f := range fields {
		if f.Name == name {
			return i, true
		}
	}
	return 0, false
}

func surfaceFieldNamesIn(fields []ir.SurfaceField) string {
	s := ""
	for i, f := range fields {
		if i > 0 {
			s += ", "
		}
		s += f.Name
	}
	return s
}

func surfaceUsesV2(s hir.Func) bool {
	found := false
	var walkExpr func(hir.Expr)
	var walkStmts func([]hir.Stmt)
	walkExpr = func(e hir.Expr) {
		if found || e == nil {
			return
		}
		switch x := e.(type) {
		case hir.Call:
			if surfaceV2Builtins[x.Func] {
				found = true
				return
			}
			for _, a := range x.Args {
				walkExpr(a)
			}
		case hir.Member:
			if surfaceV2FieldSet[x.Field] {
				found = true
				return
			}
			walkExpr(x.E)
		case hir.Binary:
			walkExpr(x.L)
			walkExpr(x.R)
		case hir.Unary:
			walkExpr(x.E)
		case hir.Conditional:
			walkExpr(x.Cond)
			walkExpr(x.Then)
			walkExpr(x.Alt)
		case hir.IndexExpr:
			walkExpr(x.Arr)
			walkExpr(x.Index)
		}
	}
	walkStmts = func(ss []hir.Stmt) {
		for _, st := range ss {
			if found {
				return
			}
			switch x := st.(type) {
			case hir.Let:
				walkExpr(x.Value)
			case hir.VarDecl:
				walkExpr(x.Value)
			case hir.Assign:
				walkExpr(x.Value)
			case hir.IndexAssign:
				walkExpr(x.Index)
				walkExpr(x.Value)
			case hir.If:
				walkExpr(x.Cond)
				walkStmts(x.Then)
				walkStmts(x.Else)
			case hir.For:
				walkExpr(x.InitValue)
				walkExpr(x.Cond)
				walkExpr(x.PostValue)
				walkStmts(x.Body)
			case hir.Return:
				walkExpr(x.Value)
			}
		}
	}
	walkStmts(s.Body)
	walkExpr(s.Result)
	return found
}

type surfaceLocal struct {
	fields  []string // local name per active SurfaceFields entry
	mutable bool
}

type surfaceDesugar struct {
	geo           string
	names         map[string]bool
	scopes        []map[string]*surfaceLocal
	pending       []hir.Stmt
	serial        int
	surfaceFields []ir.SurfaceField
	v2            bool
	v2Lobes       map[string]bool
}

// desugarSurface rewrites the surface body so no Surface-typed value remains
// and returns the body, one expression per active Surface field, whether the
// material promoted to Surface ABI v2, and the canonical active v2 lobe list.
func desugarSurface(m hir.Material) ([]hir.Stmt, []hir.Expr, bool, []string, error) {
	return desugarSurfaceWithOptions(m, false)
}

func desugarSurfaceWithOptions(m hir.Material, forceV2Record bool) ([]hir.Stmt, []hir.Expr, bool, []string, error) {
	v2 := surfaceUsesV2(m.Surface) || forceV2Record
	activeFields := ir.SurfaceFields
	if v2 {
		activeFields = ir.SurfaceV2Fields()
	}
	d := &surfaceDesugar{
		geo:           m.Surface.Geo,
		names:         materialNames(m),
		scopes:        []map[string]*surfaceLocal{{}},
		surfaceFields: activeFields,
		v2:            v2,
		v2Lobes:       map[string]bool{},
	}
	body, err := d.stmts(m.Surface.Body)
	if err != nil {
		return nil, nil, false, nil, err
	}
	if m.Surface.Result == nil {
		return nil, nil, false, nil, diagnostic(CodeUnsupportedFeat, m.Surface.Span, "surface must return a Surface")
	}
	if !d.isSurface(m.Surface.Result) {
		return nil, nil, false, nil, diagnostic(CodeTypeMismatch, hir.ExprSpan(m.Surface.Result),
			"surface(geo) -> Surface must return a Surface value, for example pbr(baseColor, roughness, metallic)")
	}
	outs, err := d.fields(m.Surface.Result)
	if err != nil {
		return nil, nil, false, nil, err
	}
	body = append(body, d.pending...)
	d.pending = nil
	var lobes []string
	if v2 {
		for _, name := range surfaceV2LobeOrder {
			if d.v2Lobes[name] {
				lobes = append(lobes, name)
			}
		}
		// A v2 field READ (e.g. s.sheenColor used to compute baseColor)
		// promotes the in-desugaring record so the read resolves, but it
		// authors no lobe. When no v2 lobe was actually written, demote
		// to v1: emit only the v1 prefix and report isV2=false. Both GoSX
		// renderers treat absent outputs on V2 as ALL, and [] is omitted
		// via omitempty, so returning v2 here would mark EVERY lobe
		// active and overwrite host defaults with the desugaring
		// defaults. clearcoatRoughness is a v1 field, so it does not
		// count as an authored v2 lobe.
		authoredV2 := false
		for _, name := range lobes {
			if surfaceV2FieldSet[name] {
				authoredV2 = true
				break
			}
		}
		if !authoredV2 && !forceV2Record {
			return body, outs[:len(ir.SurfaceFields)], false, nil, nil
		}
	}
	return body, outs, v2, lobes, nil
}

func (d *surfaceDesugar) lookup(name string) *surfaceLocal {
	for i := len(d.scopes) - 1; i >= 0; i-- {
		if l, ok := d.scopes[i][name]; ok {
			return l
		}
	}
	return nil
}

func (d *surfaceDesugar) fresh(base string) string {
	name := base
	for n := 1; d.names[name]; n++ {
		name = base + strconv.Itoa(n)
	}
	d.names[name] = true
	return name
}

func (d *surfaceDesugar) isSurface(e hir.Expr) bool {
	switch x := e.(type) {
	case hir.Ref:
		return d.lookup(x.Name) != nil
	case hir.Call:
		_, ok := surfaceBuiltins[x.Func]
		return ok
	case hir.Conditional:
		return d.isSurface(x.Then) || d.isSurface(x.Alt)
	}
	return false
}

// trivial reports whether e is cheap and side-effect free to repeat in every
// field expression: a name, a literal, or a member of a name.
func trivial(e hir.Expr) bool {
	switch x := e.(type) {
	case hir.Ref, hir.Lit, hir.IntLit, hir.UintLit:
		return true
	case hir.Member:
		_, ok := x.E.(hir.Ref)
		return ok
	}
	return false
}

// bind stores a non-trivial expression in a fresh let so field expressions can
// share it without repeating its work.
func (d *surfaceDesugar) bind(e hir.Expr, span hir.Span) hir.Expr {
	if trivial(e) {
		return e
	}
	name := d.fresh("selenaSurf" + strconv.Itoa(d.serial))
	d.serial++
	d.pending = append(d.pending, hir.Let{Name: name, Value: e, Span: span})
	return hir.Ref{Name: name, Span: span}
}

func (d *surfaceDesugar) defaults(baseColor, roughness, metallic hir.Expr, span hir.Span) []hir.Expr {
	zero3 := hir.Call{Func: "vec3f", Args: []hir.Expr{hir.Lit{Value: 0}, hir.Lit{Value: 0}, hir.Lit{Value: 0}}, Span: span}
	normal := hir.Call{Func: "normalize", Args: []hir.Expr{hir.Member{E: hir.Ref{Name: d.geo, Span: span}, Field: "worldNormal", Span: span}}, Span: span}
	values := map[string]hir.Expr{
		"baseColor":            baseColor,
		"alpha":                hir.Lit{Value: 1, Span: span},
		"normal":               normal,
		"roughness":            roughness,
		"metallic":             metallic,
		"occlusion":            hir.Lit{Value: 1, Span: span},
		"emissive":             zero3,
		"clearcoat":            hir.Lit{Value: 0, Span: span},
		"clearcoatRoughness":   hir.Lit{Value: 0.03, Span: span},
		"sheen":                hir.Lit{Value: 0, Span: span},
		"transmission":         hir.Lit{Value: 0, Span: span},
		"sheenColor":           zero3,
		"sheenRoughness":       hir.Lit{Value: 0.5, Span: span},
		"iridescence":          hir.Lit{Value: 0, Span: span},
		"iridescenceIOR":       hir.Lit{Value: 1.3, Span: span},
		"iridescenceThickness": hir.Lit{Value: 400, Span: span},
		"anisotropy":           hir.Lit{Value: 0, Span: span},
		"anisotropyRotation":   hir.Lit{Value: 0, Span: span},
		"dispersion":           hir.Lit{Value: 0, Span: span},
	}
	out := make([]hir.Expr, len(d.surfaceFields))
	for i, f := range d.surfaceFields {
		out[i] = values[f.Name]
	}
	return out
}

// fields resolves a Surface-valued expression to one expression per field.
func (d *surfaceDesugar) fields(e hir.Expr) ([]hir.Expr, error) {
	switch x := e.(type) {
	case hir.Ref:
		l := d.lookup(x.Name)
		if l == nil {
			return nil, diagnostic(CodeTypeMismatch, x.Span, "%q is not a Surface", x.Name)
		}
		out := make([]hir.Expr, len(l.fields))
		for i, name := range l.fields {
			out[i] = hir.Ref{Name: name, Span: x.Span}
		}
		return out, nil
	case hir.Conditional:
		if !d.isSurface(x.Then) || !d.isSurface(x.Alt) {
			return nil, diagnostic(CodeTypeMismatch, x.Span, "both branches of a Surface conditional must be Surface values")
		}
		cond, err := d.expr(x.Cond)
		if err != nil {
			return nil, err
		}
		cond = d.bind(cond, x.Span)
		a, err := d.sharedFields(x.Then, x.Span)
		if err != nil {
			return nil, err
		}
		b, err := d.sharedFields(x.Alt, x.Span)
		if err != nil {
			return nil, err
		}
		out := make([]hir.Expr, len(a))
		for i := range a {
			out[i] = hir.Conditional{Cond: cond, Then: a[i], Alt: b[i], Span: x.Span}
		}
		return out, nil
	case hir.Call:
		arity, ok := surfaceBuiltins[x.Func]
		if !ok {
			break
		}
		if len(x.Args) != arity {
			return nil, diagnostic(CodeInvalidCall, x.Span, "%s expects %d arguments, got %d", x.Func, arity, len(x.Args))
		}
		switch x.Func {
		case "pbr":
			args := make([]hir.Expr, 3)
			for i, a := range x.Args {
				if d.isSurface(a) {
					return nil, diagnostic(CodeInvalidCall, x.Span, "pbr(baseColor, roughness, metallic) takes values, not a Surface")
				}
				v, err := d.expr(a)
				if err != nil {
					return nil, err
				}
				args[i] = v
			}
			return d.defaults(args[0], args[1], args[2], x.Span), nil
		case "mixSurface":
			if !d.isSurface(x.Args[0]) || !d.isSurface(x.Args[1]) {
				return nil, diagnostic(CodeInvalidCall, x.Span, "mixSurface(a, b, t) needs two Surface values")
			}
			a, err := d.sharedFields(x.Args[0], x.Span)
			if err != nil {
				return nil, err
			}
			b, err := d.sharedFields(x.Args[1], x.Span)
			if err != nil {
				return nil, err
			}
			t, err := d.expr(x.Args[2])
			if err != nil {
				return nil, err
			}
			t = d.bind(t, x.Span)
			out := make([]hir.Expr, len(a))
			for i, f := range d.surfaceFields {
				mixed := hir.Expr(hir.Call{Func: "mix", Args: []hir.Expr{a[i], b[i], t}, Span: x.Span})
				if f.Name == "normal" {
					mixed = hir.Call{Func: "normalize", Args: []hir.Expr{mixed}, Span: x.Span}
				}
				out[i] = mixed
			}
			return out, nil
		default:
			if !d.isSurface(x.Args[0]) {
				return nil, diagnostic(CodeInvalidCall, x.Span, "%s(s, ...) needs a Surface as its first argument", x.Func)
			}
			out, err := d.fields(x.Args[0])
			if err != nil {
				return nil, err
			}
			values := make([]hir.Expr, len(x.Args)-1)
			for i, a := range x.Args[1:] {
				if d.isSurface(a) {
					return nil, diagnostic(CodeInvalidCall, x.Span, "%s takes a value after the Surface, not another Surface", x.Func)
				}
				v, err := d.expr(a)
				if err != nil {
					return nil, err
				}
				values[i] = v
			}
			switch x.Func {
			case "withClearcoat":
				ci, _ := surfaceFieldIndexIn(d.surfaceFields, "clearcoat")
				ri, _ := surfaceFieldIndexIn(d.surfaceFields, "clearcoatRoughness")
				out[ci], out[ri] = values[0], values[1]
				d.v2Lobes["clearcoatRoughness"] = true
				return out, nil
			case "withIridescence":
				si, _ := surfaceFieldIndexIn(d.surfaceFields, "iridescence")
				ii, _ := surfaceFieldIndexIn(d.surfaceFields, "iridescenceIOR")
				ti, _ := surfaceFieldIndexIn(d.surfaceFields, "iridescenceThickness")
				out[si], out[ii], out[ti] = values[0], values[1], values[2]
				d.v2Lobes["iridescence"] = true
				d.v2Lobes["iridescenceIOR"] = true
				d.v2Lobes["iridescenceThickness"] = true
				return out, nil
			case "withAnisotropy":
				ai, _ := surfaceFieldIndexIn(d.surfaceFields, "anisotropy")
				ri, _ := surfaceFieldIndexIn(d.surfaceFields, "anisotropyRotation")
				out[ai], out[ri] = values[0], values[1]
				d.v2Lobes["anisotropy"] = true
				d.v2Lobes["anisotropyRotation"] = true
				return out, nil
			default:
				fieldName := surfaceWithField[x.Func]
				idx, _ := surfaceFieldIndexIn(d.surfaceFields, fieldName)
				out[idx] = values[0]
				if surfaceV2FieldSet[fieldName] {
					d.v2Lobes[fieldName] = true
				}
				return out, nil
			}
		}
	}
	return nil, diagnostic(CodeTypeMismatch, hir.ExprSpan(e), "expected a Surface value")
}

// sharedFields resolves e and binds every non-trivial field so a caller can
// read each field more than once without repeating its work.
func (d *surfaceDesugar) sharedFields(e hir.Expr, span hir.Span) ([]hir.Expr, error) {
	fs, err := d.fields(e)
	if err != nil {
		return nil, err
	}
	for i := range fs {
		fs[i] = d.bind(fs[i], span)
	}
	return fs, nil
}

// expr rewrites a non-Surface expression: s.field reads become the field
// local, and a Surface value in any other position is an error.
func (d *surfaceDesugar) expr(e hir.Expr) (hir.Expr, error) {
	switch x := e.(type) {
	case hir.Ref:
		if d.lookup(x.Name) != nil {
			return nil, diagnostic(CodeTypeMismatch, x.Span, "Surface %q used as a value; read a field such as %s.roughness", x.Name, x.Name)
		}
		return x, nil
	case hir.Member:
		if d.isSurface(x.E) {
			idx, ok := surfaceFieldIndexIn(d.surfaceFields, x.Field)
			if !ok {
				return nil, diagnostic(CodeInvalidMember, x.Span, "Surface has no field %q (fields: %s)", x.Field, surfaceFieldNamesIn(d.surfaceFields))
			}
			fs, err := d.fields(x.E)
			if err != nil {
				return nil, err
			}
			return fs[idx], nil
		}
		inner, err := d.expr(x.E)
		if err != nil {
			return nil, err
		}
		x.E = inner
		return x, nil
	case hir.Call:
		if _, ok := surfaceBuiltins[x.Func]; ok {
			return nil, diagnostic(CodeTypeMismatch, x.Span, "%s returns a Surface; bind it with let or read a field", x.Func)
		}
		args := make([]hir.Expr, len(x.Args))
		for i, a := range x.Args {
			v, err := d.expr(a)
			if err != nil {
				return nil, err
			}
			args[i] = v
		}
		x.Args = args
		return x, nil
	case hir.Binary:
		l, err := d.expr(x.L)
		if err != nil {
			return nil, err
		}
		r, err := d.expr(x.R)
		if err != nil {
			return nil, err
		}
		x.L, x.R = l, r
		return x, nil
	case hir.Unary:
		inner, err := d.expr(x.E)
		if err != nil {
			return nil, err
		}
		x.E = inner
		return x, nil
	case hir.Conditional:
		if d.isSurface(x.Then) || d.isSurface(x.Alt) {
			return nil, diagnostic(CodeTypeMismatch, x.Span, "a Surface conditional can only be bound with let or var")
		}
		c, err := d.expr(x.Cond)
		if err != nil {
			return nil, err
		}
		a, err := d.expr(x.Then)
		if err != nil {
			return nil, err
		}
		b, err := d.expr(x.Alt)
		if err != nil {
			return nil, err
		}
		x.Cond, x.Then, x.Alt = c, a, b
		return x, nil
	case hir.IndexExpr:
		arr, err := d.expr(x.Arr)
		if err != nil {
			return nil, err
		}
		idx, err := d.expr(x.Index)
		if err != nil {
			return nil, err
		}
		x.Arr, x.Index = arr, idx
		return x, nil
	}
	return e, nil
}

func (d *surfaceDesugar) block(ss []hir.Stmt) ([]hir.Stmt, error) {
	saved := d.pending
	d.pending = nil
	d.scopes = append(d.scopes, map[string]*surfaceLocal{})
	out, err := d.stmts(ss)
	d.scopes = d.scopes[:len(d.scopes)-1]
	d.pending = saved
	return out, err
}

func (d *surfaceDesugar) stmts(ss []hir.Stmt) ([]hir.Stmt, error) {
	var out []hir.Stmt
	for _, s := range ss {
		expanded, err := d.stmt(s)
		if err != nil {
			return nil, err
		}
		out = append(out, d.pending...)
		d.pending = nil
		out = append(out, expanded...)
	}
	return out, nil
}

func (d *surfaceDesugar) declare(name string, value hir.Expr, mutable bool, span hir.Span) ([]hir.Stmt, error) {
	fs, err := d.fields(value)
	if err != nil {
		return nil, err
	}
	l := &surfaceLocal{fields: make([]string, len(fs)), mutable: mutable}
	out := make([]hir.Stmt, len(fs))
	for i, f := range d.surfaceFields {
		l.fields[i] = d.fresh(name + "_" + f.Name)
		if mutable {
			out[i] = hir.VarDecl{Name: l.fields[i], Value: fs[i], Span: span}
		} else {
			out[i] = hir.Let{Name: l.fields[i], Value: fs[i], Span: span}
		}
	}
	d.scopes[len(d.scopes)-1][name] = l
	return out, nil
}

func (d *surfaceDesugar) stmt(s hir.Stmt) ([]hir.Stmt, error) {
	switch x := s.(type) {
	case hir.Let:
		if x.Expected == hir.SurfaceT || d.isSurface(x.Value) {
			if !d.isSurface(x.Value) {
				return nil, diagnostic(CodeInvalidCall, x.Span, "library binding expects Surface, got a non-Surface value")
			}
			return d.declare(x.Name, x.Value, false, x.Span)
		}
		v, err := d.expr(x.Value)
		if err != nil {
			return nil, err
		}
		x.Value = v
		return []hir.Stmt{x}, nil
	case hir.VarDecl:
		if d.isSurface(x.Value) {
			return d.declare(x.Name, x.Value, true, x.Span)
		}
		v, err := d.expr(x.Value)
		if err != nil {
			return nil, err
		}
		x.Value = v
		return []hir.Stmt{x}, nil
	case hir.Assign:
		if l := d.lookup(x.Name); l != nil {
			if !l.mutable {
				return nil, diagnostic(CodeDuplicateLocal, x.Span, "cannot assign to immutable Surface %q (use var instead of let)", x.Name)
			}
			if !d.isSurface(x.Value) {
				return nil, diagnostic(CodeTypeMismatch, x.Span, "assignment to Surface %q needs a Surface value", x.Name)
			}
			fs, err := d.fields(x.Value)
			if err != nil {
				return nil, err
			}
			// Evaluate every new field before writing any, so a value that
			// reads another field of the same Surface sees the old record.
			var out []hir.Stmt
			for i := range fs {
				if r, ok := fs[i].(hir.Ref); ok && r.Name == l.fields[i] {
					fs[i] = nil
					continue
				}
				if !trivial(fs[i]) || refersToAny(fs[i], l.fields) {
					fs[i] = d.bind(fs[i], x.Span)
				}
			}
			for i := range fs {
				if fs[i] != nil {
					out = append(out, hir.Assign{Name: l.fields[i], Value: fs[i], Span: x.Span})
				}
			}
			return out, nil
		}
		v, err := d.expr(x.Value)
		if err != nil {
			return nil, err
		}
		x.Value = v
		return []hir.Stmt{x}, nil
	case hir.If:
		c, err := d.expr(x.Cond)
		if err != nil {
			return nil, err
		}
		then, err := d.block(x.Then)
		if err != nil {
			return nil, err
		}
		var els []hir.Stmt
		if len(x.Else) > 0 {
			if els, err = d.block(x.Else); err != nil {
				return nil, err
			}
		}
		return []hir.Stmt{hir.If{Cond: c, Then: then, Else: els, Span: x.Span}}, nil
	case hir.For:
		iv, err := d.expr(x.InitValue)
		if err != nil {
			return nil, err
		}
		c, err := d.expr(x.Cond)
		if err != nil {
			return nil, err
		}
		pv, err := d.expr(x.PostValue)
		if err != nil {
			return nil, err
		}
		if len(d.pending) > 0 {
			return nil, diagnostic(CodeUnsupportedFeat, x.Span, "a for loop header cannot read a Surface field; bind it with let first")
		}
		body, err := d.block(x.Body)
		if err != nil {
			return nil, err
		}
		x.InitValue, x.Cond, x.PostValue, x.Body = iv, c, pv, body
		return []hir.Stmt{x}, nil
	case hir.IndexAssign:
		idx, err := d.expr(x.Index)
		if err != nil {
			return nil, err
		}
		v, err := d.expr(x.Value)
		if err != nil {
			return nil, err
		}
		x.Index, x.Value = idx, v
		return []hir.Stmt{x}, nil
	case hir.Return:
		return nil, diagnostic(CodeUnsupportedFeat, x.Span,
			"an early return is not supported in a surface material; assign a var Surface and return it at the end")
	}
	return []hir.Stmt{s}, nil
}

// refersToAny reports whether e references one of names.
func refersToAny(e hir.Expr, names []string) bool {
	found := false
	var walk func(hir.Expr)
	walk = func(e hir.Expr) {
		if found || e == nil {
			return
		}
		switch x := e.(type) {
		case hir.Ref:
			for _, n := range names {
				if x.Name == n {
					found = true
				}
			}
		case hir.Member:
			walk(x.E)
		case hir.Call:
			for _, a := range x.Args {
				walk(a)
			}
		case hir.Binary:
			walk(x.L)
			walk(x.R)
		case hir.Unary:
			walk(x.E)
		case hir.Conditional:
			walk(x.Cond)
			walk(x.Then)
			walk(x.Alt)
		case hir.IndexExpr:
			walk(x.Arr)
			walk(x.Index)
		}
	}
	walk(e)
	return found
}

// lowerSurfaceDisplace lowers a surface material's authored vertex()
// displacement: `vertex(geo) -> vec3` (new position) or
// `vertex(geo) -> Displace` returning displace(position, normal).
// Returns the lowered body, the position expression, the normal
// expression (Displace only), and whether a normal was authored.
func lowerSurfaceDisplace(m hir.Material, paramKind map[string]hir.Type, plan uniformPlan, reserved map[string]string) ([]ir.Stmt, ir.Expr, ir.Expr, bool, error) {
	v := m.Vertex
	if v.Geo == "" {
		return nil, nil, nil, false, diagnostic(CodeUnsupportedFeat, v.Span, "surface vertex() displacement requires a geometry parameter: vertex(geo) -> vec3 {...} or vertex(geo) -> Displace {...}")
	}
	varyingOf := map[string]string{"position": "selenaPos", "normal": "selenaNorm", "uv": "selenaUV", "time": "selenaTime"}
	geoBuild := map[string]func() ir.Expr{
		"position": func() ir.Expr { return ir.Ref{Name: "selenaPos"} },
		"normal":   func() ir.Expr { return ir.Ref{Name: "selenaNorm"} },
		"uv":       func() ir.Expr { return ir.Ref{Name: "selenaUV"} },
		"time":     func() ir.Expr { return ir.Ref{Name: "selenaTime"} },
	}
	displaceGeo := map[string]geometrySpec{
		"position": {typ: ir.Vec3, varying: "selenaPos", build: geoBuild["position"]},
		"normal":   {typ: ir.Vec3, varying: "selenaNorm", build: geoBuild["normal"]},
		"uv":       {typ: ir.Vec2, varying: "selenaUV", build: geoBuild["uv"]},
		"time":     {typ: ir.Float, varying: "selenaTime", build: geoBuild["time"]},
	}
	body := v.Body
	var dcall hir.Call
	if v.Returns == "Displace" {
		switch r := v.Result.(type) {
		case hir.Call:
			if r.Func != "displace" {
				return nil, nil, nil, false, diagnostic(CodeTypeMismatch, hir.ExprSpan(v.Result), "surface vertex() -> Displace must return displace(position, normal)")
			}
			dcall = r
		case hir.Ref:
			found := false
			filtered := make([]hir.Stmt, 0, len(body))
			for _, s := range body {
				var name string
				var val hir.Expr
				switch x := s.(type) {
				case hir.Let:
					name, val = x.Name, x.Value
				case hir.VarDecl:
					name, val = x.Name, x.Value
				}
				if !found && name == r.Name {
					if c, ok := val.(hir.Call); ok && c.Func == "displace" {
						dcall, found = c, true
						continue
					}
				}
				filtered = append(filtered, s)
			}
			if !found {
				return nil, nil, nil, false, diagnostic(CodeTypeMismatch, r.Span, "surface vertex() -> Displace must return displace(position, normal), directly or via a let/var")
			}
			body = filtered
		default:
			return nil, nil, nil, false, diagnostic(CodeTypeMismatch, hir.ExprSpan(v.Result), "surface vertex() -> Displace must return displace(position, normal)")
		}
		if len(dcall.Args) != 2 {
			return nil, nil, nil, false, diagnostic(CodeTypeMismatch, hir.ExprSpan(v.Result), "displace(position, normal) takes exactly 2 arguments, got %d", len(dcall.Args))
		}
	}
	// Reject texture access, sampling calls, and fragment-only geo fields.
	texCalls := map[string]bool{"sample": true, "sampleCube": true, "sampleLevel": true, "sampleGrad": true, "sampleDepth": true, "texture": true, "load": true, "texSize": true, "textureSize": true}
	var scanErr error
	var scanExpr func(hir.Expr)
	var scanStmts func([]hir.Stmt)
	scanExpr = func(e hir.Expr) {
		if scanErr != nil || e == nil {
			return
		}
		switch x := e.(type) {
		case hir.Ref:
			switch paramKind[x.Name] {
			case hir.Texture2D, hir.TextureCube, hir.TextureDepth2D, hir.TextureDepth2DArray:
				scanErr = diagnostic(CodeUnsupportedFeat, x.Span, "surface vertex() cannot sample textures; displacement runs before the fragment stage")
			}
		case hir.Member:
			if base, ok := x.E.(hir.Ref); ok && base.Name == v.Geo {
				if _, ok := displaceGeo[x.Field]; !ok {
					scanErr = diagnostic(CodeInvalidMember, x.Span, "unknown geometry field %q in surface vertex(); available fields are position, normal, uv, time", x.Field)
					return
				}
			}
			scanExpr(x.E)
		case hir.Call:
			if texCalls[x.Func] {
				scanErr = diagnostic(CodeUnsupportedFeat, x.Span, "surface vertex() cannot sample textures (%s); displacement runs before the fragment stage", x.Func)
				return
			}
			for _, a := range x.Args {
				scanExpr(a)
			}
		case hir.Binary:
			scanExpr(x.L)
			scanExpr(x.R)
		case hir.Unary:
			scanExpr(x.E)
		case hir.Conditional:
			scanExpr(x.Cond)
			scanExpr(x.Then)
			scanExpr(x.Alt)
		case hir.IndexExpr:
			scanExpr(x.Arr)
			scanExpr(x.Index)
		}
	}
	scanStmts = func(ss []hir.Stmt) {
		for _, s := range ss {
			if scanErr != nil {
				return
			}
			switch x := s.(type) {
			case hir.Let:
				scanExpr(x.Value)
			case hir.VarDecl:
				scanExpr(x.Value)
			case hir.Assign:
				scanExpr(x.Value)
			case hir.IndexAssign:
				scanExpr(x.Index)
				scanExpr(x.Value)
			case hir.If:
				scanExpr(x.Cond)
				scanStmts(x.Then)
				scanStmts(x.Else)
			case hir.For:
				scanExpr(x.InitValue)
				scanExpr(x.Cond)
				scanExpr(x.PostValue)
				scanStmts(x.Body)
			case hir.Return:
				scanErr = diagnostic(CodeUnsupportedFeat, x.Span, "surface vertex() cannot discard or use early returns; return the displaced position")
			}
		}
	}
	scanStmts(body)
	if scanErr == nil && v.Returns == "vec3" {
		scanExpr(v.Result)
	}
	if scanErr == nil && v.Returns == "Displace" {
		for _, a := range dcall.Args {
			scanExpr(a)
		}
	}
	if scanErr != nil {
		return nil, nil, nil, false, scanErr
	}
	dtp := &typer{paramKind: paramKind, geo: v.Geo, locals: map[string]ir.Type{}, mutableLocals: map[string]bool{}, paramArrays: plan.paramArrays, geoFields: displaceGeo, inVertexStage: true}
	drs := &resolver{paramKind: paramKind, uniformOf: plan.uniformOf, varyingOf: varyingOf, geo: v.Geo, geoFields: displaceGeo, geoBuild: geoBuild, inVertexStage: true}
	drs.tp = dtp
	lc := &lowerCtx{reserved: reserved, rs: drs, tp: dtp, localKind: "vertex local"}
	irBody, err := lc.lowerStmts(body)
	if err != nil {
		return nil, nil, nil, false, err
	}
	if v.Returns == "vec3" {
		t, err := dtp.typeOf(v.Result)
		if err != nil {
			return nil, nil, nil, false, err
		}
		if t != ir.Vec3 {
			return nil, nil, nil, false, diagnostic(CodeTypeMismatch, hir.ExprSpan(v.Result), "surface vertex() -> vec3 must return vec3, got %s", t)
		}
		pos, err := drs.expr(v.Result)
		if err != nil {
			return nil, nil, nil, false, err
		}
		return irBody, pos, nil, false, nil
	}
	var outs []ir.Expr
	for _, a := range dcall.Args {
		t, err := dtp.typeOf(a)
		if err != nil {
			return nil, nil, nil, false, err
		}
		if t != ir.Vec3 {
			return nil, nil, nil, false, diagnostic(CodeTypeMismatch, hir.ExprSpan(a), "displace(position, normal) arguments must be vec3, got %s", t)
		}
		e, err := drs.expr(a)
		if err != nil {
			return nil, nil, nil, false, err
		}
		outs = append(outs, e)
	}
	return irBody, outs[0], outs[1], true, nil
}

// lowerSurface compiles a surface-kind material into a fragment hook module.
func lowerSurface(m hir.Material) (ir.Module, bindings.Layout, error) {
	switch {
	case m.Vertex != nil && m.Vertex.Returns != "vec3" && m.Vertex.Returns != "Displace":
		return ir.Module{}, bindings.Layout{}, diagnostic(CodeUnsupportedFeat, m.Vertex.Span,
			"surface materials use the host's standard vertex stage; vertex() is not supported")
	case len(m.Varyings) > 0:
		return ir.Module{}, bindings.Layout{}, diagnostic(CodeUnsupportedFeat, m.Varyings[0].Span, "surface materials cannot declare varyings")
	case len(m.States) > 0:
		return ir.Module{}, bindings.Layout{}, diagnostic(CodeUnsupportedFeat, m.States[0].Span, "surface materials cannot declare a statefield")
	}
	for _, p := range m.Params {
		if p.Format != "" && p.Format != "rgba8unorm" {
			return ir.Module{}, bindings.Layout{}, diagnostic(CodeUnsupportedType, p.Span,
				"param %q: surface materials sample color images bound in the host's material slots; data formats (%s) need a full material", p.Name, p.Format)
		}
		if p.Type == hir.TextureCube {
			return ir.Module{}, bindings.Layout{}, diagnostic(CodeUnsupportedType, p.Span,
				"param %q: surface materials sample texture2d params only; the host supplies image-based lighting", p.Name)
		}
	}
	for _, c := range m.Context {
		switch c.Type {
		case hir.Texture2D, hir.TextureCube, hir.TextureDepth2D, hir.TextureDepth2DArray:
			return ir.Module{}, bindings.Layout{}, diagnostic(CodeUnsupportedType, c.Span,
				"context %q: surface materials cannot read engine textures; the host's standard lighting does shadows and reflections", c.Name)
		}
	}
	paramKind, err := validateParams(m.Params, m.Context)
	if err != nil {
		return ir.Module{}, bindings.Layout{}, err
	}
	plan, err := buildUniformPlan(m.Params, m.Context)
	if err != nil {
		return ir.Module{}, bindings.Layout{}, err
	}
	// The host owns the transforms; drop the mesh auto-uniforms.
	kept := plan.uniforms[:0]
	for _, u := range plan.uniforms {
		if u.Name != "mvp" && u.Name != "normalMatrix" {
			kept = append(kept, u)
		}
	}
	plan.uniforms = kept
	if len(plan.textures) > bindings.SurfaceMaxTextures {
		return ir.Module{}, bindings.Layout{}, diagnostic(CodeUnsupportedFeat, m.Span,
			"surface material %q samples %d textures; the host binds at most %d", m.Name, len(plan.textures), bindings.SurfaceMaxTextures)
	}

	body, outs, isV2, v2Lobes, err := desugarSurfaceWithOptions(m, m.Vertex != nil)
	if err != nil {
		return ir.Module{}, bindings.Layout{}, err
	}
	activeFields := ir.SurfaceFields
	abiVersion := 0
	if isV2 {
		activeFields = ir.SurfaceV2Fields()
		abiVersion = bindings.SurfaceV2Version
	}

	varyings := make([]ir.Binding, len(ir.SurfaceGeoFields))
	varyingOf := map[string]string{}
	for i, f := range ir.SurfaceGeoFields {
		varyings[i] = ir.Binding{Name: surfaceGeoVaryingPrefix + f.Name, Type: f.Type}
		varyingOf[f.Name] = varyings[i].Name
	}
	reserved, err := interfaceNames(plan.uniforms, plan.textures, nil, varyings)
	if err != nil {
		return ir.Module{}, bindings.Layout{}, err
	}
	rs := &resolver{paramKind: paramKind, uniformOf: plan.uniformOf, varyingOf: varyingOf, geo: m.Surface.Geo, geoFields: surfaceGeometry, allowDiscard: true}
	tp := &typer{paramKind: paramKind, geo: m.Surface.Geo, locals: map[string]ir.Type{}, mutableLocals: map[string]bool{}, paramArrays: plan.paramArrays, geoFields: surfaceGeometry}
	rs.tp = tp
	lc := &lowerCtx{reserved: reserved, rs: rs, tp: tp, localKind: "surface local"}
	irBody, err := lc.lowerStmts(body)
	if err != nil {
		return ir.Module{}, bindings.Layout{}, err
	}
	outNames := make([]string, len(activeFields))
	for i, f := range activeFields {
		t, err := tp.typeOf(outs[i])
		if err != nil {
			return ir.Module{}, bindings.Layout{}, fmt.Errorf("Surface.%s: %w", f.Name, err)
		}
		if t != f.Type {
			return ir.Module{}, bindings.Layout{}, diagnostic(CodeTypeMismatch, hir.ExprSpan(outs[i]), "Surface.%s must be %s, got %s", f.Name, f.Type, t)
		}
		v, err := rs.expr(outs[i])
		if err != nil {
			return ir.Module{}, bindings.Layout{}, fmt.Errorf("Surface.%s: %w", f.Name, err)
		}
		outNames[i] = surfaceOutputPrefix + f.Name
		irBody = append(irBody, ir.Stmt{Target: outNames[i], Type: t, Value: v})
	}

	hasVertexDisplace := m.Vertex != nil
	vertexEntry := ""
	var vBody []ir.Stmt
	var vPos, vNorm ir.Expr
	var hasNormal bool
	if hasVertexDisplace {
		vertexEntry = "selenaDisplace"
		if m.Vertex.Geo == "" {
			return ir.Module{}, bindings.Layout{}, diagnostic(CodeUnsupportedFeat, m.Vertex.Span, "surface vertex() displacement requires a geometry parameter: vertex(geo) -> vec3 {...} or vertex(geo) -> Displace {...}")
		}
		var vErr error
		vBody, vPos, vNorm, hasNormal, vErr = lowerSurfaceDisplace(m, paramKind, plan, reserved)
		if vErr != nil {
			return ir.Module{}, bindings.Layout{}, vErr
		}
	}

	mod := ir.Module{
		Name:              m.Name,
		Kind:              ir.KindSurface,
		Uniforms:          toBindings(plan.uniforms),
		ArrayUniforms:     toArrayBindings(plan.uniforms),
		Varyings:          varyings,
		Textures:          planIRTextures(plan),
		Fragment:          ir.Stage{Body: irBody, Output: ir.Lit{Value: 0}},
		SurfaceOutputs:    outNames,
		SurfaceABIVersion: abiVersion,
	}
	if hasVertexDisplace {
		mod.Vertex = ir.Stage{Body: vBody, Output: vPos}
		mod.SurfaceHasDisplace = true
		mod.SurfaceDisplaceNormal = hasNormal
		mod.SurfaceDisplacePos = vPos
		mod.SurfaceDisplaceNorm = vNorm
		mod.SurfaceABIVersion = bindings.SurfaceV2Version
	}
	ub := bindings.ComputeUniformBlock(plan.uniforms)
	stampContextClass(ub.Fields, plan.contextNames)
	ub.Defaults = plan.defaults
	textures := planLayoutTextures(plan)
	names := make([]string, len(textures))
	for i := range textures {
		names[i] = ir.SurfaceTextureName(i)
		textures[i].WGSL = bindings.WGSLTexBinding{}
	}
	if textures == nil {
		textures = []bindings.Texture{}
	}
	hook := &bindings.SurfaceHook{
		ABI:             bindings.SurfaceABI,
		Function:        "selenaSurface",
		TextureNames:    names,
		GLUniformPrefix: surfaceGLUniformPrefix,
	}
	if isV2 {
		hook.ABI = bindings.SurfaceABIv2
		hook.Version = bindings.SurfaceV2Version
		hook.Outputs = v2Lobes
		if hasVertexDisplace && hook.Outputs == nil {
			hook.Outputs = []string{}
		}
	}
	layout := bindings.Layout{
		SchemaVersion:   bindings.DescriptorSchemaVersion,
		LanguageVersion: bindings.LanguageVersion,
		Material:        m.Name,
		Kind:            bindings.SurfaceKindSurface,
		EntryPoints:     bindings.EntryPoints{Vertex: vertexEntry, Fragment: "selenaSurface"},
		UniformBlock:    ub,
		Attributes:      []bindings.Attribute{},
		Textures:        textures,
		WGSL:            bindings.WGSLBinding{Group: 2, Binding: 0},
		Context:         plan.contextNames,
		Surface:         hook,
	}
	return mod, layout, nil
}
