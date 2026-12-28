package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"sort"
	"strings"
	"time"

	prismvalidate "m31labs.dev/prism/validate"

	"m31labs.dev/selena"
	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/compute"
	computeir "m31labs.dev/selena/compute/ir"
	glesemit "m31labs.dev/selena/emit/gles"
	wgslemit "m31labs.dev/selena/emit/wgsl"
	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/materiallib"
	"m31labs.dev/selena/mslcheck"
	"m31labs.dev/selena/pipeline"
	"m31labs.dev/selena/wgslcheck"
)

type graphReport struct {
	GraphVersion int            `json:"graph_version"`
	SourcePath   string         `json:"source_path,omitempty"`
	Material     string         `json:"material,omitempty"`
	Counts       graphCounts    `json:"counts"`
	HIR          hirSnapshot    `json:"hir,omitzero"`
	IR           irSnapshot     `json:"ir,omitzero"`
	Layout       any            `json:"layout,omitempty"`
	Artifacts    []artifactInfo `json:"artifacts,omitempty"`
	Compute      *computeReport `json:"compute,omitempty"`
}

// A compute module has its own binding space independent of the material.
type computeReport struct {
	Kernels  []kernelInfo     `json:"kernels"`
	Bindings []computeBinding `json:"bindings,omitempty"`
}

type kernelInfo struct {
	Name          string `json:"name"`
	WorkgroupSize [3]int `json:"workgroup_size"`
}

type computeBinding struct {
	Name    string                 `json:"name"`
	Group   int                    `json:"group"`
	Binding int                    `json:"binding"`
	Space   computeir.AddressSpace `json:"space"`
	Access  computeir.Access       `json:"access,omitempty"`
}

func snapshotCompute(mod *computeir.Module) *computeReport {
	report := &computeReport{}
	for _, k := range mod.Kernels {
		report.Kernels = append(report.Kernels, kernelInfo{Name: k.Name, WorkgroupSize: k.WorkgroupSize})
	}
	for _, b := range mod.Bindings {
		report.Bindings = append(report.Bindings, computeBinding{
			Name: b.Name, Group: b.Group, Binding: b.Binding, Space: b.Space, Access: b.Access,
		})
	}
	return report
}

type graphCounts struct {
	Functions  int `json:"functions"`
	Materials  int `json:"materials"`
	Uniforms   int `json:"uniforms"`
	Attributes int `json:"attributes"`
	Varyings   int `json:"varyings"`
	Textures   int `json:"textures"`
	Artifacts  int `json:"artifacts"`
	Kernels    int `json:"kernels,omitempty"`
}

type hirSnapshot struct {
	Functions []string `json:"functions,omitempty"`
	Materials []string `json:"materials,omitempty"`
	Selected  string   `json:"selected"`
	Extends   string   `json:"extends,omitempty"`
	Params    []string `json:"params,omitempty"`
}

type irSnapshot struct {
	Name       string        `json:"name"`
	Uniforms   []binding     `json:"uniforms,omitempty"`
	Attributes []binding     `json:"attributes,omitempty"`
	Varyings   []binding     `json:"varyings,omitempty"`
	Textures   []string      `json:"textures,omitempty"`
	Cost       ir.CostReport `json:"cost"`
	Vertex     stageInfo     `json:"vertex"`
	Fragment   stageInfo     `json:"fragment"`
}

type binding struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type stageInfo struct {
	Statements int    `json:"statements"`
	Output     string `json:"output"`
}

type artifactInfo struct {
	Target        selena.Target `json:"target"`
	SourceBytes   int           `json:"source_bytes,omitempty"`
	VertexBytes   int           `json:"vertex_bytes,omitempty"`
	FragmentBytes int           `json:"fragment_bytes,omitempty"`
}

// Keep both original bytes and compiled stages. Bundles need the complete
// input, even when only one stage is selected for inspection.
func resolvePipelineInput(file string, opts selena.CompileOptions, modules []materiallib.Module) (resolvedProgram, pipeline.Program, error) {
	if !strings.HasSuffix(file, ".sel") && !strings.HasSuffix(file, ".elio") && !strings.HasSuffix(file, ".sel.json") {
		prog, res, err := compileResolvedOptions(file, opts, modules)
		return prog, pipeline.Program{Material: &res}, err
	}
	src, err := os.ReadFile(file)
	if err != nil {
		return resolvedProgram{}, pipeline.Program{}, err
	}
	p, err := pipeline.Compile(src, pipeline.Options{File: file, Material: opts, Modules: modules})
	if err != nil {
		return resolvedProgram{}, pipeline.Program{}, attachSource(file, src, err)
	}
	return resolvedProgram{File: file, Source: src}, p, nil
}

func graph(args []string, modules []materiallib.Module) error {
	fs := flag.NewFlagSet("graph", flag.ContinueOnError)
	format := fs.String("format", "json", "output format: json or dot")
	if err := fs.Parse(args); err != nil {
		return err
	}
	file, material, err := parseInputMaterial(fs.Args(), "selena graph [--format json|dot] <file.sel|file.elio|file.sel.json> [material]")
	if err != nil {
		return err
	}
	prog, p, err := resolvePipelineInput(file, selena.CompileOptions{Material: material}, modules)
	if err != nil {
		return err
	}
	report := newGraphReport(prog, p)
	switch *format {
	case "json":
		return writeJSON(os.Stdout, report)
	case "dot":
		fmt.Print(graphDOT(report))
		return nil
	default:
		return fmt.Errorf("unsupported graph format %q", *format)
	}
}

func newGraphReport(prog resolvedProgram, p pipeline.Program) graphReport {
	report := graphReport{GraphVersion: 1, SourcePath: prog.File}
	if p.Compute != nil {
		report.Compute = snapshotCompute(p.Compute)
		report.Counts.Kernels = len(p.Compute.Kernels)
	}
	if p.Material == nil {
		return report
	}
	res := p.Material
	report.Material = res.Material.Name
	report.Layout = res.Layout
	report.Counts.Functions = len(res.Program.Funcs)
	report.Counts.Materials = len(res.Program.Materials)
	report.Counts.Uniforms = len(res.Module.Uniforms)
	report.Counts.Attributes = len(res.Module.Attributes)
	report.Counts.Varyings = len(res.Module.Varyings)
	report.Counts.Textures = len(res.Module.Textures)
	report.Counts.Artifacts = len(res.Artifacts)
	for _, fn := range res.Program.Funcs {
		report.HIR.Functions = append(report.HIR.Functions, fn.Name)
	}
	for _, mat := range res.Program.Materials {
		report.HIR.Materials = append(report.HIR.Materials, mat.Name)
	}
	report.HIR.Selected = res.Material.Name
	report.HIR.Extends = res.Material.Extends
	for _, param := range res.Material.Params {
		report.HIR.Params = append(report.HIR.Params, param.Name+":"+string(param.Type))
	}
	report.IR = snapshotIR(res.Module)
	for _, artifact := range res.Artifacts {
		report.Artifacts = append(report.Artifacts, artifactSummary(artifact))
	}
	return report
}

func snapshotIR(mod ir.Module) irSnapshot {
	out := irSnapshot{
		Name:     mod.Name,
		Cost:     ir.AnalyzeCost(mod),
		Vertex:   stageInfo{Statements: len(mod.Vertex.Body), Output: fmt.Sprintf("%T", mod.Vertex.Output)},
		Fragment: stageInfo{Statements: len(mod.Fragment.Body), Output: fmt.Sprintf("%T", mod.Fragment.Output)},
	}
	out.Uniforms = snapshotBindings(mod.Uniforms)
	out.Attributes = snapshotBindings(mod.Attributes)
	out.Varyings = snapshotBindings(mod.Varyings)
	for _, texture := range mod.Textures {
		out.Textures = append(out.Textures, texture.Name)
	}
	return out
}

func snapshotBindings(in []ir.Binding) []binding {
	out := make([]binding, 0, len(in))
	for _, b := range in {
		out = append(out, binding{Name: b.Name, Type: string(b.Type)})
	}
	return out
}

func artifactSummary(a selena.Artifact) artifactInfo {
	return artifactInfo{
		Target:        a.Target,
		SourceBytes:   len(a.Source),
		VertexBytes:   len(a.Vertex),
		FragmentBytes: len(a.Fragment),
	}
}

func graphDOT(report graphReport) string {
	var b strings.Builder
	name := report.Material
	if name == "" {
		name = "Compute"
	}
	fmt.Fprintf(&b, "digraph %s {\n", sanitizeIdent(name))
	if c := report.Compute; c != nil {
		b.WriteString("  compute [label=\"compute\", shape=box];\n")
		for i, k := range c.Kernels {
			size := k.WorkgroupSize
			label := fmt.Sprintf("%s\nworkgroup %d x %d x %d", k.Name, size[0], size[1], size[2])
			fmt.Fprintf(&b, "  kernel_%d [label=%q, shape=component];\n  compute -> kernel_%d;\n", i, label, i)
		}
		for i, r := range c.Bindings {
			mode := strings.TrimSpace(string(r.Space) + " " + string(r.Access))
			label := fmt.Sprintf("%s\n%s, group %d binding %d", r.Name, mode, r.Group, r.Binding)
			fmt.Fprintf(&b, "  binding_%d [label=%q, shape=note];\n  compute -> binding_%d;\n", i, label, i)
		}
	}
	if report.Material != "" {
		b.WriteString("  material [label=\"material\", shape=box];\n")
		for _, stage := range []string{"vertex", "fragment"} {
			fmt.Fprintf(&b, "  %s [label=%q, shape=component];\n", stage, stage)
			fmt.Fprintf(&b, "  material -> %s;\n", stage)
		}
		for _, artifact := range report.Artifacts {
			target := sanitizeIdent(string(artifact.Target))
			fmt.Fprintf(&b, "  target_%s [label=%q, shape=note];\n", target, string(artifact.Target))
			fmt.Fprintf(&b, "  material -> target_%s;\n", target)
		}
	}
	b.WriteString("}\n")
	return b.String()
}

type shaderManifest struct {
	ManifestVersion int           `json:"manifest_version"`
	CreatedAt       string        `json:"created_at,omitempty"`
	SourcePath      string        `json:"source_path,omitempty"`
	Material        string        `json:"material"`
	Targets         []string      `json:"targets"`
	SourceCount     int           `json:"source_count"`
	Sources         []shaderEntry `json:"sources"`
}

type shaderEntry struct {
	Target      selena.Target     `json:"target"`
	Stage       string            `json:"stage"`
	Kernel      string            `json:"kernel,omitempty"`
	SourceFile  string            `json:"source_file"`
	SourceBytes int               `json:"source_bytes"`
	Validation  *shaderValidation `json:"validation,omitempty"`
}

type shaderValidation struct {
	Entries        []string         `json:"entries,omitempty"`
	EntryChecked   bool             `json:"entry_checked,omitempty"`
	BuiltInChecked bool             `json:"builtin_checked,omitempty"`
	BuiltInError   string           `json:"builtin_error,omitempty"`
	Stats          *wgslcheck.Stats `json:"stats,omitempty"`
	ToolSkipped    bool             `json:"tool_skipped,omitempty"`
	ToolError      string           `json:"tool_error,omitempty"`
	ToolOutputLen  int              `json:"tool_output_len,omitempty"`
}

func shaders(command string, args []string, modules []materiallib.Module) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	targetFilter := fs.String("target", "", "target to extract; empty extracts all")
	outDir := fs.String("out", command, "directory for extracted shader sources")
	validateSources := fs.Bool("validate", false, "record shader validation status")
	if err := fs.Parse(args); err != nil {
		return err
	}
	file, material, err := parseInputMaterial(fs.Args(), "selena "+command+" [--target name] [--out dir] [--validate] <file.sel|file.elio> [material]")
	if err != nil {
		return err
	}
	targets, err := selectedTargets(*targetFilter)
	if err != nil {
		return err
	}
	var p pipeline.Program
	path := file
	if command == "kernels" {
		if material != "" {
			return fmt.Errorf("kernels does not accept a material name")
		}
		p.Compute, err = loadCompute(file)
	} else {
		var prog resolvedProgram
		prog, p, err = resolvePipelineInput(file, selena.CompileOptions{Material: material, Targets: targets}, modules)
		path = prog.File
	}
	if err != nil {
		return err
	}
	if *targetFilter == "gles" && p.Material == nil {
		return fmt.Errorf("compute has no GLES target. Use selena compute emit gather for compatible kernels")
	}
	var res selena.Result
	if p.Material != nil {
		res = *p.Material
	}
	manifest, err := writeShaderSources(res, *outDir, "", *validateSources)
	if err != nil {
		return err
	}
	if p.Compute != nil && *targetFilter != "gles" {
		if err := writeKernelSources(*outDir, "compute", p.Compute, &manifest, *validateSources, targets); err != nil {
			return err
		}
		manifest.CreatedAt = ""
	}
	manifest.SourcePath = path
	if err := writeJSONFile(filepath.Join(*outDir, "manifest.json"), manifest); err != nil {
		return err
	}
	fmt.Printf("wrote %d shader source(s) -> %s\n", manifest.SourceCount, *outDir)
	if err := surfaceValidationError(res, manifest); err != nil {
		return err
	}
	return nil
}

func compileBundle(args []string, modules []materiallib.Module) error {
	fs := flag.NewFlagSet("compile", flag.ContinueOnError)
	bundleDir := fs.String("bundle", "", "write inspection bundle sidecar directory")
	validateSources := fs.Bool("validate-shaders", false, "record shader validation status in the bundle manifest")
	fs.BoolVar(validateSources, "validate-kernels", false, "alias for --validate-shaders")
	if err := fs.Parse(args); err != nil {
		return err
	}
	const usage = "selena compile --bundle dir [--validate-shaders] <file.sel|file.elio> [material]"
	file, material, err := parseInputMaterial(fs.Args(), usage)
	if err != nil {
		return err
	}
	if *bundleDir == "" {
		return fmt.Errorf("usage: %s", usage)
	}
	prog, p, err := resolvePipelineInput(file, selena.CompileOptions{Material: material}, modules)
	if err != nil {
		return err
	}
	if err := writePipelineBundle(*bundleDir, prog, p, *validateSources); err != nil {
		return err
	}
	fmt.Printf("bundle: %s\n", *bundleDir)
	return nil
}

func writeCompileBundle(dir string, prog resolvedProgram, res selena.Result, validateSources bool) error {
	return writePipelineBundle(dir, prog, pipeline.Program{Material: &res}, validateSources)
}

func writePipelineBundle(dir string, prog resolvedProgram, p pipeline.Program, validateSources bool) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if len(prog.Source) > 0 {
		filename := "source.sel"
		if strings.HasSuffix(prog.File, ".elio") {
			filename = "source.elio"
		} else if strings.HasSuffix(prog.File, ".sel.json") {
			filename = "source.sel.json"
		}
		if err := os.WriteFile(filepath.Join(dir, filename), prog.Source, 0o644); err != nil {
			return err
		}
	}
	var res selena.Result
	if p.Material != nil {
		res = *p.Material
	}
	if err := writeJSONFile(filepath.Join(dir, "graph.json"), newGraphReport(prog, p)); err != nil {
		return err
	}
	shaderManifest, err := writeShaderSources(res, filepath.Join(dir, "shaders"), "shaders", validateSources)
	if err != nil {
		return err
	}
	if p.Compute != nil {
		if err := writeKernelSources(dir, filepath.Join("shaders", "compute"), p.Compute, &shaderManifest, validateSources, nil); err != nil {
			return err
		}
		// Keep the legacy timestamp only for material-only bundles.
		shaderManifest.CreatedAt = ""
	}
	manifest := struct {
		BundleVersion int           `json:"bundle_version"`
		CreatedAt     string        `json:"created_at,omitempty"`
		SourcePath    string        `json:"source_path,omitempty"`
		Material      string        `json:"material"`
		Targets       []string      `json:"targets"`
		SourceCount   int           `json:"source_count"`
		Sources       []shaderEntry `json:"sources"`
	}{
		BundleVersion: 1,
		CreatedAt:     shaderManifest.CreatedAt,
		SourcePath:    prog.File,
		Material:      res.Material.Name,
		Targets:       shaderManifest.Targets,
		SourceCount:   shaderManifest.SourceCount,
		Sources:       shaderManifest.Sources,
	}
	if err := writeJSONFile(filepath.Join(dir, "manifest.json"), manifest); err != nil {
		return err
	}
	return surfaceValidationError(res, shaderManifest)
}

// Each source has a single kernel. GLSL uses main for every kernel, and
// workgroup variables may reuse names in different kernels.
func writeKernelSources(dir, prefix string, mod *computeir.Module, manifest *shaderManifest, validate bool, targets []selena.Target) error {
	if err := os.MkdirAll(filepath.Join(dir, prefix), 0o755); err != nil {
		return err
	}
	type backend struct {
		target selena.Target
		ext    string
	}
	backends := []backend{
		{selena.TargetWGSL, "wgsl"},
		{selena.TargetMetal, "metal"},
		{selena.TargetGLSL, "comp"},
	}
	if len(targets) > 0 {
		backends = slices.DeleteFunc(backends, func(b backend) bool { return !slices.Contains(targets, b.target) })
	}
	for i, k := range mod.Kernels {
		for _, b := range backends {
			source, err := compute.EmitKernel(mod, string(b.target), k.Name)
			if err != nil {
				return fmt.Errorf("emit %s kernel %s: %w", b.target, k.Name, err)
			}
			name := fmt.Sprintf("%03d-%s.%s", i, sanitizeIdent(k.Name), b.ext)
			path := filepath.Join(prefix, name)
			if err := os.WriteFile(filepath.Join(dir, path), []byte(source), 0o644); err != nil {
				return err
			}
			entry := shaderEntry{
				Target: b.target, Stage: "compute", Kernel: k.Name,
				SourceFile: filepath.ToSlash(path), SourceBytes: len(source),
			}
			if validate {
				entry.Validation = validateKernelSource(b.target, k.Name, source)
			}
			manifest.Sources = append(manifest.Sources, entry)
		}
	}
	for _, b := range backends {
		manifest.Targets = append(manifest.Targets, string(b.target))
	}
	sort.Strings(manifest.Targets)
	manifest.Targets = slices.Compact(manifest.Targets)
	manifest.SourceCount = len(manifest.Sources)
	return nil
}

func writeShaderSources(res selena.Result, outDir, manifestPrefix string, validateSources bool) (shaderManifest, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return shaderManifest{}, err
	}
	manifest := shaderManifest{
		ManifestVersion: 1,
		CreatedAt:       time.Now().UTC().Format(time.RFC3339),
		Material:        res.Material.Name,
	}
	for _, artifact := range res.Artifacts {
		for _, source := range artifactStageSourcesFor(artifact, isSurfaceResult(res)) {
			filename := shaderFilename(artifact.Target, source.Stage)
			if err := os.WriteFile(filepath.Join(outDir, filename), []byte(source.Source), 0o644); err != nil {
				return shaderManifest{}, err
			}
			sourceFile := filename
			if manifestPrefix != "" {
				sourceFile = filepath.ToSlash(filepath.Join(manifestPrefix, filename))
			}
			entry := shaderEntry{
				Target:      artifact.Target,
				Stage:       source.Stage,
				SourceFile:  sourceFile,
				SourceBytes: len(source.Source),
			}
			if validateSources {
				entry.Validation = validateShaderSourceForResult(res, artifact.Target, source.Stage, source.Source)
			}
			manifest.Sources = append(manifest.Sources, entry)
			manifest.SourceCount++
		}
		manifest.Targets = append(manifest.Targets, string(artifact.Target))
	}
	sort.Strings(manifest.Targets)
	return manifest, nil
}

type stageSource struct {
	Stage  string
	Source string
}

func artifactStageSources(a selena.Artifact) []stageSource {
	return artifactStageSourcesFor(a, false)
}

func isSurfaceResult(res selena.Result) bool {
	return res.Layout.Kind == bindings.SurfaceKindSurface
}

func artifactStageSourcesFor(a selena.Artifact, surface bool) []stageSource {
	if a.Source != "" {
		out := []stageSource{{Stage: "module", Source: a.Source}}
		// A surface module may have a separate displacement hook.
		if surface && a.Vertex != "" {
			out = append(out, stageSource{Stage: "vertex", Source: a.Vertex})
		}
		return out
	}
	var out []stageSource
	if !(surface && a.Vertex == "") {
		out = append(out, stageSource{Stage: "vertex", Source: a.Vertex})
	}
	out = append(out, stageSource{Stage: "fragment", Source: a.Fragment})
	return out
}

func surfaceHookEntry(res selena.Result) string {
	if res.Layout.Surface != nil && res.Layout.Surface.Function != "" {
		return res.Layout.Surface.Function
	}
	return "selenaSurface"
}

func surfaceTextureCount(res selena.Result) int {
	if len(res.Layout.Textures) > 0 {
		return len(res.Layout.Textures)
	}
	return len(res.Module.Textures)
}

// Fail validation for surface hooks and compute kernels after writing the
// manifest. Other materials preserve their original reporting behavior.
func surfaceValidationError(res selena.Result, manifest shaderManifest) error {
	for _, e := range manifest.Sources {
		v := e.Validation
		if v == nil {
			continue
		}
		label := fmt.Sprintf("validate surface shader %s %s", e.Target, e.Stage)
		if e.Stage == "compute" {
			label = fmt.Sprintf("validate compute shader %s %s", e.Target, e.Kernel)
		} else if !isSurfaceResult(res) {
			continue
		}
		if !v.EntryChecked {
			return fmt.Errorf("%s: missing entry %v", label, v.Entries)
		}
		if v.BuiltInError != "" {
			return fmt.Errorf("%s: %s", label, v.BuiltInError)
		}
		if v.ToolError != "" && !v.ToolSkipped {
			return fmt.Errorf("%s: %s", label, v.ToolError)
		}
	}
	return nil
}

func validateKernelSource(target selena.Target, kernel, source string) *shaderValidation {
	v := validateShaderSource(target, "compute", source)
	entry, prefix := kernel, "fn "
	switch target {
	case selena.TargetMetal:
		prefix = "kernel void "
	case selena.TargetGLSL:
		entry, prefix = "main", "void "
	}
	v.Entries = []string{entry}
	v.EntryChecked = strings.Contains(source, prefix+entry+"(")
	return v
}

func validateShaderSource(target selena.Target, stage, source string) *shaderValidation {
	return validateShaderSourceForResult(selena.Result{}, target, stage, source)
}

func validateShaderSourceForResult(res selena.Result, target selena.Target, stage, source string) *shaderValidation {
	if isSurfaceResult(res) {
		if stage == "vertex" {
			artifact, _ := res.Artifact(target)
			return validateSurfaceVertexSource(res, artifact, source)
		}
		return validateSurfaceShaderSource(res, target, source)
	}
	validation := &shaderValidation{Entries: expectedEntries(target, stage)}
	validation.EntryChecked = entriesPresent(source, validation.Entries)
	if target == selena.TargetWGSL {
		wres := wgslcheck.Validate(source)
		validation.BuiltInChecked = true
		stats := wres.Stats
		validation.Stats = &stats
		if !wres.OK() {
			validation.BuiltInError = wres.Err().Error()
			validation.ToolError = validation.BuiltInError
			return validation
		}
	}
	if target == selena.TargetMetal {
		mres, err := mslcheck.Compile(source)
		validation.ToolSkipped = mres.Skipped
		validation.ToolOutputLen = len(mres.Output)
		if err != nil {
			validation.ToolError = err.Error()
		}
		return validation
	}
	tool, ext, ok := validatorForShader(target, stage)
	if !ok {
		validation.ToolSkipped = true
		return validation
	}
	var argv func(string) []string
	if target == selena.TargetGLSL && stage == "compute" {
		argv = func(path string) []string { return []string{"-V", "-S", "comp", path} }
	}
	vres, err := prismvalidate.Run(tool, source, ext, argv)
	validation.ToolSkipped = vres.Skipped
	validation.ToolOutputLen = len(vres.Output)
	if err != nil {
		validation.ToolError = err.Error()
	}
	return validation
}

func validateSurfaceVertexSource(res selena.Result, artifact selena.Artifact, source string) *shaderValidation {
	v := &shaderValidation{ToolSkipped: true}
	switch artifact.Target {
	case selena.TargetWGSL:
		harness := wgslemit.SurfaceVertexHarness(artifact.Source, source, surfaceTextureCount(res))
		v = validateShaderSource(artifact.Target, "vertex", harness)
	case selena.TargetGLES:
		harness := glesemit.SurfaceVertexHarness(artifact.Fragment, source)
		v = validateShaderSource(artifact.Target, "vertex", harness)
	}
	v.Entries = []string{"selenaDisplace"}
	v.EntryChecked = entriesPresent(source, v.Entries)
	return v
}

// validateSurfaceShaderSource validates a raw surface hook through a harness
// wrapping it in a complete fragment shader. The raw source written to disk
// is untouched; only the in-memory harness copy is validated, declaring the
// actual texture count. The recorded entry is the hook's actual function.
func validateSurfaceShaderSource(res selena.Result, target selena.Target, source string) *shaderValidation {
	entry := surfaceHookEntry(res)
	validation := &shaderValidation{Entries: []string{entry}}
	validation.EntryChecked = entriesPresent(source, validation.Entries)
	textures := surfaceTextureCount(res)
	switch target {
	case selena.TargetWGSL:
		harness := wgslemit.SurfaceHarness(source, textures)
		wres := wgslcheck.Validate(harness)
		validation.BuiltInChecked = true
		stats := wres.Stats
		validation.Stats = &stats
		if !wres.OK() {
			validation.BuiltInError = wres.Err().Error()
			validation.ToolError = validation.BuiltInError
			return validation
		}
		// Mirror validateShaderSourceForResult for WGSL: after the
		// built-in check passes, run the external Naga validator.
		// It validates the harness copy only; the raw surface source
		// written to disk is untouched.
		tool, ext, ok := validatorForShader(target, "module")
		if !ok {
			validation.ToolSkipped = true
			return validation
		}
		vres, err := prismvalidate.Run(tool, harness, ext, nil)
		validation.ToolSkipped = vres.Skipped
		validation.ToolOutputLen = len(vres.Output)
		if err != nil {
			validation.ToolError = err.Error()
		}
		return validation
	case selena.TargetGLES:
		harness := glesemit.SurfaceHarness(source, textures)
		vres, err := prismvalidate.Run("glslangValidator", harness, ".frag", nil)
		validation.ToolSkipped = vres.Skipped
		validation.ToolOutputLen = len(vres.Output)
		if err != nil && !vres.Skipped {
			validation.ToolError = err.Error()
		}
		return validation
	default:
		validation.ToolSkipped = true
		return validation
	}
}

func expectedEntries(target selena.Target, stage string) []string {
	switch target {
	case selena.TargetWGSL, selena.TargetMetal:
		return []string{"vertexMain", "fragmentMain"}
	case selena.TargetGLSL, selena.TargetGLES:
		return []string{"main"}
	default:
		return nil
	}
}

func entriesPresent(source string, entries []string) bool {
	for _, entry := range entries {
		if !strings.Contains(source, entry) {
			return false
		}
	}
	return len(entries) > 0
}

func validatorForShader(target selena.Target, stage string) (string, string, bool) {
	switch target {
	case selena.TargetWGSL:
		return "naga", ".wgsl", true
	case selena.TargetGLSL, selena.TargetGLES:
		if stage == "vertex" {
			return "glslangValidator", ".vert", true
		}
		if stage == "compute" {
			return "glslangValidator", ".comp", true
		}
		return "glslangValidator", ".frag", true
	default:
		return "", "", false
	}
}

func shaderFilename(target selena.Target, stage string) string {
	switch target {
	case selena.TargetWGSL:
		if stage == "vertex" {
			return "wgsl.vertex.wgsl"
		}
		return "wgsl.wgsl"
	case selena.TargetMetal:
		if stage == "vertex" {
			return "metal.vertex.metal"
		}
		return "metal.metal"
	case selena.TargetGLSL:
		return "glsl." + stage + ".glsl"
	case selena.TargetGLES:
		return "gles." + stage + ".glsl"
	default:
		return string(target) + "." + stage + ".txt"
	}
}

func selectedTargets(filter string) ([]selena.Target, error) {
	if filter == "" {
		return nil, nil
	}
	target, ok := emitTargets[filter]
	if !ok {
		return nil, fmt.Errorf("unknown target %q (want one of: wgsl, glsl, metal, gles)", filter)
	}
	return []selena.Target{target}, nil
}

func parseInputMaterial(args []string, usage string) (string, string, error) {
	if len(args) < 1 || len(args) > 2 {
		return "", "", fmt.Errorf("usage: %s", usage)
	}
	material := ""
	if len(args) == 2 {
		material = args[1]
	}
	return args[0], material, nil
}

func compileResolved(file, material string, targets []selena.Target, modules []materiallib.Module) (resolvedProgram, selena.Result, error) {
	return compileResolvedOptions(file, selena.CompileOptions{Material: material, Targets: targets}, modules)
}

func compileResolvedOptions(file string, opts selena.CompileOptions, modules []materiallib.Module) (resolvedProgram, selena.Result, error) {
	prog, err := resolveProgram(file)
	if err != nil {
		return resolvedProgram{}, selena.Result{}, err
	}
	prog, err = linkModules(prog, modules)
	if err != nil {
		return resolvedProgram{}, selena.Result{}, err
	}
	res, err := selena.CompileProgram(prog.Program, opts)
	if err != nil {
		return resolvedProgram{}, selena.Result{}, attachResolvedSource(prog, err)
	}
	return prog, res, nil
}

func doctor(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("usage: selena doctor")
	}
	fmt.Println("selena: dev")
	fmt.Printf("go: %s %s/%s\n", goruntime.Version(), goruntime.GOOS, goruntime.GOARCH)
	fmt.Println("targets: wgsl glsl metal gles")
	fmt.Println("tools:")
	fmt.Println("  wgslcheck: built-in (W3C WGSL static validator & WebGPU budget checker)")
	for _, tool := range []string{"naga", "spirv-val", "glslangValidator"} {
		if path, err := exec.LookPath(tool); err == nil {
			fmt.Printf("  %s: %s\n", tool, path)
		} else {
			fmt.Printf("  %s: unavailable\n", tool)
		}
	}
	if tc, ok := mslcheck.Find(); ok {
		fmt.Printf("  metal: %s", tc.Path)
		if tc.DeveloperDir != "" {
			fmt.Printf(" (DEVELOPER_DIR=%s)", tc.DeveloperDir)
		}
		fmt.Println()
	} else {
		fmt.Println("  metal: unavailable (needs Xcode's Metal toolchain; Command Line Tools lack it)")
	}
	return nil
}

func writeJSONFile(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	return writeJSON(file, value)
}

func writeJSON(w *os.File, value any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(value)
}

func sanitizeIdent(value string) string {
	if value == "" {
		return "unnamed"
	}
	var b strings.Builder
	for i, r := range value {
		if r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (i > 0 && r >= '0' && r <= '9') {
			b.WriteRune(r)
			continue
		}
		b.WriteByte('_')
	}
	return b.String()
}
