// Package materiallib composes opt-in material helpers with Selena programs.
// Helpers are authored in Selena and use the same lowering, emitters and host
// binding descriptor as application materials. Only called helpers are emitted.
package materiallib

import (
	"embed"
	"fmt"
	"strings"
	"sync"

	"m31labs.dev/selena"
	"m31labs.dev/selena/hir"
	"m31labs.dev/selena/parse"
)

// Module identifies a bundled collection of typed Selena functions.
type Module string

const BRDF Module = "brdf"

// Procedural provides hashes, differentiable noise, filtering and grain.
const Procedural Module = "procedural"

// Shapes provides signed-distance graphics and fragment coverage helpers.
const Shapes Module = "shapes"

// Normals provides pip wells, tangent/bump normals and bounded parallax.
const Normals Module = "normals"

// Effects provides event envelopes, ripple, dust and flash masks. It also
// loads Procedural, which supplies its filtered dust noise.
const Effects Module = "effects"

// Sky provides the physical daylight sky, physicalSky(dir, betaR, betaM, sun, g).
const Sky Module = "sky"

// Lighting reads every scene light, directional shadow cascades and fog from
// the renderer's scene lighting block (docs/engine-inputs.md#scene-lighting).
const Lighting Module = "lighting"

// LightingPBR provides physically based GGX + clearcoat per-light helpers backed
// by BRDF and Lighting.
const LightingPBR Module = "lighting_pbr"

// Surface provides authoring helpers for surface-kind materials: PBR texture
// sets, triplanar projection, height and slope layer masks, and detail normals
// (docs/material-library/surface.md).
const Surface Module = "surface"

// Cinema provides filmic look-development helpers: Blender 4.x AgX tone
// mapping, IGN 1-LSB dithering, soft bloom threshold and warm halation,
// Vogel-disk shadow taps, Beer-Lambert optical absorption, anti-aliased
// couture fabrics and brushed alloy grain, parabolic studio softbox IBL,
// the v0.7.2 grading helpers (mlSplitTone, mlPeripheryGrade and
// mlEdgeTint), and filtered line/cloth helpers (mlFilteredWave,
// mlFilteredPulse, mlFilteredLines, mlFilteredGrooves, mlLineAA,
// mlLinesAA, mlGroovesAA, mlVelvetNap and mlClothSheen).
const Cinema Module = "cinema"

// Textile provides anti-aliased bound hems, topstitching and cloth nap over
// UV space (all lengths in UV units; see modules/textile.sel).
const Textile Module = "textile"

//go:embed modules/*.sel
var sources embed.FS
var cache sync.Map

// Functions returns the module's function declarations. Callers may append
// these to a parsed program or pass them to adapter/gosx.Material. The returned
// slice is independent; declarations and their expression trees are read-only.
func Functions(modules ...Module) ([]hir.FuncDecl, error) {
	var out []hir.FuncDecl
	seen := map[Module]bool{}
	var visit func(Module) error
	visit = func(module Module) error {
		if seen[module] {
			return nil
		}
		seen[module] = true
		if strings.ContainsAny(string(module), "/\\.") {
			return fmt.Errorf("unknown material library module %q", module)
		}
		if module == Effects {
			if err := visit(Procedural); err != nil {
				return err
			}
		}
		if module == LightingPBR {
			if err := visit(BRDF); err != nil {
				return err
			}
			if err := visit(Lighting); err != nil {
				return err
			}
		}
		cached, ok := cache.Load(module)
		if !ok {
			source, err := sources.ReadFile("modules/" + string(module) + ".sel")
			if err != nil {
				return fmt.Errorf("unknown material library module %q", module)
			}
			program, err := parse.Program(source)
			if err != nil {
				return fmt.Errorf("material library %s: %w", module, err)
			}
			for i := range program.Funcs {
				program.Funcs[i].BindLocals = true
			}
			cached, _ = cache.LoadOrStore(module, program.Funcs)
		}
		out = append(out, cached.([]hir.FuncDecl)...)
		return nil
	}
	for _, module := range modules {
		if err := visit(module); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Link adds modules without altering the input program. Duplicate function
// names are errors, including an application function that shadows a helper.
func Link(program hir.Program, modules ...Module) (hir.Program, error) {
	functions, err := Functions(modules...)
	if err != nil {
		return hir.Program{}, err
	}
	functions = append(append([]hir.FuncDecl(nil), program.Funcs...), functions...)
	seen := map[string]bool{}
	for _, f := range functions {
		if seen[f.Name] {
			return hir.Program{}, fmt.Errorf("duplicate function %q in material library composition", f.Name)
		}
		seen[f.Name] = true
	}
	program.Funcs = functions
	return program, nil
}

// Compile parses application source, links the requested modules, then runs
// Selena's compiler. Application source spans are preserved for diagnostics.
func Compile(source []byte, opts selena.CompileOptions, modules ...Module) (selena.Result, error) {
	// Use the core parser path so syntax failures retain CompileError diagnostics.
	program, parseErr := parse.Program(source)
	if parseErr != nil {
		return selena.Compile(source, opts)
	}
	program, err := Link(program, modules...)
	if err != nil {
		return selena.Result{}, err
	}
	return selena.CompileProgram(program, opts)
}
