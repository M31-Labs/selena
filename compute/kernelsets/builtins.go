package kernelsets

import (
	"fmt"
	"maps"
	"slices"

	"m31labs.dev/selena/compute/ir"
	"m31labs.dev/selena/compute/stdlib"
)

// Each factory returns fresh IR. Listing the catalog does not parse or
// compile the kernel sources. Selecting one never builds its siblings.
var builtins = func() map[string]func() (*ir.Module, error) {
	all := map[string]func() (*ir.Module, error){
		"cull":           stdlib.GPUDrivenCull,
		"hiz_downsample": stdlib.GPUDrivenHiZDownsample,
	}
	for name, build := range map[string]func() *ir.Module{
		"reduce": stdlib.Reduce, "scan": stdlib.Scan, "compact": stdlib.Compact, "sort": stdlib.Sort,
		"particle_update": stdlib.ParticleUpdate, "skin": stdlib.Skin,
		"galaxy_update": stdlib.GalaxyParticleUpdate, "galaxy_simulate": stdlib.GalaxyParticleSimulate,
	} {
		all[name] = func() (*ir.Module, error) { return build(), nil }
	}
	for _, k := range oceanKernels {
		all[k.name] = k.build
	}
	for _, k := range DeformableKernelSpecs() {
		all[k.Name] = k.Build
	}
	for _, n := range []int{64, 128, 256} {
		all[fmt.Sprintf("fft_compute_%d", n)] = func() (*ir.Module, error) { return stdlib.FFT2DCompute(n) }
	}
	return all
}()

// Builtins lists individual shader library kernels in lexical order.
func Builtins() []string { return slices.Sorted(maps.Keys(builtins)) }

// Builtin builds a single kernel for use with the compute or pipeline API.
func Builtin(name string) (*ir.Module, error) {
	f := builtins[name]
	if f == nil {
		return nil, fmt.Errorf("unknown built-in kernel %q (use -list)", name)
	}
	return f()
}
