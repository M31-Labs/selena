// Package pipeline compiles a single Selena source containing material
// declarations, compute blocks, or both. Compute and render stages keep
// distinct binding spaces and can share host resources by name.
package pipeline

import (
	"fmt"
	"strings"

	"m31labs.dev/selena"
	"m31labs.dev/selena/artifact"
	computeir "m31labs.dev/selena/compute/ir"
	"m31labs.dev/selena/materiallib"
	"m31labs.dev/selena/result"
)

// Program retains typed kernel IR for CPU dispatch or any compute emitter,
// plus the selected material including its host binding descriptor.
type Program struct {
	Compute  *computeir.Module
	Material *result.Result
}

// Options configures the material side. A bare .elio file uses the same
// checker and compute IR as a compute block inside a .sel file.
type Options struct {
	File     string
	Material result.CompileOptions
	Modules  []materiallib.Module
}

// Compile accepts Selena source, standalone Elio kernels, or a saved Selena
// material artifact. File selects the input dialect only for .elio and
// .sel.json. Unsupported options on a precompiled input are errors.
func Compile(src []byte, opts Options) (Program, error) {
	if strings.HasSuffix(opts.File, ".sel.json") {
		if opts.Material.Optimize || opts.Material.FirstInstanceLocation != 0 || opts.Material.SpecularMRT || len(opts.Modules) != 0 {
			return Program{}, fmt.Errorf("cannot change build options of a saved artifact")
		}
		f, err := artifact.Decode(src)
		if err != nil {
			return Program{}, err
		}
		r, err := f.Result(opts.Material.Material)
		if err != nil {
			return Program{}, err
		}
		if opts.Material.Targets != nil {
			var selected []result.Artifact
			for _, target := range opts.Material.Targets {
				a, ok := r.Artifact(target)
				if !ok {
					return Program{}, fmt.Errorf("artifact %q has no %s shader", r.Layout.Material, target)
				}
				selected = append(selected, a)
			}
			r.Artifacts = selected
		}
		return Program{Material: &r}, nil
	}
	var p Program
	var material, kernels []byte
	var err error
	if strings.HasSuffix(opts.File, ".elio") {
		kernels = src
	} else {
		material, kernels, err = Split(src)
		if err != nil {
			return Program{}, err
		}
	}
	if kernels != nil || strings.HasSuffix(opts.File, ".elio") {
		p.Compute, err = ParseCompute(kernels)
		if err != nil {
			return Program{}, fmt.Errorf("compute: %w", err)
		}
	}
	if material == nil && p.Compute != nil {
		if opts.Material.Material != "" || len(opts.Modules) != 0 || opts.Material.FirstInstanceLocation != 0 || opts.Material.SpecularMRT || opts.Material.Optimize {
			return Program{}, fmt.Errorf("compute-only input has no material to configure")
		}
		return p, nil
	}
	var r result.Result
	if len(opts.Modules) > 0 {
		r, err = materiallib.Compile(material, opts.Material, opts.Modules...)
	} else {
		r, err = selena.Compile(material, opts.Material)
	}
	if err != nil {
		return Program{}, err
	}
	p.Material = &r
	return p, nil
}
