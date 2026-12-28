// Command selena is the CLI for the Selena shader authoring language.
//
//	selena emit <target> <file.sel> [material]  # target: wgsl | glsl | metal | gles
//	selena spirv -o out.spv <file.sel> [material]
//	selena compute <check|emit|spirv> ...       # Elio kernels or compute blocks in .sel
//	selena check <file.sel|file.elio> [material]
//	selena kuda -o dir [-web] [-stdlib] <file.sel|file.elio|file.sel.json> [material]
//	selena check-wgsl <file.wgsl...>            # pure-Go static WGSL + WebGPU budget check
//	selena inspect <file.sel> [material]        # print interface + descriptor
//	selena graph [--format json|dot] <file.sel|file.elio> [material]
//	selena shaders [--target wgsl|glsl|metal|gles] [--out dir] [--validate] <file.sel> [material]
//	selena compile --bundle dir [--validate-shaders] <file.sel|file.elio> [material]
//	selena artifact [-o out] [-targets t,...] [-materials A,...] [-modules m,...] [-specular-mrt] [-check] <file.sel>
//	selena bindgen [-lang go|kuda] [-pkg name] [-type Name] [-material Mat] [-o output] <file.sel>
//	selena demo  <out.html> [material]
//	selena lsp                                  # language server on stdin/stdout
//
// emit/check parse a .sel file through the full pipeline (parse -> HIR -> lower
// -> emit). The names "sample"/"directional-diffuse" and "textured" resolve to
// the built-in materials instead of a file.
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"m31labs.dev/selena"
	"m31labs.dev/selena/adapter/kuda"
	kudacli "m31labs.dev/selena/adapter/kuda/cli"
	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/compute"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/ir"
	"m31labs.dev/selena/lsp"
	"m31labs.dev/selena/materiallib"
	"m31labs.dev/selena/parse"
	"m31labs.dev/selena/pipeline"
)

const usage = `selena - material and compute shaders for Kuda and GoSX

usage:
  selena emit <target> <file.sel> [material]  emit a shader (target: wgsl|glsl|metal|gles)
  selena spirv -o out.spv [-optimize] [-specular-mrt|-kuda-surface] <file.sel|file.sel.json|file.elio> [material|kernel]
                                            write validated Vulkan SPIR-V via naga and spirv-val
  selena compute check <file.elio|file.sel>  check the compute kernels
  selena compute emit <wgsl|metal|glsl|gather> [-kernel name] [-o out] <file.elio|file.sel>
  selena compute emit ts --set ocean|deformable [--global NAME] [--backend webgpu|webgl2] [-o out]
  selena compute spirv -o out.spv [-kernel name] <file.elio|file.sel>
  (emit, spirv, inspect and artifact accept --first-instance-location N to place instance attributes)
  (emit, spirv, check, inspect, graph, shaders and compile accept -modules cinema,lighting to link materiallib helpers)
  selena check <file.sel|file.elio> [material]  check material and compute stages
  selena check-wgsl <file.wgsl...>            validate WGSL syntax, reserved words & WebGPU budgets
  selena inspect <file.sel> [material]        print material interface + descriptor
  selena graph [--format json|dot] <file.sel|file.elio> [material]
  selena shaders [--target wgsl|glsl|metal|gles] [--out dir] [--validate] <file.sel|file.elio> [material]
  selena kernels [--target wgsl|glsl|metal] [--out dir] [--validate] <file.sel|file.elio>
  selena compile --bundle dir [--validate-shaders] <file.sel|file.elio> [material]
  selena artifact [-o out.sel.json] [-targets wgsl,gles] [-materials A,B]
                  [-modules brdf,lighting] [-specular-mrt] [-check] <file.sel>
                                    write (or -check) the deterministic build
                                    artifact: layout + shaders + source hash
  selena bindgen [-lang go|kuda] [-pkg name] [-type Name] [-material Mat] [-o output] <file.sel>
                                     generate typed, zero-reflection uniform bindings
  selena kuda -o dir [-web] [-stdlib] [-scene] [-optimize] <file.sel|file.elio|file.sel.json> [material]
  selena kuda -list | -o dir [-web] [-stdlib] -builtin name
                                     link compute and render stages for Kuda
  selena doctor                     print local compiler/runtime facts
  selena lsp                        run the language server on stdin/stdout
                                    (diagnostics, hover, completion, definition)
  selena demo <out.html> [material] render harness (material: directional-diffuse|textured|defaults)
  selena help                       show this help

<file.sel> may also be a built-in material name: 'directional-diffuse' (or
'sample'), 'textured', or 'defaults'. Examples:

  selena emit wgsl examples/directional-diffuse.sel
  selena emit metal textured
  selena inspect examples/tinted.sel Tinted
  selena check examples/textured.sel
`

var emitTargets = map[string]selena.Target{
	"wgsl":  selena.TargetWGSL,
	"glsl":  selena.TargetGLSL,
	"metal": selena.TargetMetal,
	"gles":  selena.TargetGLES,
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		printCommandError(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(usage)
		return nil
	}
	// Extract shared flags before dispatch. Commands with their own parser
	// handle their flags directly.
	firstInstance := 0
	var modules []materiallib.Module
	switch args[0] {
	case "emit", "spirv", "check", "inspect", "graph", "shaders", "compile":
		var err error
		args, modules, err = takeModules(args)
		if err != nil {
			return err
		}
	}
	switch args[0] {
	case "emit", "spirv", "inspect":
		var err error
		args, firstInstance, err = takeFirstInstanceLocation(args)
		if err != nil {
			return err
		}
	case "artifact", "kuda":
	default:
		if hasModulesFlag(args[1:]) {
			return fmt.Errorf("selena %s does not support -modules", args[0])
		}
		if hasFirstInstanceLocation(args[1:]) {
			return fmt.Errorf("selena %s does not support --first-instance-location", args[0])
		}
	}
	switch args[0] {
	case "emit":
		if len(args) < 3 || len(args) > 4 {
			return fmt.Errorf("usage: selena emit <target> <file.sel> [material]")
		}
		if strings.HasSuffix(args[2], ".elio") {
			if len(args) != 3 || len(modules) > 0 || firstInstance != 0 {
				return fmt.Errorf("material options are unavailable for .elio inputs")
			}
			return computeCommand(args, os.Stdout)
		}
		target, ok := emitTargets[args[1]]
		if !ok {
			return fmt.Errorf("unknown target %q (want one of: wgsl, glsl, metal, gles)", args[1])
		}
		material := ""
		if len(args) == 4 {
			material = args[3]
		}
		return emit(target, args[2], material, firstInstance, modules)
	case "spirv":
		return spirvCommand(args[1:], os.Stdout, firstInstance, modules)
	case "kuda":
		return kudacli.Run(args[1:], os.Stdout)
	case "compute":
		return computeCommand(args[1:], os.Stdout)
	case "check":
		if len(args) < 2 || len(args) > 3 {
			return fmt.Errorf("usage: selena check <file.sel> [material]")
		}
		material := ""
		if len(args) == 3 {
			material = args[2]
		}
		return check(args[1], material, modules)
	case "check-wgsl":
		return checkWGSL(args[1:])
	case "inspect":
		if len(args) < 2 || len(args) > 3 {
			return fmt.Errorf("usage: selena inspect <file.sel> [material]")
		}
		material := ""
		if len(args) == 3 {
			material = args[2]
		}
		return inspect(args[1], material, firstInstance, modules)
	case "graph":
		return graph(args[1:], modules)
	case "shaders", "kernels":
		return shaders(args[0], args[1:], modules)
	case "compile":
		return compileBundle(args[1:], modules)
	case "bindgen":
		return bindgenCommand(args[1:], os.Stdout)
	case "artifact":
		return artifactCommand(args[1:], os.Stdout)
	case "doctor":
		return doctor(args[1:])
	case "lsp":
		if len(args) != 1 {
			return fmt.Errorf("usage: selena lsp")
		}
		return lsp.Serve(os.Stdin, os.Stdout)
	case "demo":
		if len(args) < 2 || len(args) > 3 {
			return fmt.Errorf("usage: selena demo <out.html> [material]  (material: directional-diffuse|textured|defaults)")
		}
		mat := ""
		if len(args) == 3 {
			mat = args[2]
		}
		return runDemo(args[1], mat)
	default:
		return fmt.Errorf("unknown command %q (run 'selena help')", args[0])
	}
}

// resolveProgram resolves a built-in material name or parses a .sel file.
// Downstream compile calls select an explicit material name, or the last material
// declared when no name is given.
type resolvedProgram struct {
	Program hir.Program
	File    string
	Source  []byte
}

func resolveProgram(nameOrFile string) (resolvedProgram, error) {
	switch nameOrFile {
	case "sample", "directional-diffuse":
		return resolvedProgram{Program: hir.Program{Materials: []hir.Material{hir.DirectionalDiffuse()}}}, nil
	case "textured":
		return resolvedProgram{Program: hir.Program{Materials: []hir.Material{hir.Textured()}}}, nil
	case "defaults":
		return resolvedProgram{Program: hir.Program{Materials: []hir.Material{hir.Defaults()}}}, nil
	default:
		src, err := os.ReadFile(nameOrFile)
		if err != nil {
			return resolvedProgram{}, err
		}
		material, kernels, err := pipeline.Split(src)
		if err != nil {
			return resolvedProgram{}, fmt.Errorf("%s: %w", nameOrFile, err)
		}
		if kernels != nil {
			if _, err := pipeline.ParseCompute(kernels); err != nil {
				return resolvedProgram{}, attachSource(nameOrFile, src, err)
			}
		}
		p, err := parse.Program(material)
		if err != nil {
			return resolvedProgram{}, attachSource(nameOrFile, src, err)
		}
		if len(p.Materials) == 0 {
			return resolvedProgram{}, fmt.Errorf("%s: no material declared", nameOrFile)
		}
		return resolvedProgram{Program: p, File: nameOrFile, Source: src}, nil
	}
}

// Keep built-in examples and files without an extension on the material
// resolver, which also supplies source ranges for diagnostics.
func compileInput(file string, opts selena.CompileOptions, modules []materiallib.Module) (pipeline.Program, error) {
	_, p, err := resolvePipelineInput(file, opts, modules)
	return p, err
}

func emit(target selena.Target, file, material string, firstInstance int, modules []materiallib.Module) error {
	p, err := compileInput(file, selena.CompileOptions{
		Material: material, Targets: []selena.Target{target}, FirstInstanceLocation: firstInstance,
	}, modules)
	if err != nil {
		return err
	}
	if p.Material == nil {
		body, err := compute.Emit(p.Compute, string(target))
		if err != nil {
			return err
		}
		_, err = fmt.Print(body)
		return err
	}
	a, ok := p.Material.Artifact(target)
	if !ok {
		return fmt.Errorf("target %q was not emitted", target)
	}
	printArtifact(a)
	return nil
}

func printArtifact(a selena.Artifact) {
	if a.Source != "" {
		fmt.Print(a.Source)
		return
	}
	fmt.Printf("// --- vertex ---\n%s\n// --- fragment ---\n%s", a.Vertex, a.Fragment)
}

func check(file, material string, modules []materiallib.Module) error {
	p, err := compileInput(file, selena.CompileOptions{Material: material, Targets: []selena.Target{}}, modules)
	if err != nil {
		return err
	}
	if p.Compute != nil {
		if p.Material != nil {
			if err := kuda.ValidateSharing(p); err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
		}
		fmt.Printf("ok: %d compute kernels, %d bindings\n", len(p.Compute.Kernels), len(p.Compute.Bindings))
	}
	if p.Material != nil {
		printChecked(*p.Material)
	}
	return nil
}

func printChecked(res selena.Result) {
	if res.Module.Name == "" {
		l := res.Layout
		fmt.Printf("ok: %s — saved material (%d-byte block), %d attributes, %d textures\n", l.Material, l.UniformBlock.Size, len(l.Attributes), len(l.Textures))
		return
	}
	fmt.Printf("ok: %s — %d uniforms (%d-byte block), %d attributes, %d varyings, %d textures\n",
		res.Layout.Material, len(res.Module.Uniforms), res.Layout.UniformBlock.Size, len(res.Module.Attributes), len(res.Module.Varyings), len(res.Module.Textures))
}

func inspect(file, material string, firstInstance int, modules []materiallib.Module) error {
	prog, err := resolveProgram(file)
	if err != nil {
		return err
	}
	prog, err = linkModules(prog, modules)
	if err != nil {
		return err
	}
	res, err := selena.CompileProgram(prog.Program, selena.CompileOptions{Material: material, FirstInstanceLocation: firstInstance})
	if err != nil {
		return attachResolvedSource(prog, err)
	}
	desc, err := res.Layout.JSON()
	if err != nil {
		return err
	}

	fmt.Printf("material: %s\n", res.Module.Name)
	fmt.Printf("program: %d funcs, %d materials\n", len(res.Program.Funcs), len(res.Program.Materials))
	fmt.Println()
	printHIRSummary(res)
	fmt.Println()
	printIRSummary(res.Module)
	fmt.Println()
	printLayoutSummary(res.Layout)
	fmt.Println()
	printTargetSummary(res.Artifacts)
	fmt.Println()
	fmt.Println("descriptor:")
	fmt.Println(desc)
	return nil
}

func printHIRSummary(res selena.Result) {
	fmt.Println("hir:")
	fmt.Printf("  selected: %s", res.Material.Name)
	if res.Material.Extends != "" {
		fmt.Printf(" extends %s", res.Material.Extends)
	}
	fmt.Println()
	fmt.Printf("  surface geo: %s\n", res.Material.Surface.Geo)
	printParams("  authored params", res.Material.Params)
}

func printParams(label string, params []hir.Param) {
	fmt.Printf("%s:\n", label)
	if len(params) == 0 {
		fmt.Println("    (none)")
		return
	}
	for _, p := range params {
		fmt.Printf("    %s: %s\n", p.Name, p.Type)
	}
}

func printIRSummary(mod ir.Module) {
	fmt.Println("ir:")
	printBindings("  uniforms", mod.Uniforms)
	printBindings("  attributes", mod.Attributes)
	printBindings("  varyings", mod.Varyings)
	if len(mod.Textures) == 0 {
		fmt.Println("  textures:")
		fmt.Println("    (none)")
		return
	}
	fmt.Println("  textures:")
	for _, t := range mod.Textures {
		fmt.Printf("    %s\n", t.Name)
	}
}

func printBindings(label string, bindings []ir.Binding) {
	fmt.Printf("%s:\n", label)
	if len(bindings) == 0 {
		fmt.Println("    (none)")
		return
	}
	for _, b := range bindings {
		fmt.Printf("    %s: %s\n", b.Name, b.Type)
	}
}

func printLayoutSummary(layout bindings.Layout) {
	fmt.Println("layout:")
	fmt.Printf("  schema: %s\n", layout.SchemaVersion)
	fmt.Printf("  language: %s\n", layout.LanguageVersion)
	if p := layout.Pipeline; p != nil {
		fmt.Printf("  pipeline: blend %s, depth test %t, depth write %t\n", p.Blend, p.DepthTest, p.DepthWrite)
	}
	if len(layout.InstanceAttributes) > 0 {
		fmt.Printf("  instance record: %d bytes per instance\n", layout.InstanceStride)
		for _, a := range layout.InstanceAttributes {
			fmt.Printf("    %s: %s location=%d offset=%d\n", a.Name, a.Type, a.Location, a.Offset)
		}
	}
	fmt.Printf("  uniform block: %d bytes\n", layout.UniformBlock.Size)
	for _, f := range layout.UniformBlock.Fields {
		fmt.Printf("    %s: %s offset=%d size=%d\n", f.Name, f.Type, f.Offset, f.Size)
	}
	if len(layout.UniformBlock.Defaults) > 0 {
		fmt.Println("  defaults:")
		for _, d := range layout.UniformBlock.Defaults {
			fmt.Printf("    %s: %v\n", d.Name, d.Values)
		}
	}
	fmt.Println("  textures:")
	if len(layout.Textures) == 0 {
		fmt.Println("    (none)")
		return
	}
	for _, t := range layout.Textures {
		fmt.Printf("    %s: wgsl @group(%d) texture=%d sampler=%d, gl unit=%d, metal texture=%d sampler=%d\n",
			t.Name, t.WGSL.Group, t.WGSL.TextureBinding, t.WGSL.SamplerBinding, t.GL.Unit, t.Metal.Texture, t.Metal.Sampler)
	}
}

func printTargetSummary(artifacts []selena.Artifact) {
	fmt.Println("targets:")
	if len(artifacts) == 0 {
		fmt.Println("  (none)")
		return
	}
	for _, a := range artifacts {
		if a.Source != "" {
			fmt.Printf("  %s: source %d bytes\n", a.Target, len(a.Source))
			continue
		}
		fmt.Printf("  %s: vertex %d bytes, fragment %d bytes\n", a.Target, len(a.Vertex), len(a.Fragment))
	}
}

// takeFirstInstanceLocation removes a --first-instance-location N (or =N) flag
// from args and returns the value. The single-dash form works too.
func takeFirstInstanceLocation(args []string) ([]string, int, error) {
	const name = "--first-instance-location"
	var rest []string
	value := 0
	for i := 0; i < len(args); i++ {
		a := args[i]
		var text string
		switch {
		case a == name || a == name[1:]:
			if i+1 >= len(args) {
				return nil, 0, fmt.Errorf("%s needs a number", name)
			}
			i++
			text = args[i]
		case strings.HasPrefix(a, name+"=") || strings.HasPrefix(a, name[1:]+"="):
			text = a[strings.Index(a, "=")+1:]
		default:
			rest = append(rest, a)
			continue
		}
		n, err := strconv.Atoi(text)
		if err != nil || n < 0 {
			return nil, 0, fmt.Errorf("%s needs a non-negative number, got %q", name, text)
		}
		value = n
	}
	return rest, value, nil
}

// hasFirstInstanceLocation reports whether args carry the flag in any form.
func hasFirstInstanceLocation(args []string) bool {
	for _, a := range args {
		a = strings.TrimLeft(a, "-")
		if a == "first-instance-location" || strings.HasPrefix(a, "first-instance-location=") {
			return true
		}
	}
	return false
}
