// Package cli implements the shader command shared by Selena and Kuda.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"m31labs.dev/selena/adapter/kuda"
	"m31labs.dev/selena/compute/kernelsets"
	"m31labs.dev/selena/examples/kuda/scene"
	"m31labs.dev/selena/materiallib"
	"m31labs.dev/selena/pipeline"
	"m31labs.dev/selena/result"
)

// Run builds a shader package. Set KUDA to the compiler used for -web.
func Run(args []string, w io.Writer) error {
	return RunAs(args, w, "selena kuda")
}

// RunAs uses the invoking compiler's command name in the help text.
func RunAs(args []string, w io.Writer, name string) error {
	usage := "usage: " + name + " -o dir [-web] [-stdlib] [-scene] [-optimize] [-modules names] [-first-instance-location N] (<file.sel|file.elio|file.sel.json> [material] | -builtin name)\n       " + name + " -list"
	var first int
	var modules []materiallib.Module
	fs := flag.NewFlagSet("kuda", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.IntVar(&first, "first-instance-location", 0, "first instance attribute location")
	fs.Func("modules", "materiallib modules", func(names string) error {
		for _, name := range strings.Split(names, ",") {
			m := materiallib.Module(strings.TrimSpace(name))
			if !slices.Contains(materiallib.Modules(), m) {
				return fmt.Errorf("unknown module %q", name)
			}
			if !slices.Contains(modules, m) {
				modules = append(modules, m)
			}
		}
		return nil
	})
	dir := fs.String("o", "", "new Kuda package directory")
	optimize := fs.Bool("optimize", false, "optimize material IR")
	stdlib := fs.Bool("stdlib", name == "kuda shader", "import std.selena from the compiler")
	builtin := fs.String("builtin", "", "select a kernel from the Selena library")
	list := fs.Bool("list", false, "list built-in kernels")
	scene := fs.Bool("scene", false, "include the x.scene3d pose and tint profile")
	web := fs.Bool("web", false, "compile the Kuda package to freestanding WebAssembly")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, err = fmt.Fprintln(w, usage)
			return err
		}
		return err
	}
	if *list {
		if fs.NFlag() != 1 || fs.NArg() != 0 {
			return errors.New(usage)
		}
		_, err := fmt.Fprintln(w, strings.Join(kernelsets.Builtins(), "\n"))
		return err
	}
	if first < 0 || *dir == "" || fs.NArg() > 2 || (*builtin == "" && fs.NArg() == 0) {
		return errors.New(usage)
	}
	var b kuda.Bundle
	var err error
	if *builtin != "" {
		if fs.NArg() != 0 || len(modules) > 0 || first != 0 || *optimize {
			return errors.New(usage)
		}
		m, loadErr := kernelsets.Builtin(*builtin)
		if loadErr != nil {
			return loadErr
		}
		b, err = generate(pipeline.Program{Compute: m}, *stdlib)
	} else {
		b, err = compilePackage(pipeline.Options{File: fs.Arg(0), Modules: modules, Material: result.CompileOptions{
			Material: fs.Arg(1), Optimize: *optimize, FirstInstanceLocation: first,
		}}, *stdlib)
	}
	if err != nil {
		return err
	}
	if *scene {
		if err := b.AddScene(); err != nil {
			return err
		}
	}
	if *web {
		if err := buildWASM(b, os.Getenv("KUDA")); err != nil {
			return err
		}
	}
	return writePackage(b, *dir, w)
}

func compilePackage(opts pipeline.Options, stdlib bool) (kuda.Bundle, error) {
	src, err := os.ReadFile(opts.File)
	if err != nil {
		return kuda.Bundle{}, err
	}
	opts.Material.Targets = []result.Target{result.TargetWGSL}
	p, err := pipeline.Compile(src, opts)
	if err != nil {
		return kuda.Bundle{}, fmt.Errorf("%s: %w", opts.File, err)
	}
	b, err := generate(p, stdlib)
	if err != nil {
		return kuda.Bundle{}, fmt.Errorf("%s: %w", opts.File, err)
	}
	return b, nil
}

func generate(p pipeline.Program, stdlib bool) (kuda.Bundle, error) {
	if stdlib {
		return kuda.GenerateStdlib(p)
	}
	return kuda.Generate(p)
}

func writePackage(b kuda.Bundle, dir string, w io.Writer) error {
	if err := b.WriteDir(dir); err != nil {
		return err
	}
	n := 0
	if b.Plan.Compute != nil {
		n = len(b.Plan.Compute.Kernels)
	}
	_, err := fmt.Fprintf(w, "wrote %s (%d kernels, render=%t, wasm=%d bytes)\n", dir, n, b.Plan.Render != nil, len(b.Files["selena.wasm"]))
	return err
}

func buildWASM(b kuda.Bundle, tool string) error {
	if tool == "" {
		tool = "kuda"
	}
	path, err := exec.LookPath(tool)
	if err != nil {
		return fmt.Errorf("set KUDA or install the kuda compiler for -web: %w", err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "selena-build-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	pkg := filepath.Join(dir, "scene-shader")
	if err := b.WriteDir(pkg); err != nil {
		return err
	}
	cmd := exec.Command(path, "build", "--no-cache", "--target=wasm32", "-o", "selena.wasm", ".")
	cmd.Dir = pkg
	if log, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("kuda build: %w\n%s", err, log)
	}
	wasm, err := os.ReadFile(filepath.Join(pkg, "selena.wasm"))
	if err != nil {
		return err
	}
	b.Files["selena.wasm"] = wasm
	if _, ok := b.Files["scene.kd"]; ok {
		return buildScene(b, path, dir)
	}
	return nil
}

// Compile the actual x.scene3d producer with the same compiler, using the
// shader package built above as a path dependency. Reuse Kuda's JS player
// unchanged. The page registers our descriptor and provides the controls.
func buildScene(b kuda.Bundle, compiler, dir string) error {
	app := filepath.Join(dir, "scene")
	if err := os.Mkdir(app, 0755); err != nil {
		return err
	}
	for _, name := range []string{"batch.kd", "main.kd", "kuda.toml", "index.html"} {
		data, err := scene.Source.ReadFile(name)
		if err != nil {
			return err
		}
		if name == "index.html" {
			b.Files[name] = data
			continue
		}
		if err := os.WriteFile(filepath.Join(app, name), data, 0644); err != nil {
			return err
		}
	}
	cmd := exec.Command(compiler, "web-build", "--scene3d", "scene", "-o", "web")
	cmd.Dir = dir
	if log, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("kuda web-build --scene3d (requires a compiler with std.selena): %w\n%s", err, log)
	}
	for _, name := range []string{"scene.js", "scene.wasm"} {
		data, err := os.ReadFile(filepath.Join(dir, "web", name))
		if err != nil {
			return err
		}
		b.Files[name] = data
	}
	return nil
}
