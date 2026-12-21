package opt

import (
	"sort"

	"m31labs.dev/selena/ir"
)

// LiveInterval describes the conservative lifetime of one stage-local value.
// Statement indices are zero-based and include nested control-flow statements
// in lexical traversal order. DefIndex is the declaration/initialization and
// LastUseIndex is its last reference (or DefIndex if it is never referenced).
type LiveInterval struct {
	Name          string
	Type          ir.Type
	DefIndex      int
	LastUseIndex  int
	RegisterLanes int
}

// RematerializationCandidate identifies a cheap, pure immutable local with a
// long live interval. The candidate is a suggestion; this analysis does not
// rewrite the IR.
type RematerializationCandidate struct {
	Name         string
	Type         ir.Type
	DefIndex     int
	LastUseIndex int
	LiveRange    int
}

// StageLiveness contains per-stage local lifetimes and register-pressure data.
// Register pressure is measured as scalar lanes: vecN uses N lanes, mat3 uses
// 9, mat4 uses 16, and half values use one 32-bit lane per two 16-bit lanes
// (half=1, half2=1, half3=2, half4=2).
type StageLiveness struct {
	Name                        string
	Intervals                   []LiveInterval
	PeakRegisterPressure        int
	PeakStatement               int
	RematerializationCandidates []RematerializationCandidate
}

// LivenessReport holds analysis for each present shader stage. Vertex and
// fragment are always reported; specular is included only when the module has
// that optional stage.
type LivenessReport struct {
	Stages []StageLiveness
}

// AnalyzeLiveness computes conservative per-stage live intervals, peak
// scalar-lane pressure, and cheap rematerialization opportunities. Branches and
// loops are traversed lexically rather than solved as a control-flow graph, so
// pressure can conservatively include mutually exclusive branch values.
func AnalyzeLiveness(m ir.Module) LivenessReport {
	report := LivenessReport{
		Stages: []StageLiveness{
			analyzeStage("vertex", m.Vertex),
			analyzeStage("fragment", m.Fragment),
		},
	}
	if m.Specular != nil {
		report.Stages = append(report.Stages, analyzeStage("specular", *m.Specular))
	}
	return report
}

type localDefinition struct {
	interval LiveInterval
	cheap    bool
	value    ir.Expr
	mutable  bool
}

type localUse struct {
	name  string
	index int
}

type livenessWalker struct {
	index       int
	definitions map[string]localDefinition
	mutable     map[string]bool
	uses        []localUse
}

func analyzeStage(name string, stage ir.Stage) StageLiveness {
	walker := livenessWalker{
		definitions: make(map[string]localDefinition),
		mutable:     make(map[string]bool),
	}
	walker.walkStatements(stage.Body)
	outputIndex := walker.index
	walkExprRefs(stage.Output, func(name string) {
		walker.uses = append(walker.uses, localUse{name: name, index: outputIndex})
	})

	for _, use := range walker.uses {
		definition, ok := walker.definitions[use.name]
		if !ok || use.index <= definition.interval.LastUseIndex {
			continue
		}
		definition.interval.LastUseIndex = use.index
		walker.definitions[use.name] = definition
	}

	result := StageLiveness{Name: name}
	for _, definition := range walker.definitions {
		interval := definition.interval
		result.Intervals = append(result.Intervals, interval)
		if definition.cheap && !definition.mutable && !walker.mutable[interval.Name] && !hasMutableReference(definition.value, walker.mutable) && interval.LastUseIndex-interval.DefIndex >= 3 {
			result.RematerializationCandidates = append(result.RematerializationCandidates, RematerializationCandidate{
				Name:         interval.Name,
				Type:         interval.Type,
				DefIndex:     interval.DefIndex,
				LastUseIndex: interval.LastUseIndex,
				LiveRange:    interval.LastUseIndex - interval.DefIndex,
			})
		}
	}
	sort.Slice(result.Intervals, func(i, j int) bool {
		if result.Intervals[i].DefIndex != result.Intervals[j].DefIndex {
			return result.Intervals[i].DefIndex < result.Intervals[j].DefIndex
		}
		return result.Intervals[i].Name < result.Intervals[j].Name
	})
	sort.Slice(result.RematerializationCandidates, func(i, j int) bool {
		if result.RematerializationCandidates[i].DefIndex != result.RematerializationCandidates[j].DefIndex {
			return result.RematerializationCandidates[i].DefIndex < result.RematerializationCandidates[j].DefIndex
		}
		return result.RematerializationCandidates[i].Name < result.RematerializationCandidates[j].Name
	})

	lastIndex := outputIndex
	for _, interval := range result.Intervals {
		if interval.LastUseIndex > lastIndex {
			lastIndex = interval.LastUseIndex
		}
	}
	for index := 0; index <= lastIndex; index++ {
		pressure := 0
		for _, interval := range result.Intervals {
			if interval.DefIndex <= index && interval.LastUseIndex >= index {
				pressure += interval.RegisterLanes
			}
		}
		if pressure > result.PeakRegisterPressure {
			result.PeakRegisterPressure = pressure
			result.PeakStatement = index
		}
	}
	return result
}

func (w *livenessWalker) walkStatements(statements []ir.Stmt) {
	for _, statement := range statements {
		index := w.index
		w.index++
		if statement.CF == nil {
			w.addDefinition(statement.Target, statement.Type, index, statement.Value, statement.Mutable)
			w.addUseExpr(statement.Value, index)
			continue
		}
		switch control := statement.CF.(type) {
		case ir.AssignCF:
			w.mutable[control.Target] = true
			w.addUseExpr(control.Value, index)
		case ir.IfCF:
			w.addUseExpr(control.Cond, index)
			w.walkStatements(control.Then)
			w.walkStatements(control.Else)
		case ir.ForCF:
			w.addDefinition(control.InitTarget, control.InitType, index, control.InitValue, true)
			w.addUseExpr(control.InitValue, index)
			w.addUseExpr(control.Cond, index)
			w.walkStatements(control.Body)
			w.addUseExpr(control.PostValue, index)
		case ir.VarArrayCF:
			w.addDefinition(control.Target, control.ElemType, index, nil, true)
		case ir.IndexAssignCF:
			w.addUseName(control.Target, index)
			w.addUseExpr(control.Index, index)
			w.addUseExpr(control.Value, index)
		case ir.ReturnCF:
			w.addUseExpr(control.Value, index)
		}
	}
}

func (w *livenessWalker) addDefinition(name string, typ ir.Type, index int, value ir.Expr, mutable bool) {
	if name == "" {
		return
	}
	w.definitions[name] = localDefinition{
		interval: LiveInterval{
			Name:          name,
			Type:          typ,
			DefIndex:      index,
			LastUseIndex:  index,
			RegisterLanes: registerLanes(typ),
		},
		cheap:   cheapPureExpr(value),
		value:   value,
		mutable: mutable,
	}
	if mutable {
		w.mutable[name] = true
	}
}

func (w *livenessWalker) addUseName(name string, index int) {
	if name != "" {
		w.uses = append(w.uses, localUse{name: name, index: index})
	}
}

func (w *livenessWalker) addUseExpr(expr ir.Expr, index int) {
	walkExprRefs(expr, func(name string) { w.addUseName(name, index) })
}

func hasMutableReference(expr ir.Expr, mutable map[string]bool) bool {
	found := false
	walkExprRefs(expr, func(name string) {
		if mutable[name] {
			found = true
		}
	})
	return found
}

func registerLanes(typ ir.Type) int {
	switch typ {
	case ir.Bool, ir.Float, ir.Int, ir.Uint, ir.Half:
		return 1
	case ir.Vec2, ir.Half2:
		return 2 - boolInt(typ.IsHalf())
	case ir.Vec3:
		return 3
	case ir.Vec4:
		return 4
	case ir.Mat3:
		return 9
	case ir.Mat4:
		return 16
	case ir.Half3, ir.Half4:
		return 2
	default:
		return 1
	}
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func cheapPureExpr(expr ir.Expr) bool {
	switch value := expr.(type) {
	case ir.Lit, ir.IntLit, ir.UintLit, ir.Ref:
		return true
	case ir.Construct:
		for _, arg := range value.Args {
			if !cheapPureExpr(arg) {
				return false
			}
		}
		return true
	case ir.Unary:
		return cheapPureExpr(value.E)
	case ir.Binary:
		switch value.Op {
		case "+", "-", "*", "==", "!=", "<", "<=", ">", ">=", "&&", "||":
			return cheapPureExpr(value.L) && cheapPureExpr(value.R)
		default:
			return false
		}
	case ir.Swizzle:
		return cheapPureExpr(value.E)
	default:
		return false
	}
}

func walkExprRefs(expr ir.Expr, visit func(string)) {
	if expr == nil {
		return
	}
	switch value := expr.(type) {
	case ir.Ref:
		visit(value.Name)
	case ir.Index:
		walkExprRefs(value.Arr, visit)
		walkExprRefs(value.Idx, visit)
	case ir.Construct:
		for _, child := range value.Args {
			walkExprRefs(child, visit)
		}
	case ir.Call:
		for _, child := range value.Args {
			walkExprRefs(child, visit)
		}
	case ir.Binary:
		walkExprRefs(value.L, visit)
		walkExprRefs(value.R, visit)
	case ir.Unary:
		walkExprRefs(value.E, visit)
	case ir.Swizzle:
		walkExprRefs(value.E, visit)
	case ir.Sample:
		walkExprRefs(value.UV, visit)
	case ir.SampleArray:
		walkExprRefs(value.Index, visit)
		walkExprRefs(value.UV, visit)
		walkExprRefs(value.LOD, visit)
	case ir.SubgroupOp:
		walkExprRefs(value.Value, visit)
		walkExprRefs(value.Lane, visit)
	case ir.SampleLevel:
		walkExprRefs(value.UV, visit)
		walkExprRefs(value.LOD, visit)
	case ir.SampleDepth:
		walkExprRefs(value.UV, visit)
		walkExprRefs(value.Layer, visit)
	case ir.SampleCube:
		walkExprRefs(value.Dir, visit)
	case ir.SampleCubeLevel:
		walkExprRefs(value.Dir, visit)
		walkExprRefs(value.LOD, visit)
	case ir.SampleGrad:
		walkExprRefs(value.UV, visit)
		walkExprRefs(value.DX, visit)
		walkExprRefs(value.DY, visit)
	case ir.SceneSample:
		walkExprRefs(value.UV, visit)
	case ir.SceneSampleLevel:
		walkExprRefs(value.UV, visit)
		walkExprRefs(value.LOD, visit)
	case ir.Conditional:
		walkExprRefs(value.Cond, visit)
		walkExprRefs(value.Then, visit)
		walkExprRefs(value.Alt, visit)
	case ir.StateSampleUV:
		walkExprRefs(value.UV, visit)
	}
}
