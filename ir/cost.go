package ir

// StageCost contains static operation counts for one IR stage. These counts are
// the number of corresponding nodes in the IR, not an estimate of dynamically
// executed work: both sides of a branch are counted, and a loop body is counted
// once regardless of its runtime iteration count.
type StageCost struct {
	ALUOps                  int `json:"alu_ops"`
	BuiltinCalls            int `json:"builtin_calls"`
	TextureFetches          int `json:"texture_fetches"`
	Branches                int `json:"branches"`
	Loops                   int `json:"loops"`
	EstimatedPeakLiveValues int `json:"estimated_peak_live_values"`
}

// CostReport is a static cost ledger for an IR module. Binding counts count
// declared interface slots (one per IR binding, regardless of array length).
// ResourceBindings is the total of texture bindings and resource-array
// bindings; ResourceArrayBindings and TextureBindings break that total down.
type CostReport struct {
	UniformBindings       int        `json:"uniform_bindings"`
	ArrayUniformBindings  int        `json:"array_uniform_bindings"`
	TextureBindings       int        `json:"texture_bindings"`
	ResourceArrayBindings int        `json:"resource_array_bindings"`
	ResourceBindings      int        `json:"resource_bindings"`
	Vertex                StageCost  `json:"vertex"`
	Fragment              StageCost  `json:"fragment"`
	Specular              *StageCost `json:"specular,omitempty"`
}

// AnalyzeCost computes static operation counts and interface binding counts for
// m. ALUOps counts binary and unary operator nodes; BuiltinCalls counts Call
// nodes; TextureFetches counts texture/state reads (including explicit loads).
// EstimatedPeakLiveValues is a deliberately rough expression-temporary and
// in-scope-local estimate, not backend register allocation or liveness data.
func AnalyzeCost(m Module) CostReport {
	report := CostReport{
		UniformBindings:       len(m.Uniforms),
		ArrayUniformBindings:  len(m.ArrayUniforms),
		TextureBindings:       len(m.Textures),
		ResourceArrayBindings: len(m.ResourceArrays),
		ResourceBindings:      len(m.Textures) + len(m.ResourceArrays),
		Vertex:                analyzeStageCost(m.Vertex),
		Fragment:              analyzeStageCost(m.Fragment),
	}
	if m.Specular != nil {
		stage := analyzeStageCost(*m.Specular)
		report.Specular = &stage
	}
	return report
}

func analyzeStageCost(stage Stage) StageCost {
	var cost StageCost
	_, peak := analyzeCostBlock(stage.Body, 0, &cost)
	if outputPeak := estimateExprLiveValues(stage.Output); outputPeak > 0 {
		if outputPeak += countLocals(stage.Body); outputPeak > peak {
			peak = outputPeak
		}
	}
	cost.EstimatedPeakLiveValues = peak
	countCostExpr(stage.Output, &cost)
	return cost
}

// analyzeCostBlock returns the number of locals still in scope after the block
// and the maximum estimated live-value count observed in it. Nested branches
// are treated as scopes; loop initializer variables are live only in the loop.
func analyzeCostBlock(body []Stmt, locals int, cost *StageCost) (int, int) {
	peak := locals
	for _, stmt := range body {
		if stmt.CF == nil {
			countCostExpr(stmt.Value, cost)
			if n := locals + estimateExprLiveValues(stmt.Value); n > peak {
				peak = n
			}
			if stmt.Target != "" {
				locals++
				if locals > peak {
					peak = locals
				}
			}
			continue
		}

		if _, ok := stmt.CF.(IfCF); ok {
			cost.Branches++
		}
		if _, ok := stmt.CF.(ForCF); ok {
			cost.Loops++
		}
		if array, ok := stmt.CF.(VarArrayCF); ok && array.Target != "" {
			locals++
			if locals > peak {
				peak = locals
			}
		}

		exprLocals := locals
		if _, ok := stmt.CF.(ForCF); ok {
			for i, expr := range stmt.CF.exprs() {
				countCostExpr(expr, cost)
				live := exprLocals
				if i > 0 {
					live++ // the loop initializer's value names the loop variable
				}
				if n := live + estimateExprLiveValues(expr); n > peak {
					peak = n
				}
			}
		} else {
			for _, expr := range stmt.CF.exprs() {
				countCostExpr(expr, cost)
				if n := exprLocals + estimateExprLiveValues(expr); n > peak {
					peak = n
				}
			}
		}

		childLocals := locals
		if _, ok := stmt.CF.(ForCF); ok {
			childLocals++
		}
		for _, child := range stmt.CF.nestedStmts() {
			childPeak, _ := analyzeCostBlock(child, childLocals, cost)
			if childPeak > peak {
				peak = childPeak
			}
		}
	}
	return locals, peak
}

func countCostExpr(expr Expr, cost *StageCost) {
	if expr == nil {
		return
	}
	switch expr.(type) {
	case Binary, Unary:
		cost.ALUOps++
	case Call:
		cost.BuiltinCalls++
	case Sample, SampleLevel, SampleDepth, SampleCube, SampleCubeLevel, SampleGrad,
		SceneSample, SceneSampleLevel, StateSample, StateSampleUV, Load:
		cost.TextureFetches++
	case Conditional:
		cost.Branches++
	}
	for _, child := range expr.children() {
		countCostExpr(child, cost)
	}
}

// estimateExprLiveValues estimates the peak number of expression values that
// must coexist while evaluating a node's children left-to-right. Named locals
// are added by analyzeCostBlock. This is intentionally a conservative heuristic
// and does not model backend lowering or actual register allocation.
func estimateExprLiveValues(expr Expr) int {
	if expr == nil {
		return 0
	}
	peak := 1 // the expression's result
	for i, child := range expr.children() {
		if n := i + estimateExprLiveValues(child); n > peak {
			peak = n
		}
	}
	return peak
}

// countLocals counts declarations retained through a stage body for the final
// output estimate. Declarations inside nested blocks are intentionally omitted
// because their scopes have ended by the time the stage output is evaluated.
func countLocals(body []Stmt) int {
	locals := 0
	for _, stmt := range body {
		if stmt.CF == nil {
			if stmt.Target != "" {
				locals++
			}
			continue
		}
		switch cf := stmt.CF.(type) {
		case VarArrayCF:
			if cf.Target != "" {
				locals++
			}
		case ForCF:
			// The initializer's variable is scoped to the loop.
		}
	}
	return locals
}
