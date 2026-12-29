import assert from "node:assert/strict";
import {test} from "node:test";
import {createDevicePipeline} from "./runtime.mjs";
import {createStream, renderDescriptor, requiredFeatures, requiredLimits} from "./device.mjs";

// A recording WebGPU device isolates command order and resource identity.
// Actual WGSL compilation and rendering are covered by the GPU integration.
function fixture() {
  const events = [];
  const groups = [];
  const layouts = [];
  const pipelines = [];
  const device = {
    limits: {maxComputeWorkgroupsPerDimension: 65535},
    pushErrorScope() { this.depth = (this.depth || 0) + 1; },
    async popErrorScope() { this.depth--; return this.error; },
    createShaderModule({code}) {
      return {getCompilationInfo: async () => ({
        messages: code === "bad" ? [{type: "error", message: "bad shader", lineNum: 4, linePos: 8}] : [],
      })};
    },
    createBindGroupLayout(desc) { layouts.push(desc.entries); return desc; },
    createPipelineLayout(desc) { return desc; },
    createBindGroup(desc) { groups.push(desc); return desc; },
    async createRenderPipelineAsync(desc) {
      pipelines.push(desc);
      return {name: desc.vertex.entryPoint, getBindGroupLayout: i => desc.layout.bindGroupLayouts[i]};
    },
    async createComputePipelineAsync(desc) {
      pipelines.push(desc);
      return {name: desc.compute.entryPoint, getBindGroupLayout: i => desc.layout.bindGroupLayouts[i]};
    },
  };
  function begin(type, desc) {
    events.push([type, desc]);
    return new Proxy({}, {
      get(_, name) { return (...args) => events.push([name, ...args]); },
    });
  }
  const encoder = {
    beginComputePass: () => begin("compute"),
    beginRenderPass: desc => begin("render", desc),
  };
  const compute = {
    source: "compute", kernels: [{name: "motion"}, {name: "cull"}],
    groups: [[{name: "vertices", binding: 0, kind: "storage"}]],
  };
  const render = {
    source: "render", vertex: "vs", fragment: "fs",
    buffers: [{name: "vertices", arrayStride: 12, attributes: [{shaderLocation: 0, offset: 0, format: "float32x3"}]}],
    groups: [[], [{name: "uniforms", binding: 0, kind: "uniform"}]],
  };
  const resources = {vertices: {}, uniforms: {}, indices: {}, args: {size: 64}};
  const pass = {
    colorAttachments: [{loadOp: "clear", storeOp: "discard"}],
    depthStencilAttachment: {depthLoadOp: "clear", depthStoreOp: "discard", stencilReadOnly: true},
  };
  return {device, events, groups, layouts, pipelines, encoder, compute, render, resources, pass};
}

test("compute writes into the draw buffer, group gaps and cached objects survive replay", async () => {
  const f = fixture();
  const pipeline = await createDevicePipeline(f.device, f);
  const commands = [{kernel: 0, x: 2}, {kernel: 1, x: 3, y: 2}, {draw: true, vertices: 3}];
  const encode = () => pipeline.encode(f.encoder, commands, f.resources, f.pass);
  await encode();
  assert.deepEqual(f.events.map(e => e[0]), [
    "compute", "setBindGroup", "setPipeline", "dispatchWorkgroups", "setPipeline", "dispatchWorkgroups", "end",
    "render", "setPipeline", "setVertexBuffer", "setBindGroup", "setBindGroup", "draw", "end",
  ]);
  assert.equal(f.events[1][2].entries[0].resource.buffer, f.events[9][2]);
  assert.equal(f.events[4][1].name, "cull");
  assert.deepEqual(f.events[5], ["dispatchWorkgroups", 3, 2, 1]);
  assert.deepEqual(f.events[10][2].entries, []);
  assert.equal(f.events[11][2].entries[0].resource.buffer, f.resources.uniforms);
  await encode();
  assert.equal(f.pipelines.length, 3);
  assert.equal(f.groups.length, 3);
  f.resources.vertices = {};
  await encode();
  assert.equal(f.groups.length, 4);
  assert.equal(f.groups.at(-1).entries[0].resource.buffer, f.resources.vertices);
  assert.equal(f.device.depth, 0);
});

test("index and indirect arguments, interleaved compute and raster, preserve previous attachments", async () => {
  const f = fixture();
  const pipeline = await createDevicePipeline(f.device, f);
  const original = structuredClone(f.pass);
  await pipeline.encode(f.encoder, [
    {draw: true, vertices: 9, instances: 4, index: "indices", indexFormat: "uint16"},
    {draw: true, indirect: "args"},
    {kernel: 1, indirect: "args", offset: 16},
    {draw: true, index: "indices", indirect: "args", offset: 32},
  ], f.resources, f.pass);
  const draws = f.events.filter(e => /^draw|^dispatch|^setIndex/.test(e[0]));
  assert.deepEqual(draws, [
    ["setIndexBuffer", f.resources.indices, "uint16"], ["drawIndexed", 9, 4],
    ["drawIndirect", f.resources.args, 0], ["dispatchWorkgroupsIndirect", f.resources.args, 16],
    ["setIndexBuffer", f.resources.indices, "uint32"], ["drawIndexedIndirect", f.resources.args, 32],
  ]);
  const [first, second] = f.events.filter(e => e[0] === "render").map(e => e[1]);
  assert.deepEqual(first.colorAttachments, [{loadOp: "clear", storeOp: "store"}]);
  assert.deepEqual(second.colorAttachments, [{loadOp: "load", storeOp: "discard"}]);
  assert.equal(first.depthStencilAttachment.depthStoreOp, "store");
  assert.equal(second.depthStencilAttachment.depthLoadOp, "load");
  assert.deepEqual(f.pass, original);
});

test("render descriptors preserve resource types, blend, depth and vertex-only storage", () => {
  const f = fixture();
  const kinds = ["texture", "texture-depth", "texture-depth-array", "texture-cube",
    "texture-unfilterable", "sampler", "non-filtering-sampler", "read-only-storage"];
  f.render.vertex = "vertexStorageMain";
  f.render.groups = [kinds.map((kind, binding) => ({name: kind, kind, binding}))];
  Object.assign(f.render, {blend: "alpha", depthTest: true});
  const desc = renderDescriptor(f.device, f.render, {}, {format: "rgba8unorm"});
  const entries = f.layouts[0];
  assert.deepEqual(entries[2].texture, {viewDimension: "2d-array", sampleType: "depth"});
  assert.equal(entries[3].texture.viewDimension, "cube");
  assert.equal(entries[4].texture.sampleType, "unfilterable-float");
  assert.equal(entries[6].sampler.type, "non-filtering");
  assert.equal(entries[7].visibility, 1);
  assert.equal(desc.fragment.targets[0].format, "rgba8unorm");
  assert.equal(desc.fragment.targets[0].blend.color.srcFactor, "src-alpha");
  assert.equal(desc.depthStencil.depthCompare, "less");
  assert.equal(desc.depthStencil.depthWriteEnabled, false);
});

test("only the requested stage needs bound resources", async () => {
  const f = fixture();
  f.compute.groups = [[{name: "image", binding: 1, kind: "storage-texture", format: "rgba16float"}]];
  const pipeline = await createDevicePipeline(f.device, f);
  const image = {};
  await pipeline.encode(f.encoder, [{kernel: 0, x: 4}], {image});
  assert.equal(f.groups[0].entries[0].resource, image);
  assert.equal(f.groups[0].layout.entries[0].storageTexture.format, "rgba16float");
  await pipeline.encode(f.encoder, [{draw: true, vertices: 3}], f.resources, f.pass);
});

test("reject invalid commands before recording a partial frame", async () => {
  const f = fixture();
  const {encode} = await createDevicePipeline(f.device, f);
  for (const command of [
    {draw: true, kernel: 0}, {kernel: 2}, {kernel: 0, x: -1}, {kernel: 0, x: 65536},
    {draw: true, vertices: 1.5}, {draw: true, indirect: "args", offset: 3},
    {draw: true, index: "indices", indirect: "args", offset: 48},
    {draw: true, index: "indices", indexFormat: "uint8", vertices: 4},
    {draw: true, index: "toString", vertices: 1},
  ]) {
    assert.throws(() => encode(f.encoder, [{kernel: 0, x: 1}, command], f.resources, f.pass));
  }
  assert.throws(() => encode(f.encoder, [{draw: true, vertices: 3}], f.resources), /render pass/);
  assert.throws(() => encode(f.encoder, [{kernel: 0, x: 1}], {}), /vertices/);
  assert.deepEqual(f.events, []);
  assert.equal(f.device.depth, 0);
});

test("shader diagnostics, malformed bindings and device validation are visible to callers", async () => {
  const f = fixture();
  await assert.rejects(createDevicePipeline(f.device, {render: {source: "bad"}}), /4:8 bad shader/);
  const duplicate = {name: "buffer", kind: "uniform", binding: 1};
  await assert.rejects(createDevicePipeline(f.device, {render: {groups: [[duplicate, duplicate]]}}), /duplicate/);
  await assert.rejects(createDevicePipeline(f.device, {render: {groups: [[{...duplicate, kind: "bogus"}]]}}), /unsupported/);
  const {encode} = await createDevicePipeline(f.device, {compute: f.compute});
  f.device.error = {message: "buffer has incompatible usage"};
  await assert.rejects(encode(f.encoder, [{kernel: 0, x: 1}], f.resources), /incompatible usage/);
  assert.equal(f.device.depth, 0);
});

test("prepare captures resources and commands once, record is synchronous across frames", async () => {
  const f = fixture();
  const pipeline = await createDevicePipeline(f.device, f);
  const commands = [
    {kernel: 0, x: 8}, {kernel: 1, indirect: "args", offset: 16},
    {draw: true, index: "indices", indirect: "args", offset: 32},
    {draw: true, vertices: 6, instances: 2},
  ];
  const {vertices, uniforms, args, indices} = f.resources;
  const {record} = await pipeline.prepare(commands, f.resources);
  assert.equal(f.events.length, 0);
  assert.equal(f.groups.length, 3);
  assert.equal(f.device.depth, 0);
  // Reuse the caller's command list, then replace the pipeline's binding cache.
  commands[0].x = 123;
  commands[1].offset = 0;
  commands[3].vertices = 123;
  commands.length = 0;
  Object.assign(f.resources, {vertices: {}, uniforms: {}, args: {size: 64}, indices: {}});
  await pipeline.prepare([{kernel: 0, x: 1}, {draw:true, vertices:3}], f.resources);
  assert.equal(f.groups.length, 5);
  f.device.pushErrorScope = f.device.createBindGroup = () => assert.fail("per-frame device work");
  assert.throws(() => record(f.encoder), /render pass/);
  assert.equal(f.events.length, 0);
  for (let i = 0; i < 3; ++i) {
    const pass = {colorAttachments: [{view: {frame: i}}]};
    assert.equal(record(f.encoder, pass), undefined);
    const find = name => f.events.find(e => e[0] === name);
    assert.equal(find("render")[1], pass);
    assert.equal(find("setBindGroup")[2].entries[0].resource.buffer, vertices);
    assert.equal(find("setVertexBuffer")[2], vertices);
    assert.equal(f.events.filter(e => e[0] === "setBindGroup").at(-1)[2].entries[0].resource.buffer, uniforms);
    assert.equal(find("setIndexBuffer")[1], indices);
    assert.deepEqual(find("dispatchWorkgroups").slice(1), [8,1,1]);
    assert.equal(find("dispatchWorkgroupsIndirect")[1], args);
    assert.deepEqual(find("dispatchWorkgroupsIndirect").slice(2), [16]);
    assert.equal(find("drawIndexedIndirect")[1], args);
    assert.deepEqual(find("drawIndexedIndirect").slice(2), [32]);
    assert.deepEqual(find("draw").slice(1), [6,2]);
    f.events.length = 0;
  }
});

test("prepared interleaved passes reuse dictionaries while attachments change", async () => {
  const f = fixture();
  const {prepare} = await createDevicePipeline(f.device, f);
  const {record} = await prepare([
    {draw:true, vertices:3}, {kernel:0, x:1}, {draw:true, vertices:6},
  ], f.resources);
  f.pass.colorAttachments[0].resolveTarget = {};
  const original = structuredClone(f.pass);
  record(f.encoder, f.pass);
  const renders = () => f.events.filter(e => e[0] === "render").map(e => e[1]);
  const [first, last] = renders();
  assert.equal(first.colorAttachments[0].storeOp, "store");
  assert.equal(last.colorAttachments[0].loadOp, "load");
  assert.deepEqual(f.pass, original);
  f.events.length = 0;
  const view = {};
  record(f.encoder, {colorAttachments:[{view, loadOp:"load", storeOp:"store"}]});
  assert.equal(renders()[0], first);
  assert.equal(renders()[1], last);
  for (const pass of renders()) {
    assert.equal(pass.colorAttachments[0].resolveTarget, undefined);
    assert.equal(pass.colorAttachments[0].view, view);
    assert.equal(pass.depthStencilAttachment, undefined);
  }
});

test("prepare validates once before compute-only replay", async () => {
  const f = fixture();
  const {prepare} = await createDevicePipeline(f.device, {compute: f.compute});
  await assert.rejects(prepare([{kernel: 0, x: -1}], f.resources), /workgroups/);
  await assert.rejects(prepare([{kernel: 0, x: 1}], {}), /vertices/);
  f.device.error = {message: "buffer binding validation"};
  await assert.rejects(prepare([{kernel: 0, x: 1}], f.resources), /buffer binding/);
  assert.equal(f.device.depth, 0);
  assert.deepEqual(f.events, []);
  f.device.error = null;
  const {record} = await prepare([{kernel:1, x:4}], f.resources);
  assert.equal(f.groups.length, 2, "invalid bind group was cached after the validation error");
  record(f.encoder);
  assert.deepEqual(f.events.at(-2), ["dispatchWorkgroups",4,1,1]);
});

test("device budgets use the maximum across stages and flag insufficient devices", async () => {
  const {device, compute, render} = fixture();
  compute.groups = [Array.from({length:10}, (_,binding) => ({name:"data"+binding, binding,
    kind:binding < 6 ? "read-only-storage" : "storage"}))];
  const plan = {compute, render};
  assert.deepEqual(requiredLimits(plan,plan), {maxStorageBuffersPerShaderStage:10,maxUniformBuffersPerShaderStage:1});
  device.limits.maxStorageBuffersPerShaderStage = 8;
  await assert.rejects(createDevicePipeline(device,plan), /maxStorageBuffersPerShaderStage = 10, device has 8/);
  device.limits.maxStorageBuffersPerShaderStage = 10;
  await createDevicePipeline(device,plan);
});

test("fragment locations select target formats and preserve sparse attachments", async () => {
  const f = fixture();
  f.render.outputs = [
    {name:"hits", location:3, type:"uint"},
    {name:"weight", location:1, type:"float"},
  ];
  const pipeline = await createDevicePipeline(f.device, f);
  assert.deepEqual(f.pipelines.at(-1).fragment.targets, [
    null, {format:"r16float"}, null, {format:"r32uint"},
  ]);
  const options = {formats:[null,"r32float",null,"r16uint"]};
  const desc = renderDescriptor(f.device, f.render, {}, options);
  assert.deepEqual(desc.fragment.targets, [null, {format:"r32float"}, null, {format:"r16uint"}]);
  const pass = {colorAttachments:[null, {loadOp:"clear",storeOp:"discard"}, null, {loadOp:"load",storeOp:"store"}]};
  const {record} = await pipeline.prepare([
    {draw:true, vertices:3}, {kernel:0, x:1}, {draw:true, vertices:3},
  ], f.resources);
  record(f.encoder, pass);
  const draws = f.events.filter(e => e[0] === "render");
  for (const [,desc] of draws) {
    assert.equal(desc.colorAttachments[0], null);
    assert.equal(desc.colorAttachments[2], null);
    assert.equal(desc.colorAttachments[3].storeOp, "store");
  }
  assert.equal(draws[0][1].colorAttachments[1].storeOp, "store");
  assert.equal(draws[1][1].colorAttachments[1].loadOp, "load");
});

test("typed defaults, legacy formats and depth-only targets", () => {
  const {device, render} = fixture();
  const targetFormats = options => renderDescriptor(device, render, {}, options).fragment.targets.map(t => t.format);
  assert.deepEqual(targetFormats(), ["bgra8unorm"]);
  assert.deepEqual(targetFormats({formats:["rgba8unorm"]}), ["rgba8unorm"]);
  render.outputs = ["color","vec2","vec4","int"].map((type,location) => ({name:type,type,location}));
  assert.deepEqual(targetFormats({format:"rgba16float"}), ["rgba16float","rg16float","rgba16float","r32sint"]);
  render.outputs = [];
  render.depthWrite = true;
  assert.deepEqual(targetFormats(), []);
  assert.equal(renderDescriptor(device, render, {}).depthStencil.depthWriteEnabled, true);
});

test("RGB outputs negotiate the optional render attachment feature", async () => {
  const f = fixture();
  const feature = "rg11b10ufloat-renderable";
  assert.deepEqual(requiredFeatures(f), []);
  f.render.outputs = [{name:"albedo", type:"vec3", location:0}];
  assert.deepEqual(requiredFeatures(f, f, {compute:f.compute}), [feature]);
  f.device.features = new Set();
  await assert.rejects(createDevicePipeline(f.device, f), /rg11b10ufloat-renderable/);
  f.device.features.add(feature);
  await createDevicePipeline(f.device, f);
  assert.deepEqual(f.pipelines.at(-1).fragment.targets, [{format:"rg11b10ufloat"}]);
});

test("reject malformed render outputs, incompatible formats and integer blending", () => {
  const {device, render} = fixture();
  const output = {name:"weight", type:"float", location:1};
  for (const outputs of [
    null, {}, [null], [{...output, name:""}], [{...output, type:"bool"}],
    [{...output, location:4}], [{...output, location:-1}], [{...output, location:1.5}],
    [output, {...output, name:"other"}], [output, {...output, location:2}],
  ]) {
    assert.throws(() => renderDescriptor(device, {...render, outputs}, {}), /fragment output/);
  }
  render.outputs = [output];
  for (const formats of ["r16float", ["r16float"], [null,"rgba16float"], [null,"r32sint"], [null,"bogus"]]) {
    assert.throws(() => renderDescriptor(device, render, {}, {formats}), /format/);
  }
  render.outputs = [{...output, type:"int"}];
  assert.throws(() => renderDescriptor(device, render, {}, {formats:[null,"r32uint"]}), /format/);
  render.blend = "alpha";
  assert.throws(() => renderDescriptor(device, render, {}), /opaque/);
});

test("screen alpha applies only to targets with a source alpha", () => {
  const {device, render} = fixture();
  render.blend = "alpha";
  render.outputs = [{name:"albedo", type:"vec4", location:0}, {name:"normal", type:"vec2", location:1}];
  const {targets} = renderDescriptor(device,render,{}).fragment;
  assert.equal(targets[0].blend.color.srcFactor, "src-alpha");
  assert.deepEqual(targets[1], {format:"rg16float"});
});

test("three feedback maps can finish out of order without stalling WebGPU draws", async t => {
  // The real Wasm producer checks the queue and serials in gpucheck.
  // Here the stub records which raw packets made it through the bridge.
  const memory = new WebAssembly.Memory({initial:1});
  const plan = new TextEncoder().encode(JSON.stringify({
    schema:"selena.kuda.v1", compute:{kernels:[{name:"test"}]},
  }));
  new Uint8Array(memory.buffer).set(plan);
  const events = [], buffers = [], maps = [];
  let draws = 0;
  const exports = {
    memory, plan:() => BigInt(plan.length) << 32n,
    scene_frame() { return 96; },
    scene_feedback(state,packet) {
      events.push(new Uint8Array(memory.buffer)[Number(packet & 0xffffffffn)]);
      return 1;
    },
  };
  t.mock.method(WebAssembly,"instantiate",async () => ({instance:{exports}}));
  for (const [name,flags] of Object.entries({
    GPUBufferUsage:{STORAGE:128,COPY_SRC:4,COPY_DST:8,MAP_READ:1}, GPUMapMode:{READ:1},
  })) {
    const previous = Object.getOwnPropertyDescriptor(globalThis,name);
    Object.defineProperty(globalThis,name,{value:flags, configurable:true});
    t.after(() => {
      if (previous) Object.defineProperty(globalThis,name,previous);
      else delete globalThis[name];
    });
  }
  const device = {
    createBuffer({size,usage}) {
      assert.equal(size,64);
      assert.equal(usage,9);
      const buffer = {
        bytes:new Uint8Array(size),
        mapAsync:() => new Promise(resolve => maps.push(resolve)),
        getMappedRange() { return this.bytes.buffer; },
        unmap() { this.bytes.fill(0); },
        destroy() { this.destroyed = true; },
      };
      buffers.push(buffer);
      return buffer;
    },
    createCommandEncoder() {
      return {
        copyBufferToBuffer(src,a,dst,b,n) { assert.equal(n,64); dst.bytes[0] = draws; },
        finish() { return {}; },
      };
    },
    queue:{submit() {}},
  };
  const stream = await createStream(config => {
    config.onGPUBuffer(1,{size:64,usage:132});
    return {replay() { draws++; return 96; }, close() {}};
  }, device,"rgba8unorm",new Uint8Array());
  for (let i = 0; i < 4; i++) stream.draw({});
  assert.equal(draws,4);
  assert.equal(buffers.length,3);
  assert.equal(maps.length,3);
  maps[2]();
  assert.equal((await stream.readFeedback())[0],3);
  stream.draw({});
  assert.equal(buffers.length,3);
  assert.equal(maps.length,4);
  maps[0]();
  maps[3]();
  assert.equal((await stream.readFeedback())[0],5);
  assert.deepEqual(events,[3,1,5]);
  stream.destroy();
  maps[1]();
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(buffers.every(b => b.destroyed),true);
  assert.deepEqual(events,[3,1,5]);
});
