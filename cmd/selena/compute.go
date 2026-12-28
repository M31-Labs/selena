package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"m31labs.dev/selena/artifact/builder"
	"m31labs.dev/selena/compute"
	"m31labs.dev/selena/compute/emit/ts"
	"m31labs.dev/selena/compute/ir"
	"m31labs.dev/selena/compute/kernelsets"
	"m31labs.dev/selena/pipeline"
)

const computeUsage = "usage: selena compute check|emit|spirv ... (run 'selena help' for arguments)"

func computeCommand(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", computeUsage)
	}
	var target string
	switch args[0] {
	case "check":
		if len(args) != 2 {
			return fmt.Errorf("usage: selena compute check <file.elio|file.sel>")
		}
		if _, err := loadCompute(args[1]); err != nil {
			return err
		}
		_, err := fmt.Fprintln(stdout, "ok")
		return err
	case "emit":
		if len(args) < 2 {
			return fmt.Errorf("usage: selena compute emit <wgsl|glsl|metal|gather|ts> ...")
		}
		target, args = args[1], args[2:]
		if target == "ts" {
			return computeTypeScript(args, stdout)
		}
	case "spirv":
		target, args = "spirv", args[1:]
	default:
		return fmt.Errorf("%s", computeUsage)
	}
	fs := flag.NewFlagSet("selena compute "+target, flag.ContinueOnError)
	kernel := fs.String("kernel", "", "select a single entry point")
	out := fs.String("o", "", "output path or - for stdout")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if target == "spirv" {
		if *out == "" || fs.NArg() != 1 {
			return fmt.Errorf("usage: selena compute spirv -o out.spv [-kernel name] <file.elio|file.sel>")
		}
	} else {
		if fs.NArg() != 1 {
			return fmt.Errorf("usage: selena compute emit <wgsl|glsl|metal|gather> [-kernel name] [-o out] <file.elio|file.sel>")
		}
		if *out == "" {
			*out = "-"
		}
	}
	file := fs.Arg(0)
	if err := checkShaderOutput(file, *out); err != nil {
		return err
	}
	mod, err := loadCompute(file)
	if err != nil {
		return err
	}
	var data []byte
	if target == "spirv" {
		data, err = compute.EmitSPIRV(context.Background(), mod, *kernel)
	} else {
		var source string
		source, err = compute.EmitKernel(mod, target, *kernel)
		data = []byte(source)
	}
	if err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	return writeShaderOutput(*out, stdout, data)
}

// Compute commands deliberately check only the kernel section of a mixed
// source. A material may need other modules and has separate binding slots.
func loadCompute(file string) (*ir.Module, error) {
	src, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(file, ".elio") {
		_, src, err = pipeline.Split(src)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		if src == nil {
			return nil, fmt.Errorf("%s: expected a compute block or a standalone .elio file", file)
		}
	}
	mod, err := pipeline.ParseCompute(src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return mod, nil
}

func computeTypeScript(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("selena compute emit ts", flag.ContinueOnError)
	setName := fs.String("set", "", "kernel set (ocean or deformable)")
	backend := fs.String("backend", "", "limit the module to webgpu or webgl2")
	global := fs.String("global", "", "emit a classic script assigning window.NAME")
	out := fs.String("o", "-", "output path or - for stdout")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *setName == "" || fs.NArg() != 0 {
		return fmt.Errorf("usage: selena compute emit ts --set ocean|deformable [--global NAME] [--backend webgpu|webgl2] [-o out]")
	}
	var set ts.KernelSet
	var err error
	switch *setName {
	case "ocean":
		set, err = kernelsets.OceanWithGraphs()
	case "deformable":
		if *backend == "webgl2" {
			return fmt.Errorf("compute: deformable has no WebGL2 gather kernels")
		}
		set, err = kernelsets.Deformable()
	default:
		return fmt.Errorf("compute: unknown kernel set %q (want ocean or deformable)", *setName)
	}
	if err != nil {
		return err
	}
	code, err := ts.Emit(set, ts.Meta{Version: builder.Version(), Global: *global, Backend: *backend})
	if err != nil {
		return err
	}
	return writeShaderOutput(*out, stdout, []byte(code))
}
