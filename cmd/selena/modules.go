package main

import (
	"fmt"
	"strings"

	"m31labs.dev/selena/materiallib"
)

// parseModuleNames validates a comma-separated -modules value against the
// bundled materiallib catalog, dropping duplicates while keeping order.
func parseModuleNames(list string) ([]materiallib.Module, error) {
	names := splitList(list)
	if len(names) == 0 {
		return nil, fmt.Errorf("-modules needs a module name (want one of: %s)", strings.Join(moduleNames(materiallib.Modules()), ","))
	}
	known := make(map[materiallib.Module]bool)
	for _, m := range materiallib.Modules() {
		known[m] = true
	}
	var out []materiallib.Module
	seen := make(map[materiallib.Module]bool)
	for _, name := range names {
		m := materiallib.Module(name)
		if !known[m] {
			return nil, fmt.Errorf("unknown module %q (want one of: %s)", name, strings.Join(moduleNames(materiallib.Modules()), ","))
		}
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out, nil
}

func moduleNames(mods []materiallib.Module) []string {
	out := make([]string, len(mods))
	for i, m := range mods {
		out[i] = string(m)
	}
	return out
}

// takeModules removes -modules/--modules flags (space, =value, repeated, or
// comma-separated) from args, mirroring takeFirstInstanceLocation so flag
// order relative to other pre-scanned flags does not matter.
func takeModules(args []string) ([]string, []materiallib.Module, error) {
	const longName = "--modules"
	const shortName = "-modules"
	var rest []string
	var mods []materiallib.Module
	seen := make(map[materiallib.Module]bool)
	add := func(list string) error {
		parsed, err := parseModuleNames(list)
		if err != nil {
			return err
		}
		for _, m := range parsed {
			if !seen[m] {
				seen[m] = true
				mods = append(mods, m)
			}
		}
		return nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == longName || a == shortName:
			if i+1 >= len(args) {
				return nil, nil, fmt.Errorf("%s needs a module name (want one of: %s)", shortName, strings.Join(moduleNames(materiallib.Modules()), ","))
			}
			i++
			if err := add(args[i]); err != nil {
				return nil, nil, err
			}
		case strings.HasPrefix(a, longName+"="):
			if err := add(a[len(longName)+1:]); err != nil {
				return nil, nil, err
			}
		case strings.HasPrefix(a, shortName+"="):
			if err := add(a[len(shortName)+1:]); err != nil {
				return nil, nil, err
			}
		default:
			rest = append(rest, a)
		}
	}
	return rest, mods, nil
}

func hasModulesFlag(args []string) bool {
	for _, a := range args {
		a = strings.TrimLeft(a, "-")
		if a == "modules" || strings.HasPrefix(a, "modules=") {
			return true
		}
	}
	return false
}

// linkModules links explicitly requested modules into a resolved program.
// The resolved File/Source stay the user's file so diagnostics keep their
// spans; with no modules the program is returned unchanged.
func linkModules(prog resolvedProgram, mods []materiallib.Module) (resolvedProgram, error) {
	if len(mods) == 0 {
		return prog, nil
	}
	linked, err := materiallib.Link(prog.Program, mods...)
	if err != nil {
		return resolvedProgram{}, attachResolvedSource(prog, fmt.Errorf("-modules %s: %w", strings.Join(moduleNames(mods), ","), err))
	}
	prog.Program = linked
	return prog, nil
}
