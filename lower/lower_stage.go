package lower

import (
	"fmt"

	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
)

// LowerStage lowers one compute, task, or mesh shader descriptor and its HIR
// body into the backend-neutral IR stage representation.
func LowerStage(spec hir.StageSpec) (ir.StageModule, error) {
	if err := spec.Validate(); err != nil {
		return ir.StageModule{}, fmt.Errorf("stage %q: %w", spec.Name, err)
	}

	kind, ok := lowerStageKind(spec.Kind)
	if !ok {
		return ir.StageModule{}, fmt.Errorf("unsupported programmable stage kind %q", spec.Kind)
	}
	mod := ir.StageModule{
		Name:          spec.Name,
		Kind:          kind,
		WorkgroupSize: spec.WorkgroupSize,
		Body:          ir.Stage{},
	}
	for _, buffer := range spec.StorageBuffers {
		t, ok := stageTypeToIR(buffer.Type)
		if !ok {
			return ir.StageModule{}, fmt.Errorf("storage buffer %q has unsupported type %q", buffer.Name, buffer.Type)
		}
		mod.StorageBuffers = append(mod.StorageBuffers, ir.StorageBuffer{
			Name: buffer.Name, Group: buffer.Group, Binding: buffer.Binding,
			Type: t, Access: ir.StorageAccess(buffer.Access),
		})
	}
	for _, shared := range spec.WorkgroupShared {
		t, ok := stageTypeToIR(shared.Type)
		if !ok {
			return ir.StageModule{}, fmt.Errorf("workgroup shared %q has unsupported type %q", shared.Name, shared.Type)
		}
		mod.WorkgroupShared = append(mod.WorkgroupShared, ir.WorkgroupShared{
			Name: shared.Name, Type: t, Count: shared.Count,
		})
	}
	if spec.TaskPayload != nil {
		payload := &ir.TaskPayload{Fields: make([]ir.PayloadField, 0, len(spec.TaskPayload.Fields))}
		if spec.TaskPayload.Type != "" {
			var ok bool
			payload.Type, ok = stageTypeToIR(spec.TaskPayload.Type)
			if !ok {
				return ir.StageModule{}, fmt.Errorf("task payload has unsupported type %q", spec.TaskPayload.Type)
			}
		}
		for _, field := range spec.TaskPayload.Fields {
			t, ok := stageTypeToIR(field.Type)
			if !ok {
				return ir.StageModule{}, fmt.Errorf("task payload field %q has unsupported type %q", field.Name, field.Type)
			}
			payload.Fields = append(payload.Fields, ir.PayloadField{Name: field.Name, Type: t})
		}
		mod.TaskPayload = payload
	}
	if spec.MeshOutput != nil {
		output := *spec.MeshOutput
		mod.MeshOutput = &ir.MeshOutput{
			Topology: ir.MeshTopology(output.Topology), MaxVertices: output.MaxVertices,
			MaxPrimitives: output.MaxPrimitives,
		}
	}

	reserved := make(map[string]string, len(spec.StorageBuffers)+len(spec.WorkgroupShared))
	for _, buffer := range spec.StorageBuffers {
		reserved[buffer.Name] = "storage buffer"
	}
	for _, shared := range spec.WorkgroupShared {
		reserved[shared.Name] = "workgroup shared storage"
	}
	stage, err := lowerStageBody(spec.Body, reserved)
	if err != nil {
		return ir.StageModule{}, fmt.Errorf("stage %q body: %w", spec.Name, err)
	}
	mod.Body = stage
	return mod, nil
}

func lowerStageKind(kind hir.Kind) (ir.Kind, bool) {
	switch kind {
	case hir.KindCompute:
		return ir.KindCompute, true
	case hir.KindTask:
		return ir.KindTask, true
	case hir.KindMeshShader:
		return ir.KindMeshShader, true
	default:
		return "", false
	}
}

func stageTypeToIR(t hir.Type) (ir.Type, bool) {
	if t == hir.Bool {
		return ir.Bool, true
	}
	return hirToIRType(t)
}

func lowerStageBody(body hir.Func, reserved map[string]string) (ir.Stage, error) {
	tp := &typer{
		paramKind:     map[string]hir.Type{},
		locals:        map[string]ir.Type{},
		mutableLocals: map[string]bool{},
		arrayLocals:   map[string]arrayInfo{},
		paramArrays:   map[string]arrayInfo{},
	}
	rs := &resolver{
		paramKind: map[string]hir.Type{},
		uniformOf: map[string]string{},
		varyingOf: map[string]string{},
		tp:        tp,
	}
	lc := &lowerCtx{
		reserved:    reserved,
		rs:          rs,
		tp:          tp,
		localKind:   "stage local",
		allowReturn: true,
	}
	statements, err := lc.lowerStmts(body.Body)
	if err != nil {
		return ir.Stage{}, err
	}
	stage := ir.Stage{Body: statements}
	if body.Result != nil {
		if body.Returns != "" {
			want, ok := stageTypeToIR(body.Returns)
			if !ok {
				return ir.Stage{}, fmt.Errorf("unsupported result type %q", body.Returns)
			}
			got, err := tp.typeOf(body.Result)
			if err != nil {
				return ir.Stage{}, fmt.Errorf("result: %w", err)
			}
			if got != want {
				return ir.Stage{}, fmt.Errorf("result has type %s, want %s", got, want)
			}
		}
		output, err := rs.expr(body.Result)
		if err != nil {
			return ir.Stage{}, fmt.Errorf("result: %w", err)
		}
		stage.Output = output
	} else if body.Returns != "" {
		return ir.Stage{}, fmt.Errorf("return type %q requires a result expression", body.Returns)
	}
	return stage, nil
}
