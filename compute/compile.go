// Package compute checks Elio kernel modules and emits backend shader source.
package compute

import (
	"context"
	"fmt"

	"m31labs.dev/selena/compute/emit/gather"
	"m31labs.dev/selena/compute/emit/glsl"
	"m31labs.dev/selena/compute/emit/metal"
	"m31labs.dev/selena/compute/emit/wgsl"
	"m31labs.dev/selena/compute/ir"
	"m31labs.dev/selena/compute/sema"
	"m31labs.dev/selena/emit/spirv"
)

// Check validates a complete module, including the common namespace used
// for types, constants, bindings and kernel entry points in generated WGSL.
func Check(mod *ir.Module) error {
	if mod == nil || len(mod.Kernels) == 0 {
		return fmt.Errorf("compute: expected at least one kernel")
	}
	names := make(map[string]string)
	declare := func(name, kind string) error {
		if name == "" {
			return fmt.Errorf("compute: empty %s name", kind)
		}
		if prev, ok := names[name]; ok {
			return fmt.Errorf("compute: duplicate %s %q (already declared as %s)", kind, name, prev)
		}
		names[name] = kind
		return nil
	}
	for _, s := range mod.Structs {
		if err := declare(s.Name, "struct"); err != nil {
			return err
		}
	}
	for _, c := range mod.Consts {
		if err := declare(c.Name, "constant"); err != nil {
			return err
		}
	}
	for _, b := range mod.Bindings {
		if err := declare(b.Name, "binding"); err != nil {
			return err
		}
		if b.Group < 0 || b.Binding < 0 {
			return fmt.Errorf("compute: negative group or slot for binding %q", b.Name)
		}
	}
	for _, k := range mod.Kernels {
		if err := declare(k.Name, "kernel"); err != nil {
			return err
		}
		for _, dim := range k.WorkgroupSize {
			if dim < 1 {
				return fmt.Errorf("compute: kernel %q needs positive workgroup dimensions", k.Name)
			}
		}
	}
	return sema.Errors(sema.Check(mod))
}

// Emit checks mod and emits wgsl, metal, glsl (compute) or gather (WebGL2
// fragment). GLSL and gather require exactly one kernel. Use EmitKernel
// to select one from a multi-kernel module.
func Emit(mod *ir.Module, target string) (string, error) {
	return EmitKernel(mod, target, "")
}

// EmitKernel checks the entire source before selecting one entry. An empty
// kernel selects the full module. Resource slots and declarations stay fixed.
func EmitKernel(mod *ir.Module, target, kernel string) (string, error) {
	if err := Check(mod); err != nil {
		return "", err
	}
	if kernel != "" {
		selected := *mod
		selected.Kernels = nil
		for _, k := range mod.Kernels {
			if k.Name == kernel {
				selected.Kernels = []ir.Kernel{k}
				break
			}
		}
		if len(selected.Kernels) == 0 {
			return "", fmt.Errorf("compute: unknown kernel %q", kernel)
		}
		mod = &selected
	}
	if (target == "glsl" || target == "gather") && len(mod.Kernels) != 1 {
		return "", fmt.Errorf("compute: %s requires one kernel, select it with -kernel", target)
	}
	switch target {
	case "wgsl":
		return wgsl.Emit(mod)
	case "metal":
		return metal.Emit(mod)
	case "glsl":
		return glsl.Emit(mod)
	case "gather":
		out, _, err := gather.Emit(mod, mod.Kernels[0].Name)
		return out, err
	default:
		return "", fmt.Errorf("compute: unknown target %q (want wgsl, glsl, metal or gather)", target)
	}
}

// EmitSPIRV returns validated Vulkan SPIR-V for a named kernel or the
// whole module when kernel is empty. It requires naga and spirv-val.
func EmitSPIRV(ctx context.Context, mod *ir.Module, kernel string) ([]byte, error) {
	source, err := EmitKernel(mod, "wgsl", kernel)
	if err != nil {
		return nil, err
	}
	return spirv.Emit(ctx, source)
}
