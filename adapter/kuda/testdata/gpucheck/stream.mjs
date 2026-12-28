// node adapter/kuda/testdata/gpucheck/stream.mjs <Tideglass bundle>
// Exercise the freestanding Kuda ABI and generated KGPU player. Only the
// WebGPU device is simulated here. tideglass.mjs checks pixels in a browser.
import assert from "node:assert/strict";
import {createHash} from "node:crypto";
import {readFileSync} from "node:fs";
import {resolve, sep} from "node:path";
import {pathToFileURL} from "node:url";

assert.equal(process.argv.length, 3, "expected the Tideglass bundle directory");
const root = pathToFileURL(resolve(process.argv[2]) + sep);
const {decodeKGPU, createGPUPlayer} = await import(new URL("kgpu.mjs", root));
const producer = new URL("producer.wasm", root);
const bytes = readFileSync(producer);
const {module:wasm,instance:{exports:api}} = await WebAssembly.instantiate(bytes, {});
assert.deepEqual(WebAssembly.Module.imports(wasm),[],"producer must run without host imports");
const slice = (p,n) => BigInt(p) | BigInt(n) << 32n;
const side = 192, grid = 256, pitch = 16 * grid;
const h = n => 0x10000 + n;
const words = (frame,op) => frame.records.filter(r => r.op === op).map(r => r.w);
const writes = frame => frame.records.filter(r => r.op === 48);
assert.equal(api.resolution(), grid);
assert.deepEqual([1,2,3,4].map(api.gpu_format), [0,3,0,0]);
assert.equal(api.gpu_plan(0) >> 32n, 0n);
const descriptors = [1,2,3].map(id => {
  const span = api.gpu_plan(id);
  const data = new Uint8Array(api.memory.buffer, Number(span & 0xffffffffn), Number(span >> 32n));
  return new TextDecoder().decode(data);
});
const plans = descriptors.map(text => JSON.parse(text));
assert.deepEqual(plans.map(p => p.layout.kind), ["feedback","screen","post"]);
assert.equal(plans[1].render.outputs.length, 2);
const impulse = plans[0].layout.uniformBlock.fields.find(f => f.name === "impulse");
assert.equal(impulse.size, 16);

const base = api.memory.grow(2) * 65536;
const state = new Uint8Array(api.memory.buffer, base, 32);
const packet = new DataView(api.memory.buffer, base+32, 16);
const out = new Uint8Array(api.memory.buffer, base+64, 65552);
function frame({size=side,x=-1,y=-1,capacity=65536,input=12,storage=32}={}, invalid=false) {
  packet.setUint32(0,size,true);
  packet.setFloat32(4,x,true);
  packet.setFloat32(8,y,true);
  const before = state.slice();
  out.fill(0xad,capacity);
  const n = api.scene_frame(slice(base,storage),slice(base+32,input),slice(base+64,capacity));
  assert.ok(out.subarray(capacity).every(b => b === 0xad), "output overrun");
  if (invalid) {
    assert.equal(n,0,"accepted invalid input");
    assert.deepEqual(state,before,"failed frame changed producer state");
    return;
  }
  assert.ok(n > 0 && n <= capacity);
  const data = out.slice(0,n);
  return {...decodeKGPU(data),data};
}

for (const bad of [{storage:31},{input:11},{input:13},{size:0},{size:8193},{capacity:256},
    {x:NaN,y:0},{x:0,y:Infinity},{x:1.1,y:0.5},{x:0.5,y:-0.1}]) frame(bad,true);
const first = frame();
const sourceBytes = first.records.filter(r=>r.op===17)
  .reduce((sum,r)=>sum+Math.ceil(r.data.length/16)*16,0);
assert.equal(first.data.length,2160+sourceBytes);
const pointer = {x:0.25,y:0.75};
frame({size:256},true);
frame({...pointer,capacity:128},true);
const second = frame(pointer);
assert.equal(second.data.length,592);
frame({capacity:second.data.length-1},true);
const third = frame({capacity:second.data.length});
assert.equal(third.data.length,second.data.length);
assert.deepEqual(words(first,18).map(w=>[w[1],w[3]]), [[1,1],[0,2],[0,3]]);
assert.deepEqual(words(first,21).map(w=>w.slice(1,5)), [[grid,grid,1,10],[side,side,1,3],[side,side,1,3]]);
assert.deepEqual(words(first,16).map(w=>w.slice(1)), [
  ...plans.map(p=>[p.layout.uniformBlock.size,72]),[16,72],[grid*pitch,132],[grid*pitch,132],
]);
assert.deepEqual(writes(first).map(({w})=>[w[0],w[1]]),
  [[h(10),0],[h(7),0],[h(8),0],[h(9),0],[h(7),impulse.offset]]);
const dimensions = writes(first)[0].data;
assert.deepEqual(new Uint32Array(dimensions.buffer,dimensions.byteOffset,4),Uint32Array.of(grid,grid,grid*grid,0));
// Compact descriptors omit WGSL. Each module must still reach its declared
// entry points from a single inline shader record.
assert.equal(words(first,17).length,3);
const stages = new Map();
for (const [i,p] of plans.entries()) {
  const stage = p.compute ?? p.render;
  const source = first.records.find(r=>r.op===17 && r.w[0]===h(i+1));
  const shader = new TextDecoder("utf-8",{fatal:true}).decode(source.data);
  assert.equal(stage.source,"","descriptor duplicates WGSL");
  const full = descriptors[i].replace('"source":""', () => '"source":'+JSON.stringify(shader));
  stages.set(["step.sel","water.sel","finish.sel"][i],createHash("sha256").update(full).digest());
  const uniforms = p.layout.uniformBlock;
  const expected = new Uint8Array(uniforms.size);
  const packed = new DataView(expected.buffer);
  for (const {name,values} of uniforms.defaults ?? []) {
    const field = uniforms.fields.find(f => f.name === name);
    values.forEach((value,j) => packed.setFloat32(field.offset + 4*j, value, true));
  }
  assert.deepEqual(writes(first)[i+1].data,expected,"incorrect packed defaults for " + p.layout.material);
  for (const name of p.compute ? [stage.kernels[0].name] : [stage.vertex,stage.fragment]) {
    assert.ok(shader.includes("fn "+name+"("),"missing shader entry "+name);
  }
}

const identity = createHash("sha256");
for (const file of [...stages.keys()].sort()) identity.update(file).update(stages.get(file));
const digest = new Uint8Array(identity.digest());
const frames = [first,second,third];
for (const [tick,f] of frames.entries()) {
  assert.equal(f.id,BigInt(tick+1));
  assert.deepEqual(f.data.subarray(64,96),digest,"packet does not identify the full shader set");
  if (tick) {
    assert.ok(!f.records.some(r => r.op < 24), "warm frame recreated a resource");
    assert.deepEqual(writes(f).map(r=>[r.w[0],r.w[1],r.data.length]), [[h(7),impulse.offset,16]]);
  }
  const brush = writes(f).find(r => r.w[0] === h(7) && r.w[1] === impulse.offset);
  const values = new Float32Array(brush.data.buffer,brush.data.byteOffset,4);
  assert.deepEqual(values, Float32Array.from([[0.81,0.5,58,0.042],[0.25,0.75,49,0.014],[-1,-1,49,0]][tick]));
  assert.deepEqual(f.records.filter(r => r.op >= 32 && r.op !== 48).map(r=>r.op),
    [38,33,34,39,37,50,32,33,34,36,37,32,33,34,36,37,40]);
  assert.deepEqual(words(f,39),[[32,32,1]]);
  assert.deepEqual(words(f,50),[[h(12-tick%2),h(13),pitch,grid,grid]]);
  assert.deepEqual(words(f,36),[[3,1,0,0],[3,1,0,0]]);
  assert.deepEqual(words(f,34).map(w=>w[1]),[h(20+tick%2),h(22),h(23)]);
  assert.deepEqual(words(f,32).map(w=>Array.from({length:w[1]},(_,i)=>f.u(w[2]+32*i))),
    [[h(16),h(18)],[f.surface]]);
}

// Record actual WebGPU object identities, including the texture behind each
// view. Capture writes immediately because the producer reuses its memory.
function fixture() {
  const objects = [], live = new Set(), uploads = [], submits = [];
  function create(op,desc) {
    const obj = {...desc};
    objects.push({op,obj});
    if (op === 16 || op === 21) {
      live.add(obj);
      obj.destroy = () => assert.ok(live.delete(obj), "double destroy");
    }
    if (op === 21) obj.createView = view => create(20,{...view,texture:obj});
    if (op === 18) obj.getBindGroupLayout = i => desc.layout.bindGroupLayouts[i];
    return obj;
  }
  const device = {
    createBuffer: d=>create(16,d), createTexture: d=>create(21,d),
    createShaderModule: d=>create(17,d), createSampler: d=>create(22,d),
    createComputePipeline: d=>create(18,d), createRenderPipeline: d=>create(18,d),
    createBindGroup: d=>create(19,d), createBindGroupLayout: d=>d, createPipelineLayout: d=>d,
    queue: {
      writeBuffer: (buffer,offset,data) => uploads.push({buffer,offset,data:data.slice()}),
      submit(batch) { assert.equal(batch.length,1); submits.push(batch[0]); },
    },
    createCommandEncoder() {
      const jobs = [];
      let active;
      function begin(desc) {
        assert.equal(active,undefined);
        active = {...desc};
        return {
          setPipeline(p) { active.pipeline = p; },
          setBindGroup(i,group) { assert.equal(i,0); active.group = group; },
          dispatchWorkgroups(...args) { active.dispatch = args; },
          draw(...args) { active.draw = args; },
          end() { jobs.push(active); active = undefined; },
        };
      }
      return {
        beginComputePass: begin, beginRenderPass: begin,
        copyBufferToTexture(src,dst,size) { assert.equal(active,undefined); jobs.push({src,dst,size}); },
        finish() { assert.equal(active,undefined); return jobs; },
      };
    },
  };
  return {device, objects, live, uploads, submits};
}

const gpu = fixture();
const previousFetch = globalThis.fetch;
let model;
try {
  globalThis.fetch = async url => {
    assert.equal(String(url),producer.href,"unexpected browser asset dependency");
    return new Response(bytes,{headers:{"Content-Type":"application/wasm"}});
  };
  const {createTideglass} = await import(new URL("app.mjs",root));
  const small = fixture();
  small.device.limits = {maxTextureDimension2D:grid-1};
  const blocked = await createTideglass(small.device,"rgba8unorm",side);
  assert.throws(()=>blocked.draw({}),/KGPU replay failed \(-22\)/);
  assert.deepEqual([small.objects.length,small.uploads.length,small.submits.length],[0,0,0]);
  // A failed preflight must leave both the player and the producer at tick zero.
  small.device.limits.maxTextureDimension2D = grid;
  assert.equal(blocked.draw({}),first.data.length);
  assert.equal(small.submits.length,1);
  blocked.close();
  assert.equal(small.live.size,0);
  model = await createTideglass(gpu.device,"rgba8unorm",side);
} finally {
  globalThis.fetch = previousFetch;
}
const resources = first.records.filter(r=>r.op < 23);
const handles = new Map();
assert.throws(()=>model.draw(null),/Invalid KGPU frame input/);
assert.throws(()=>model.draw({},NaN,0.25),/Kuda rejected the frame/);
assert.equal(gpu.objects.length,0);
for (const [tick,f] of frames.entries()) {
  const surface = {tick};
  const xy = tick === 1 ? [pointer.x,pointer.y] : [];
  assert.equal(model.draw(surface,...xy),f.data.length);
  assert.equal(gpu.submits.length,tick+1);
  assert.deepEqual(gpu.objects.map(o=>o.op),resources.map(r=>r.op));
  if (!tick) resources.forEach((r,i)=>handles.set(r.w[0],gpu.objects[i].obj));
  const obj = n => handles.get(h(n));
  assert.deepEqual(gpu.uploads.map(({offset,data})=>[offset,data]),writes(f).map(r=>[r.w[1],r.data]));
  writes(f).forEach((r,i)=>assert.equal(gpu.uploads[i].buffer,handles.get(r.w[0])));
  gpu.uploads.length = 0;
  const jobs = gpu.submits[tick];
  assert.equal(jobs.length,4);
  const [step,copy,water,finish] = jobs;
  assert.equal(step.pipeline,obj(4));
  assert.equal(step.pipeline.compute.module,obj(1));
  assert.equal(step.pipeline.compute.entryPoint,plans[0].compute.kernels[0].name);
  assert.deepEqual(step.dispatch,[32,32,1]);
  const binding = (pass,n) => pass.group.entries.find(e=>e.binding===n).resource;
  assert.equal(binding(step,0).buffer,obj(7));
  assert.equal(binding(step,1).buffer,obj(10));
  assert.equal(binding(step,2).buffer,obj(11+tick%2));
  assert.equal(binding(step,3).buffer,obj(12-tick%2));
  assert.equal(copy.src.buffer,binding(step,3).buffer);
  assert.equal(copy.src.bytesPerRow,pitch);
  assert.equal(copy.src.rowsPerImage,grid);
  assert.equal(copy.src.offset ?? 0,0);
  assert.deepEqual(copy.size,[grid,grid,1]);
  assert.equal(copy.dst.texture,obj(13));
  assert.equal(copy.dst.texture.format,"rgba32float");
  assert.equal(binding(water,1).texture,copy.dst.texture);
  assert.equal(water.pipeline,obj(5));
  assert.equal(finish.pipeline,obj(6));
  assert.equal(binding(water,0).buffer,obj(8));
  assert.equal(binding(finish,0).buffer,obj(9));
  assert.equal(water.pipeline.fragment.module,obj(2));
  assert.equal(finish.pipeline.fragment.module,obj(3));
  assert.deepEqual(water.pipeline.fragment.targets.map(t=>t.format),["rgba16float","rgba16float"]);
  assert.deepEqual(finish.pipeline.fragment.targets.map(t=>t.format),["rgba8unorm"]);
  assert.equal(water.colorAttachments.length,2);
  for (let i=0;i<2;++i) {
    const {view,storeOp} = water.colorAttachments[i];
    assert.equal(view.texture,obj(15+i*2));
    assert.equal(storeOp,"store");
    const name = ["selScene","glow"][i];
    const slot = plans[2].render.groups[0].find(entry=>entry.name===name).binding;
    assert.equal(binding(finish,slot),view);
  }
  assert.equal(finish.colorAttachments.length,1);
  assert.equal(finish.colorAttachments[0].view,surface);
  for (const pass of [water,finish]) assert.deepEqual(pass.draw,[3,1,0,0]);
  assert.equal(gpu.live.size,9);
}
model.close();
assert.equal(gpu.live.size,0);

// Mutate records, not checksums. Test malformed cold and retained-resource
// copies before allowing the very same frame id to succeed.
function corrupt(frame, change) {
  const data = frame.data.slice(), v = new DataView(data.buffer);
  const get = p=>v.getUint32(p,true), set = (p,w)=>v.setUint32(p,w,true);
  function find(op,handle) {
    for (let p=96;p<96+get(36);p+=get(p+4)) {
      if (get(p)===op && (handle===undefined || get(p+8)===handle)) return p;
    }
    assert.fail("missing record "+op);
  }
  change(find(50),set,find,data);
  set(56,0);
  let crc = -1;
  for (const b of data) {
    crc ^= b;
    for(let i=0;i<8;++i) crc = (crc>>>1)^((crc&1)?0x82f63b78:0);
  }
  set(56,~crc);
  return data;
}
const test = fixture();
const descriptor = () => ({layout:{bindGroupLayouts:[{}]}});
const player = createGPUPlayer({gpuDevice:test.device, gpuSurfaceView:()=>({}),
  gpuComputePipelines:{1:descriptor}, gpuPipelines:{2:descriptor,3:descriptor},
  onGPUError:err=>assert.fail(err)});
const counts = () => [test.objects.length,test.live.size,test.uploads.length,test.submits.length];
function reject(data) {
  const before = counts();
  assert.equal(player.replay(data),-22);
  assert.deepEqual(counts(),before,"invalid copy mutated device");
}
reject(first.data.subarray(0,-1));
reject(corrupt(first,(p,set)=>set(p+4,24)));
reject(corrupt(first,(p,set)=>set(p+28,1)));
reject(corrupt(first,(p,set,find,data)=>{
  // Move the copy just before endPass, preserving both records' sizes.
  const end = find(37);
  assert.equal(end+8,p);
  const save = data.slice(end,p);
  data.copyWithin(end,p,p+32);
  data.set(save,p+24);
}));
reject(corrupt(first,(p,set,find)=>set(find(16,h(12))+12,pitch*grid-1)));
reject(corrupt(first,(p,set,find)=>set(find(16,h(12))+16,128)));
reject(corrupt(first,(p,set,find)=>set(find(21,h(13))+28,4)));
reject(corrupt(first,(p,set,find)=>set(find(21,h(13))+24,3)));
reject(corrupt(first,(p,set,find)=>{
  set(find(21,h(13))+24,7);
  set(find(20,h(14))+20,7);
}));
for (const f of [first,second]) {
  assert.deepEqual(corrupt(f,()=>{}),f.data,"CRC helper changed an untouched frame");
  for (const [word,value] of [[0,0],[0,h(99)],[0,h(13)],[0,h(7)],[1,h(11)],[1,h(99)],
      [2,0],[2,pitch-256],[2,pitch+1],[2,pitch+256],[3,0],[3,grid+1],[4,0],[4,grid+1]]) {
    reject(corrupt(f,(p,set)=>set(p+8+4*word,value)));
  }
  assert.equal(player.replay(f.data),f.data.length);
}
player.close();
assert.equal(test.live.size,0);

// Exercise the generated descriptors and retained-resource path. Use the
// whole 1 MiB source, leaving no trailing padding on the fourth row.
for (const [format,name,bytes] of [[1,"rgba8unorm",4],[8,"rgba8unorm-srgb",4],
    [3,"rgba16float",8],[10,"rgba32float",16]]) {
  const f = fixture(), width = 1024/bytes, padded = (grid*pitch-1024)/3;
  const model = createGPUPlayer({gpuDevice:f.device,gpuSurfaceView:()=>({}),
    gpuComputePipelines:{1:descriptor},gpuPipelines:{2:descriptor,3:descriptor},
    onGPUError:err=>assert.fail(err)});
  function variant(frame, stride) {
    return corrupt(frame,(p,set,find)=>{
      if (frame === first) {
        set(find(21,h(13))+24,format);
        set(find(20,h(14))+20,format);
        for (const offset of [24,28,32]) set(find(22,h(19))+offset,1);
      }
      set(p+16,stride);
      set(p+20,width);
      set(p+24,4);
    });
  }
  for (const frame of [first,second]) {
    const state = () => [f.objects.length,f.uploads.length,f.submits.length];
    const before = state();
    for (const stride of [768,padded+256]) {
      assert.equal(model.replay(variant(frame,stride)),-22);
      assert.deepEqual(state(),before);
    }
    const copy = variant(frame,padded);
    assert.equal(model.replay(copy),copy.length);
    const job = f.submits.at(-1)[1];
    assert.equal(job.dst.texture.format,name);
    assert.equal(job.src.bytesPerRow,padded);
    assert.deepEqual(job.size,[width,4,1]);
  }
  const {obj:sampler} = f.objects.find(o=>o.op===22);
  assert.equal(sampler.minFilter,"linear");
  assert.equal(sampler.magFilter,"linear");
  assert.equal(sampler.addressModeU,"repeat");
  assert.equal(sampler.addressModeV,"repeat");
  model.close();
  assert.equal(f.live.size,0);
}
console.log("Tideglass KGPU stream passed",{cold:first.data.length,warm:second.data.length,uploads:writes(second)[0].data.length});
