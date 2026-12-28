// Command gpucheck converts every material in the supplied shaders and .sel.json files
// to a browser test plan. Only the WGSL and WebGPU descriptors go to stdout.
// With no arguments it produces a single synthetic PBR probe.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"m31labs.dev/selena/adapter/kuda"
	"m31labs.dev/selena/artifact"
	"m31labs.dev/selena/compute/kernelsets"
	"m31labs.dev/selena/pipeline"
	"m31labs.dev/selena/postchain"
	"m31labs.dev/selena/result"
	"m31labs.dev/selena/sim"
)

const probe = `material SurfaceProbe {
    param tint : color = rgb(0.8,0.03,0.01)
    surface(geo) -> Surface {
        return pbr(tint, 0.6, 0.0)
    }
}`

func build(data []byte, file, name string) (kuda.Plan, error) {
	p, err := pipeline.Compile(data, pipeline.Options{File: file, Material: result.CompileOptions{
		Material: name, Targets: []result.Target{result.TargetWGSL},
	}})
	if err != nil {
		return kuda.Plan{}, err
	}
	return kuda.Link(p)
}

func run(paths []string, builtins, effects bool) error {
	first, err := build([]byte(probe), "probe.sel", "")
	if err != nil {
		return err
	}
	plans := []kuda.Plan{first}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !strings.HasSuffix(path, ".sel.json") {
			plan, err := build(data, path, "")
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			plans = append(plans, plan)
			continue
		}
		file, err := artifact.Decode(data)
		if err != nil {
			return err
		}
		for _, m := range file.Materials {
			plan, err := build(data, path, m.Name)
			if err != nil {
				return fmt.Errorf("%s, %s: %w", path, m.Name, err)
			}
			plans = append(plans, plan)
		}
	}
	if builtins {
		for _, name := range kernelsets.Builtins() {
			m, err := kernelsets.Builtin(name)
			if err != nil {
				return err
			}
			plan, err := kuda.Link(pipeline.Program{Compute: m})
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			plans = append(plans, plan)
		}
	}
	if effects {
		for _, spec := range []sim.EffectSpec{sim.CurlNoiseParticlesSpec, sim.RippleHeightfieldSpec, sim.SpringAttractorsSpec, sim.FlockingBoidsSpec} {
			p, err := kuda.LinkEffect(spec)
			if err != nil {
				return err
			}
			plans = append(plans, p.Plan)
		}
		presets := postchain.Presets()
		for _, name := range slices.Sorted(maps.Keys(presets)) {
			p, err := kuda.LinkPostChain(presets[name])
			if err != nil {
				return err
			}
			for _, pass := range p.Passes {
				plans = append(plans, pass.Plan)
			}
		}
	}
	return json.NewEncoder(os.Stdout).Encode(plans)
}

func main() {
	builtins := flag.Bool("builtins", false, "include the Kuda shader library")
	effects := flag.Bool("effects", false, "include simulation and post-processing presets")
	flag.Parse()
	if err := run(flag.Args(), *builtins, *effects); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
