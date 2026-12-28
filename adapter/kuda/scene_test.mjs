import assert from "node:assert/strict";
import {test} from "node:test";
import {createSelenaScene} from "./scene.mjs";

function fixture() {
  return {
    schema:"selena.kuda.v1",
    render:{
      source:"inline", vertex:"vs", fragment:"fs", blend:"opaque",
      depthTest:false, depthWrite:false,
      groups:[[{name:"uniforms",kind:"uniform",binding:0}]],
      buffers:[{name:"instances",arrayStride:16,stepMode:"instance",
        attributes:[{shaderLocation:0,offset:0,format:"float32x4"}]}],
    },
    layout:{
      kind:"mesh", entryPoints:{vertex:"vs",fragment:"fs"},
      instanceAttributes:[{name:"pose",type:"vec4",offset:0,location:0}], instanceStride:16,
      wgsl:{group:0,binding:0},
      uniformBlock:{size:128,fields:[{name:"tint",type:"vec4",offset:112,size:16}]},
    },
  };
}

test("the stock scene receives a descriptor factory at ID 1 and keeps its other options", async () => {
  const gpuDevice = {createPipelineLayout: d=>d, createBindGroupLayout:d=>d};
  const options = {
    wasm:new Uint8Array(32), gpuDevice, gpuContext:{}, gpuFormat:"rgba8unorm",
    onGPUError:assert.fail, gpuPipelines:{2:()=>{}},
  };
  const upstream = {frame(){},close(){}};
  const scene = await createSelenaScene(async cfg => {
    for (const key of ["gpuDevice","gpuContext","gpuFormat","onGPUError","wasm"]) {
      assert.equal(cfg[key], options[key]);
    }
    assert.equal(cfg.gpuPipelines[2], options.gpuPipelines[2]);
    const module = {};
    const desc = cfg.gpuPipelines[1](gpuDevice, module, cfg.gpuFormat);
    assert.equal(desc.vertex.module, module);
    assert.equal(desc.fragment.module, module);
    assert.equal(desc.vertex.buffers[0].arrayStride, 16);
    assert.equal(desc.vertex.buffers[0].stepMode, "instance");
    assert.equal(desc.layout.bindGroupLayouts[0].entries[0].buffer.type, "uniform");
    assert.equal(desc.depthStencil, undefined);
    assert.deepEqual(desc.fragment.targets, [{format:"rgba8unorm"}]);
    return upstream;
  }, fixture(), options);
  assert.equal(scene, upstream);
  assert.equal(options.gpuPipelines[1], undefined);
});

test("incompatible scene profiles fail before starting the upstream player", async () => {
  for (const mutate of [
    p=>p.schema="unknown", p=>p.compute={}, p=>p.layout.kind="surface",
    p=>p.render.depthTest=true, p=>p.render.depthWrite=true, p=>p.render.blend="alpha",
    p=>p.render.outputs=[], p=>p.render.fragment="other", p=>p.render.buffers[0].stepMode="vertex",
    p=>p.render.buffers[0].arrayStride=32, p=>p.render.buffers[0].attributes[0].shaderLocation=1,
    p=>p.layout.instanceAttributes[0].offset=4, p=>p.layout.uniformBlock.size=112,
    p=>p.layout.uniformBlock.fields[0].offset=96, p=>p.render.groups[0][0].binding=1,
    p=>p.layout.wgsl.group=2,
  ]) {
    const plan = fixture();
    mutate(plan);
    await assert.rejects(createSelenaScene(assert.fail, plan), /x\.scene3d requires/);
  }
  await assert.rejects(createSelenaScene(assert.fail, fixture(), {gpuPipelines:{1:()=>{}}}), /already registered/);
});
