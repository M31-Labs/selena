package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"m31labs.dev/selena/adapter/kuda"
	"m31labs.dev/selena/compute/kernelsets"
)

const pulse = "../../../examples/kuda/pulse.sel"

func TestShaderPackage(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "out")
	var log bytes.Buffer
	if err := RunAs([]string{"-o", dir, pulse}, &log, "kuda shader"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "1 kernels, render=true") {
		t.Fatal(log.String())
	}
	body, err := os.ReadFile(filepath.Join(dir, "pipeline.kd"))
	if err != nil || !bytes.Contains(body, []byte("import std.selena")) {
		t.Fatalf("missing library import: %s %v", body, err)
	}
	if err := Run([]string{"-o", dir, pulse}, io.Discard); err == nil {
		t.Fatal("overwrote shader package")
	}
	t.Setenv("KUDA", filepath.Join(root, "absent"))
	broken := filepath.Join(root, "broken")
	if err := Run([]string{"-web", "-o", broken, pulse}, io.Discard); err == nil || !strings.Contains(err.Error(), "KUDA") {
		t.Fatal("expected an actionable compiler error", err)
	}
	if _, err := os.Stat(broken); !os.IsNotExist(err) {
		t.Fatal("published incomplete package")
	}
}

func TestKernelCatalog(t *testing.T) {
	var list bytes.Buffer
	if err := Run([]string{"-list"}, &list); err != nil {
		t.Fatal(err)
	}
	names := strings.Fields(list.String())
	if !slices.IsSorted(names) || !slices.Contains(names, "cull") || !slices.Contains(names, "skin") || !slices.Contains(names, "ocean_foam") || !slices.Contains(names, "fit_local_frames") {
		t.Fatalf("invalid kernel catalog %v", names)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "pkg")
			if err := Run([]string{"-o", dir, "-builtin", name}, io.Discard); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "plan.json"))
			if err != nil {
				t.Fatal(err)
			}
			var plan kuda.Plan
			if err := json.Unmarshal(data, &plan); err != nil || plan.Compute == nil || len(plan.Compute.Kernels) == 0 || plan.Render != nil {
				t.Fatalf("invalid built-in %s: %v", name, err)
			}
		})
	}
	if _, err := kernelsets.Builtin("not-a-kernel"); err == nil {
		t.Fatal("accepted unknown kernel")
	}
}

func TestKudaWASM(t *testing.T) {
	tool := os.Getenv("KUDA")
	if tool == "" {
		if _, err := exec.LookPath("kuda"); err != nil {
			t.Skip("Kuda compiler unavailable")
		}
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node unavailable")
	}
	root := t.TempDir()
	paths := map[string]string{"pulse": pulse, "material": "../../../examples/defaults.sel", "compute": "../../../compute/parse/testdata/cull.elio"}
	multi := filepath.Join(root, "multi.sel")
	if err := os.WriteFile(multi, []byte(`compute {
      @workgroup(32) kernel first(gid: global_invocation_id) { }
      @workgroup(8, 4, 1) kernel second(gid: global_invocation_id) { }
    }`), 0600); err != nil {
		t.Fatal(err)
	}
	paths["multi"] = multi
	for name, src := range paths {
		args := []string{"-web", "-o", filepath.Join(root, name), src}
		if os.Getenv("KUDA_STDLIB") == "1" {
			args = append([]string{"-stdlib"}, args...)
		}
		if err := Run(args, io.Discard); err != nil {
			t.Fatal(name, err)
		}
	}
	cmd := exec.Command(node, "--input-type=module", "-e", `
        import {readFileSync as read} from "node:fs";
        import assert from "node:assert/strict";
        import {loadSelena,decodeCommands} from "./pulse/selena.mjs";
        async function load(name) {
            const mod=await WebAssembly.compile(read(name+"/selena.wasm"));
            assert.deepEqual(WebAssembly.Module.imports(mod),[]);
            const api=await loadSelena(mod);
            assert.deepEqual(api.plan,JSON.parse(read(name+"/plan.json")));
            return api;
        }
        const p=await load("pulse");
        assert.deepEqual(p.frame({width:65,instances:65}),[{kernel:0,x:2,y:1,z:1},{draw:true,vertices:3,instances:65}]);
        assert.equal(p.frame({width:0})[0].x,0);
        assert.throws(()=>p.frame({width:65535*64+1}),RangeError);
        assert.throws(()=>p.frame({height:-1}),RangeError);
        assert.throws(()=>decodeCommands(new Uint8Array(19)));
        assert.throws(()=>decodeCommands(new Uint8Array(20)));
        const m=await load("material");
        const block=m.plan.layout.uniformBlock;
        const f=block.fields.find(f=>f.name==="gain");
        assert.equal(new DataView(m.defaults.buffer).getFloat32(f.offset,true),1);
        assert.deepEqual(m.frame(),[{draw:true,vertices:3,instances:1}]);
        assert.equal((await load("compute")).frame({width:128})[0].x,2);
        const multi=await load("multi");
        assert.deepEqual(multi.frame({width:65,height:5}),[{kernel:0,x:3,y:5,z:1},{kernel:1,x:9,y:2,z:1}]);
        assert.throws(()=>multi.frame({width:65535*8+1}),RangeError);
    `)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("WASM: %v\n%s", err, out)
	}
}

func TestSceneWebBuild(t *testing.T) {
	if os.Getenv("KUDA_STDLIB") != "1" {
		t.Skip("requires Kuda with std.selena and x.scene3d")
	}
	dir := filepath.Join(t.TempDir(), "scene")
	if err := RunAs([]string{"-web", "-scene", "-o", dir, "../../../examples/kuda/scene.sel"}, io.Discard, "kuda shader"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"scene.js", "scene.mjs", "scene.wasm", "plan.json", "index.html", "scene.digest", "render.wgsl", "device.mjs"} {
		if st, err := os.Stat(filepath.Join(dir, name)); err != nil || st.Size() == 0 {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	if node, err := exec.LookPath("node"); err == nil {
		cmd := exec.Command(node, "../../../examples/kuda/scene/verify.mjs", filepath.Join(dir, "scene.wasm"), filepath.Join(dir, "plan.json"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Scene3D replay: %v\n%s", err, out)
		}
	}
}
