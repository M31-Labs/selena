package selena

import (
	"container/list"
	"crypto/sha256"
	"fmt"
	"reflect"
	"runtime"
	"sync"

	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/emit/gles"
	"m31labs.dev/selena/emit/glsl"
	"m31labs.dev/selena/emit/metal"
	"m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/ir/opt"
	"m31labs.dev/selena/lower"
	"m31labs.dev/selena/parse"
	"m31labs.dev/selena/result"
)

// The compile-result types are defined in package result, which does not
// import the compiler, so hosts that only read compile output can avoid
// linking it. The names below are aliases, constants and a forwarding function:
// existing code that uses them compiles unchanged, and values pass between
// the two packages without conversion.

// Target is one shader backend Selena can emit. It is an alias of
// result.Target.
type Target = result.Target

const (
	TargetWGSL  = result.TargetWGSL
	TargetGLSL  = result.TargetGLSL
	TargetMetal = result.TargetMetal
	TargetGLES  = result.TargetGLES
)

// AllTargets returns Selena's default backend set in deterministic order. It
// forwards to result.AllTargets.
func AllTargets() []Target { return result.AllTargets() }

// CompileOptions controls material selection and shader emission: Material
// names the material to compile (the last one when empty), Targets lists the
// backends to emit (all of them when nil, none when empty), and SpecularMRT adds
// the optional color/specular fragment variant. It is an alias of
// result.CompileOptions, which documents each field.
type CompileOptions = result.CompileOptions

// FragmentArtifact is an additive fragment variant. WGSL/Metal carry the full
// module in Source; GLSL/GLES carry Fragment and reuse Artifact.Vertex. It is an
// alias of result.FragmentArtifact.
type FragmentArtifact = result.FragmentArtifact

// Artifact is the emitted shader source for one target. WGSL and Metal use
// Source. GLSL and GLES use Vertex and Fragment. It is an alias of
// result.Artifact.
type Artifact = result.Artifact

// Result contains the useful artifacts from a Selena compile: parsed HIR,
// selected material, lowered IR, host binding layout, and emitted shader source.
// It is an alias of result.Result, which also defines the Artifact method that
// finds the artifact for one target.
type Result = result.Result

// Compile parses source, selects a material, lowers it, and emits requested
// shader targets.
func Compile(source []byte, opts CompileOptions) (Result, error) {
	p, err := cachedProgram(source)
	if err != nil {
		return Result{}, compileError(err)
	}
	return CompileProgram(p, opts)
}

// CompileMaterial compiles a named material from an already parsed program.
func CompileMaterial(p hir.Program, name string, opts CompileOptions) (Result, error) {
	if name == "" {
		return Result{}, fmt.Errorf("material name is required")
	}
	opts.Material = name
	return CompileProgram(p, opts)
}

// CompileProgram selects, lowers, and emits one material from p.
func CompileProgram(p hir.Program, opts CompileOptions) (Result, error) {
	idx, err := selectMaterial(p, opts.Material)
	if err != nil {
		return Result{}, compileError(err)
	}
	mod, layout, err := lower.LowerProgramAdaptive(p, idx, opts.Optimize)
	if err != nil {
		return Result{}, compileError(fmt.Errorf("lower %s: %w", p.Materials[idx].Name, err))
	}
	if err := placeInstanceAttributes(&mod, &layout, opts.FirstInstanceLocation); err != nil {
		return Result{}, compileError(err)
	}
	if opts.Optimize {
		mod = opt.Optimize(mod)
		layout.Requires = lower.HostRequirements(mod)
	}
	meshMRT := opts.SpecularMRT && (mod.Kind == "" || mod.Kind == ir.KindMesh)
	if opts.SpecularMRT && len(mod.FragmentOutputs) > 0 {
		return Result{}, compileError(fmt.Errorf("named fragment outputs cannot be combined with SpecularMRT"))
	}
	if meshMRT {
		layout.EntryPoints.FragmentSpecular = "fragmentMainSpecular"
		layout.SpecularOutput = &bindings.SpecularOutput{Semantic: "specular", Location: 1, Type: "vec4", ColorSpace: "linear", Authored: mod.Specular != nil, GLExtensions: []string{"WEBGL_draw_buffers"}}
	}
	targets := opts.Targets
	if targets == nil && mod.Kind == ir.KindSurface {
		// Surface hooks exist for the WebGPU and WebGL 2 hosts only.
		targets = []Target{TargetWGSL, TargetGLES}
	}
	if targets == nil && len(ir.GLSLInstancingUnsupported(mod)) > 0 {
		// A material that needs gl_InstanceID, integer vertex attributes or bit
		// operators has no GLSL ES 1.00 form. Leave that target out of the
		// default set; asking for it by name still reports why it cannot be built.
		targets = withoutTarget(AllTargets(), TargetGLSL)
	}
	if targets == nil && ir.GLSLFragmentOutputsUnsupported(mod) != "" {
		targets = withoutTarget(AllTargets(), TargetGLSL)
	}
	artifacts, err := emitArtifacts(mod, targets)
	if err != nil {
		return Result{}, compileError(err)
	}
	if meshMRT {
		variant := mod
		variant.SpecularMRT = true
		for i := range artifacts {
			a, err := emitArtifact(variant, artifacts[i].Target)
			if err != nil {
				return Result{}, compileError(err)
			}
			artifacts[i].SpecularMRT = &FragmentArtifact{Source: a.Source, Fragment: a.Fragment}
		}
	}
	return Result{
		Program:   p,
		Material:  p.Materials[idx],
		Module:    mod,
		Layout:    layout,
		Artifacts: artifacts,
	}, nil
}

func selectMaterial(p hir.Program, name string) (int, error) {
	if len(p.Materials) == 0 {
		return 0, fmt.Errorf("no material declared")
	}
	if name == "" {
		return len(p.Materials) - 1, nil
	}
	found := -1
	for i, m := range p.Materials {
		if m.Name != name {
			continue
		}
		if found >= 0 {
			return 0, fmt.Errorf("material %q is declared more than once", name)
		}
		found = i
	}
	if found < 0 {
		return 0, fmt.Errorf("material %q not found", name)
	}
	return found, nil
}

func compileTargets(targets []Target) []Target {
	if targets != nil {
		return targets
	}
	return AllTargets()
}

func emitArtifacts(mod ir.Module, targets []Target) ([]Artifact, error) {
	targets = compileTargets(targets)
	seen := map[Target]bool{}
	for _, target := range targets {
		if seen[target] {
			return nil, fmt.Errorf("target %q requested more than once", target)
		}
		seen[target] = true
	}
	artifacts := make([]Artifact, len(targets))
	errs := make([]error, len(targets))
	workers := runtime.GOMAXPROCS(0)
	if workers > 4 {
		workers = 4
	}
	if workers > len(targets) {
		workers = len(targets)
	}
	var wg sync.WaitGroup
	jobs := make(chan int)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range jobs {
				artifacts[index], errs[index] = emitArtifact(mod, targets[index])
			}
		}()
	}
	for i := range targets {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return artifacts, nil
}

const parsedProgramCacheCapacity = 64

type parsedProgramEntry struct {
	hash    [32]byte
	program hir.Program
}

var parsedProgramCache = struct {
	sync.Mutex
	lru   *list.List
	items map[[32]byte]*list.Element
}{lru: list.New(), items: make(map[[32]byte]*list.Element)}

// cachedProgram returns an independent copy so callers cannot mutate the
// immutable AST retained by the bounded cache.
func cachedProgram(source []byte) (hir.Program, error) {
	hash := sha256.Sum256(source)
	parsedProgramCache.Lock()
	if element := parsedProgramCache.items[hash]; element != nil {
		parsedProgramCache.lru.MoveToFront(element)
		program := cloneHIR(element.Value.(*parsedProgramEntry).program)
		parsedProgramCache.Unlock()
		return program, nil
	}
	parsedProgramCache.Unlock()

	program, err := parse.Program(source)
	if err != nil {
		return hir.Program{}, err
	}
	parsedProgramCache.Lock()
	if element := parsedProgramCache.items[hash]; element != nil {
		parsedProgramCache.lru.MoveToFront(element)
		program = cloneHIR(element.Value.(*parsedProgramEntry).program)
	} else {
		entry := &parsedProgramEntry{hash: hash, program: cloneHIR(program)}
		parsedProgramCache.items[hash] = parsedProgramCache.lru.PushFront(entry)
		if parsedProgramCache.lru.Len() > parsedProgramCacheCapacity {
			oldest := parsedProgramCache.lru.Back()
			delete(parsedProgramCache.items, oldest.Value.(*parsedProgramEntry).hash)
			parsedProgramCache.lru.Remove(oldest)
		}
	}
	parsedProgramCache.Unlock()
	return program, nil
}

func cloneHIR(program hir.Program) hir.Program {
	return cloneReflect(reflect.ValueOf(program)).Interface().(hir.Program)
}

// cloneReflect copies the exported AST tree recursively; private marker fields
// are copied as-is and are not exposed for caller mutation.
func cloneReflect(value reflect.Value) reflect.Value {
	if !value.IsValid() {
		return value
	}
	switch value.Kind() {
	case reflect.Interface:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		copy := reflect.New(value.Type()).Elem()
		copy.Set(cloneReflect(value.Elem()))
		return copy
	case reflect.Pointer:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		copy := reflect.New(value.Type().Elem())
		copy.Elem().Set(cloneReflect(value.Elem()))
		return copy
	case reflect.Slice:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		copy := reflect.MakeSlice(value.Type(), value.Len(), value.Len())
		for i := 0; i < value.Len(); i++ {
			copy.Index(i).Set(cloneReflect(value.Index(i)))
		}
		return copy
	case reflect.Array:
		copy := reflect.New(value.Type()).Elem()
		for i := 0; i < value.Len(); i++ {
			copy.Index(i).Set(cloneReflect(value.Index(i)))
		}
		return copy
	case reflect.Map:
		if value.IsNil() {
			return reflect.Zero(value.Type())
		}
		copy := reflect.MakeMapWithSize(value.Type(), value.Len())
		iter := value.MapRange()
		for iter.Next() {
			copy.SetMapIndex(cloneReflect(iter.Key()), cloneReflect(iter.Value()))
		}
		return copy
	case reflect.Struct:
		copy := reflect.New(value.Type()).Elem()
		copy.Set(value)
		for i := 0; i < value.NumField(); i++ {
			if copy.Field(i).CanSet() && value.Field(i).CanInterface() {
				copy.Field(i).Set(cloneReflect(value.Field(i)))
			}
		}
		return copy
	default:
		return value
	}
}

func emitArtifact(mod ir.Module, target Target) (Artifact, error) {
	switch target {
	case TargetWGSL:
		src, err := wgsl.Emit(mod)
		if err != nil {
			return Artifact{}, fmt.Errorf("emit wgsl: %w", err)
		}
		if mod.Kind == ir.KindSurface && mod.SurfaceHasDisplace {
			vsrc, err := wgsl.EmitSurfaceVertex(mod)
			if err != nil {
				return Artifact{}, fmt.Errorf("emit wgsl: %w", err)
			}
			return Artifact{Target: target, Source: src, Vertex: vsrc}, nil
		}
		return Artifact{Target: target, Source: src}, nil
	case TargetMetal:
		src, err := metal.Emit(mod)
		if err != nil {
			return Artifact{}, fmt.Errorf("emit metal: %w", err)
		}
		return Artifact{Target: target, Source: src}, nil
	case TargetGLSL:
		vertex, fragment, err := glsl.Emit(mod)
		if err != nil {
			return Artifact{}, fmt.Errorf("emit glsl: %w", err)
		}
		return Artifact{Target: target, Vertex: vertex, Fragment: fragment}, nil
	case TargetGLES:
		vertex, fragment, err := gles.Emit(mod)
		if err != nil {
			return Artifact{}, fmt.Errorf("emit gles: %w", err)
		}
		return Artifact{Target: target, Vertex: vertex, Fragment: fragment}, nil
	default:
		return Artifact{}, fmt.Errorf("unknown target %q", target)
	}
}

func withoutTarget(targets []Target, drop Target) []Target {
	out := make([]Target, 0, len(targets))
	for _, t := range targets {
		if t != drop {
			out = append(out, t)
		}
	}
	return out
}
