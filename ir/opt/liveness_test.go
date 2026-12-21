package opt

import (
	"testing"

	"m31labs.dev/selena/ir"
)

func TestAnalyzeLivenessIntervalsAndRegisterPressure(t *testing.T) {
	module := ir.Module{
		Vertex: ir.Stage{Body: []ir.Stmt{
			{Target: "v", Type: ir.Vec4, Value: ir.Construct{Type: ir.Vec4, Args: []ir.Expr{ir.Lit{}, ir.Lit{}, ir.Lit{}, ir.Lit{}}}},
			{Target: "m", Type: ir.Mat4, Value: ir.Lit{}},
			{Target: "h", Type: ir.Half4, Value: ir.Ref{Name: "m"}},
			{Target: "f", Type: ir.Float, Value: ir.Lit{}},
		}, Output: ir.Ref{Name: "v"}},
		Fragment: ir.Stage{},
	}
	report := AnalyzeLiveness(module)
	if len(report.Stages) != 2 || report.Stages[0].Name != "vertex" {
		t.Fatalf("unexpected stage reports: %+v", report.Stages)
	}
	vertex := report.Stages[0]
	want := map[string]LiveInterval{
		"v": {Name: "v", Type: ir.Vec4, DefIndex: 0, LastUseIndex: 4, RegisterLanes: 4},
		"m": {Name: "m", Type: ir.Mat4, DefIndex: 1, LastUseIndex: 2, RegisterLanes: 16},
		"h": {Name: "h", Type: ir.Half4, DefIndex: 2, LastUseIndex: 2, RegisterLanes: 2},
		"f": {Name: "f", Type: ir.Float, DefIndex: 3, LastUseIndex: 3, RegisterLanes: 1},
	}
	if len(vertex.Intervals) != len(want) {
		t.Fatalf("got %d intervals, want %d: %+v", len(vertex.Intervals), len(want), vertex.Intervals)
	}
	for _, interval := range vertex.Intervals {
		if expected, ok := want[interval.Name]; !ok || interval != expected {
			t.Errorf("interval = %+v, want %+v", interval, expected)
		}
	}
	if vertex.PeakRegisterPressure != 22 || vertex.PeakStatement != 2 {
		t.Errorf("peak pressure = %d lanes at %d, want 22 at 2", vertex.PeakRegisterPressure, vertex.PeakStatement)
	}
	if len(vertex.RematerializationCandidates) != 1 || vertex.RematerializationCandidates[0].Name != "v" {
		t.Fatalf("unexpected rematerialization candidates: %+v", vertex.RematerializationCandidates)
	}
}

func TestAnalyzeLivenessTraversesControlFlowAndSpecularStage(t *testing.T) {
	module := ir.Module{
		Vertex: ir.Stage{
			Body: []ir.Stmt{
				{Target: "seed", Type: ir.Half, Value: ir.Lit{}},
				{CF: ir.IfCF{
					Cond: ir.Ref{Name: "seed"},
					Then: []ir.Stmt{{Target: "inside", Type: ir.Vec2, Value: ir.Unary{Op: "-", E: ir.Ref{Name: "seed"}}}},
				}},
			},
			Output: ir.Ref{Name: "inside"},
		},
		Specular: &ir.Stage{Body: []ir.Stmt{{Target: "s", Type: ir.Half3, Value: ir.Lit{}}}},
	}
	report := AnalyzeLiveness(module)
	if len(report.Stages) != 3 || report.Stages[2].Name != "specular" {
		t.Fatalf("specular stage missing from report: %+v", report.Stages)
	}
	vertex := report.Stages[0]
	got := map[string]LiveInterval{}
	for _, interval := range vertex.Intervals {
		got[interval.Name] = interval
	}
	if got["seed"].LastUseIndex != 2 || got["inside"].DefIndex != 2 || got["inside"].LastUseIndex != 3 {
		t.Fatalf("control-flow/output references not tracked: %+v", vertex.Intervals)
	}
	if report.Stages[2].Intervals[0].RegisterLanes != 2 {
		t.Errorf("half3 pressure weight = %d, want 2", report.Stages[2].Intervals[0].RegisterLanes)
	}
}

func TestAnalyzeLivenessDoesNotRecommendMutableValuesForRematerialization(t *testing.T) {
	module := ir.Module{Vertex: ir.Stage{
		Body: []ir.Stmt{
			{Target: "mutable", Type: ir.Float, Mutable: true, Value: ir.Lit{}},
			{Target: "derived", Type: ir.Float, Value: ir.Ref{Name: "mutable"}},
			{Target: "gap1", Type: ir.Float, Value: ir.Lit{}},
			{Target: "gap2", Type: ir.Float, Value: ir.Lit{}},
			{Target: "gap3", Type: ir.Float, Value: ir.Lit{}},
		},
		Output: ir.Ref{Name: "derived"},
	}}
	stage := AnalyzeLiveness(module).Stages[0]
	if len(stage.RematerializationCandidates) != 0 {
		t.Fatalf("mutable dependency produced rematerialization candidates: %+v", stage.RematerializationCandidates)
	}
}
