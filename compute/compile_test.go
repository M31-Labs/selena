package compute_test

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"m31labs.dev/selena/compute"
	"m31labs.dev/selena/compute/ir"
	"m31labs.dev/selena/internal/shadertest"
)

func TestComputeBackends(t *testing.T) {
	mod := ir.ScaleBias()
	for target, want := range map[string]string{
		"wgsl": "@compute", "glsl": "#version 450", "metal": "kernel void main",
		"gather": "texelFetch",
	} {
		s, err := compute.Emit(mod, target)
		if err != nil || !strings.Contains(s, want) {
			t.Errorf("%s: got %q, %v", target, s, err)
		}
	}
	if _, err := compute.Emit(ir.WorkgroupReduce(), "gather"); err == nil {
		t.Fatal("gather accepted a workgroup reduction")
	}
}

func TestComputeKernelSelection(t *testing.T) {
	mod := ir.ScaleBias()
	second := mod.Kernels[0]
	second.Name = "other"
	mod.Kernels = append(mod.Kernels, second)
	for _, target := range []string{"glsl", "gather"} {
		if _, err := compute.Emit(mod, target); err == nil {
			t.Errorf("%s accepted two kernels", target)
		}
		if _, err := compute.EmitKernel(mod, target, "other"); err != nil {
			t.Error(err)
		}
	}
	out, err := compute.EmitKernel(mod, "wgsl", "other")
	if err != nil || !strings.Contains(out, "fn other(") || strings.Contains(out, "fn main(") || len(mod.Kernels) != 2 {
		t.Fatalf("selection failed: %v\n%s", err, out)
	}
	if _, err := compute.EmitKernel(mod, "wgsl", "missing"); err == nil {
		t.Fatal("unknown entry silently accepted")
	}
}

func TestComputeCheck(t *testing.T) {
	collision := ir.ScaleBias()
	collision.Kernels[0].Name = collision.Bindings[0].Name
	zero := ir.ScaleBias()
	zero.Kernels[0].WorkgroupSize[0] = 0
	bad := ir.ScaleBias()
	bad.Bindings[1].Binding = bad.Bindings[0].Binding
	for _, mod := range []*ir.Module{nil, {}, zero, collision, bad} {
		if _, err := compute.Emit(mod, "wgsl"); err == nil {
			t.Errorf("accepted invalid module %+v", mod)
		}
	}
}

func TestComputeSPIRV(t *testing.T) {
	for _, tool := range []string{"naga", "spirv-val"} {
		if _, err := exec.LookPath(tool); err != nil {
			shadertest.Missing(t, tool)
		}
	}
	got, err := compute.EmitSPIRV(t.Context(), ir.WorkgroupReduce(), "")
	if err != nil || !bytes.Contains(got, []byte("reduce\x00")) {
		t.Fatalf("compute SPIR-V entry absent, err %v", err)
	}
}
