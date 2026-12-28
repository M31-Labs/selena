package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"m31labs.dev/selena"
	"m31labs.dev/selena/adapter/kuda/surface"
	"m31labs.dev/selena/bindings"
	"m31labs.dev/selena/emit/spirv"
	"m31labs.dev/selena/materiallib"
	"m31labs.dev/selena/pipeline"
)

const spirvUsage = "selena spirv -o out.spv [-optimize] [-specular-mrt|-kuda-surface] [-modules m,...] [--first-instance-location N] <file.sel|file.sel.json|file.elio> [material|kernel]"

func spirvCommand(args []string, stdout io.Writer, firstInstance int, modules []materiallib.Module) error {
	fs := flag.NewFlagSet("spirv", flag.ContinueOnError)
	out := fs.String("o", "", "output .spv file or - for binary stdout")
	optimize := fs.Bool("optimize", false, "optimize the Selena IR before compiling")
	specular := fs.Bool("specular-mrt", false, "select the mesh color/specular variant")
	kudaSurface := fs.Bool("kuda-surface", false, "compose a surface hook with Kuda's lighting and vertex stages")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *out == "" {
		return fmt.Errorf("usage: %s", spirvUsage)
	}
	if *specular && *kudaSurface {
		return fmt.Errorf("selena spirv: -kuda-surface and -specular-mrt cannot be combined")
	}
	file, material, err := parseInputMaterial(fs.Args(), spirvUsage)
	if err != nil {
		return err
	}
	if strings.HasSuffix(file, ".elio") {
		if *optimize || *specular || *kudaSurface || firstInstance != 0 || len(modules) != 0 {
			return fmt.Errorf("selena spirv: material options are unavailable for .elio inputs")
		}
		return computeCommand([]string{"spirv", "-o", *out, "-kernel", material, "--", file}, stdout)
	}
	opts := selena.CompileOptions{
		Material: material, Targets: []selena.Target{selena.TargetWGSL},
		Optimize: *optimize, SpecularMRT: *specular, FirstInstanceLocation: firstInstance,
	}
	var res selena.Result
	if strings.HasSuffix(file, ".sel.json") {
		src, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		// A saved artifact already contains any requested MRT variant.
		opts.SpecularMRT = false
		p, err := pipeline.Compile(src, pipeline.Options{File: file, Material: opts, Modules: modules})
		if err != nil {
			return err
		}
		res = *p.Material
	} else {
		var prog resolvedProgram
		prog, res, err = compileResolvedOptions(file, opts, modules)
		if err != nil {
			return err
		}
		file = prog.File
	}
	if err := checkShaderOutput(file, *out); err != nil {
		return err
	}
	data, err := materialSPIRV(res, *kudaSurface, *specular)
	if err != nil {
		return err
	}
	return writeShaderOutput(*out, stdout, data)
}

func materialSPIRV(res selena.Result, kudaSurface, specular bool) ([]byte, error) {
	if kudaSurface {
		if res.Layout.Kind != bindings.SurfaceKindSurface {
			return nil, fmt.Errorf("selena spirv: -kuda-surface requires a surface hook")
		}
		a, _ := res.Artifact(selena.TargetWGSL)
		source, err := surface.ComposeWithVertex(res.Layout, a.Source, a.Vertex)
		if err != nil {
			return nil, err
		}
		return spirv.Emit(context.Background(), source)
	}
	if res.Layout.Kind == bindings.SurfaceKindSurface {
		return nil, fmt.Errorf("selena spirv: %q is a surface hook, use -kuda-surface for Kuda lighting", res.Layout.Material)
	}
	return spirv.EmitMaterial(context.Background(), res, spirv.Options{SpecularMRT: specular})
}

// A symlink or hardlink to the shader source also counts as the same file.
func checkShaderOutput(file, out string) error {
	if file == "" || out == "-" {
		return nil
	}
	src, err := os.Stat(file)
	if err != nil {
		return err
	}
	if dest, err := os.Stat(out); err == nil && os.SameFile(src, dest) {
		return fmt.Errorf("output would overwrite the source %q", file)
	}
	return nil
}

func writeShaderOutput(out string, stdout io.Writer, data []byte) error {
	if out == "-" {
		_, err := stdout.Write(data)
		return err
	}
	return os.WriteFile(out, data, 0o644)
}
