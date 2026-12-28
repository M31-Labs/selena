// scene.js and scene.wasm are emitted verbatim by kuda web-build --scene3d.
import {createScene} from "./scene.js";
import {createSelenaScene,withSceneBounds} from "./scene.mjs";

// Place one triangle in each 8x8 pixel cell. Map its center to the exact
// sample position in the 64x64 target, with positive Y pointing up.
const palette = [[0,255,255,255], [255,0,255,255], [255,255,0,255], [0,255,0,255]];
const teal = [16,191,239,255], orange = [255,64,16,255];
function gridSnapshot(id, runLength, {bounds,small=[],shift=0,tints={},delta} = {}) {
  const n = 64, all = Array.from({length:n},(_,i)=>i);
  const camera = !delta || delta.camera ? 1 : 0;
  const models = delta ? delta.transforms ?? [] : all;
  const colors = delta ? delta.materials ?? [] : all;
  const transforms = 48+132*camera, materials = transforms+68*models.length, instances = materials+32*colors.length;
  const data = new Uint8Array(instances+(delta ? 0 : 80*n));
  const view = new DataView(data.buffer);
  const word = (p,x) => view.setUint32(p,x,true);
  const scalar = (p,x) => view.setFloat32(p,x,true);
  const identity = p => { for (let i=0; i<4; i++) scalar(p+20*i,1); };
  data.set(new TextEncoder().encode("KSCN"));
  const counts = [camera,models.length,colors.length,delta ? 0 : n];
  [1,id,0,1,n,...counts,data.length].forEach((v,i)=>word(4+4*i,v));
  if (camera) {
    identity(48);
    identity(112);
    scalar(48+48,shift/32);
  }
  for (const [j,i] of models.entries()) {
    const t = transforms+68*j;
    word(t,i+1);
    identity(t+4);
    const x = (8*(i%8)+4.5)/32-1, y = 1-(8*Math.floor(i/8)+4.5)/32;
    const r = small.includes(i) ? 1/32 : 3/32;
    scalar(t+4,r);
    scalar(t+24,r);
    scalar(t+52,x);
    scalar(t+56,y);
    bounds?.set([x+shift/32-r,y-r,x+shift/32+r,y+r],4*i);
  }
  for (const [j,i] of colors.entries()) {
    const m = materials+32*j;
    word(m,i+1);
    const tint = tints[i] ?? Math.floor(i/runLength)%palette.length;
    palette[tint].forEach((v,k)=>scalar(m+4+4*k,v/255));
  }
  if (!delta) for (let i=0; i<n; i++) {
    const a = instances+80*i;
    word(a,i+1);
    word(a+8,1);
    identity(a+16);
  }
  // KSCN v1 uses CRC32C with the checksum field still zero.
  let crc = -1;
  for (const byte of data) {
    crc ^= byte;
    for (let bit=0; bit<8; bit++) crc = (crc>>>1) ^ ((crc&1) ? 0x82f63b78 : 0);
  }
  word(44,~crc);
  return data;
}

export async function checkScene(device) {
  const plan = await (await fetch(new URL("./plan.json",import.meta.url))).json();
  const target = device.createTexture({size:[64,64],format:"rgba8unorm",
    usage:GPUTextureUsage.RENDER_ATTACHMENT|GPUTextureUsage.COPY_SRC});
  const pixels = device.createBuffer({size:64*256,usage:GPUBufferUsage.COPY_DST|GPUBufferUsage.MAP_READ});
  const errors = [], draws = [], results = [], bindings = [];
  const retained = new Map();
  // Mirror exact byte ranges on the GPUBuffer that receives them. Bind
  // that buffer's retained contents even on a frame without pose writes.
  const vertexBuffers = new WeakMap();
  let pipelines = 0, shaders = 0, liveBuffers = 0, createdBuffers = 0, createdGroups = 0;
  let poses, poseWrites, vertexBuffer, uniformWrites, bindCalls;
  function resetFrame(newEpoch = false) {
    bindings.length = draws.length = uniformWrites = bindCalls = 0;
    poses = undefined;
    poseWrites = [];
    if (newEpoch) {
      createdBuffers = createdGroups = 0;
      vertexBuffer = undefined;
      retained.clear();
    }
  }
  const queue = new Proxy(device.queue, {
    get(q,key) {
      if (key === "writeBuffer") return (buffer,offset,data,...rest) => {
        if (buffer.usage & GPUBufferUsage.UNIFORM) uniformWrites++;
        if (buffer.usage & GPUBufferUsage.VERTEX) {
          const bytes = ArrayBuffer.isView(data) ? new Uint8Array(data.buffer,data.byteOffset,data.byteLength) : new Uint8Array(data);
          const stride = data.BYTES_PER_ELEMENT ?? 1;
          const start = (rest[0] ?? 0)*stride;
          const length = rest[1]===undefined ? bytes.length-start : rest[1]*stride;
          if (offset%16 || length%16 || !length || start+length>bytes.length) throw new Error("invalid pose range");
          vertexBuffers.get(buffer).set(bytes.subarray(start,start+length),offset);
          poseWrites.push([offset,length]);
        }
        q.writeBuffer(buffer,offset,data,...rest);
      };
      const v = q[key];
      return typeof v === "function" ? v.bind(q) : v;
    }
  });
  // Count actual WebGPU calls made by Kuda's player. Forward every call to
  // the real device, including creation, submission and validation scopes.
  const trace = new Proxy(device, {
    get(d,key) {
      if (key === "queue") return queue;
      if (key === "createBindGroup") return desc => { createdGroups++; return d.createBindGroup(desc); };
      if (key === "createBuffer") return desc => {
        const buffer = d.createBuffer(desc);
        if (buffer.usage & GPUBufferUsage.VERTEX) vertexBuffers.set(buffer,new Uint8Array(buffer.size));
        const destroy = buffer.destroy.bind(buffer);
        liveBuffers++;
        createdBuffers++;
        buffer.destroy = () => { liveBuffers--; vertexBuffers.delete(buffer); destroy(); };
        return buffer;
      };
      if (key === "createShaderModule") return desc => {
        if (desc.code !== plan.render.source) throw new Error("KGPU shader differs from compiled Selena source");
        shaders++;
        return d.createShaderModule(desc);
      };
      if (key === "createRenderPipeline") return desc => { pipelines++; return d.createRenderPipeline(desc); };
      if (key === "createCommandEncoder") return desc => {
        const encoder = d.createCommandEncoder(desc);
        const begin = encoder.beginRenderPass.bind(encoder);
        encoder.beginRenderPass = passDesc => {
          const pass = begin(passDesc);
          const draw = pass.draw.bind(pass);
          const bind = pass.setBindGroup.bind(pass);
          const setVertex = pass.setVertexBuffer.bind(pass);
          let material;
          pass.setVertexBuffer = (slot,buffer,offset,size) => {
            if (slot!==0 || offset!==0 || size!==buffer.size || (vertexBuffer && vertexBuffer!==buffer)) {
              throw new Error("unexpected pose buffer binding");
            }
            vertexBuffer = buffer;
            poses = new Float32Array(vertexBuffers.get(buffer).buffer);
            setVertex(slot,buffer,offset,size);
          };
          pass.setBindGroup = (slot,group,...args) => {
            if (slot!==0) throw new Error("unexpected material slot "+slot);
            material = group;
            bindCalls++;
            bind(slot,group,...args);
          };
          pass.draw = (...args) => { bindings.push(material); draws.push(args); draw(...args); };
          return pass;
        };
        return encoder;
      };
      const v = d[key];
      return typeof v === "function" ? v.bind(d) : v;
    }
  });
  const open = () => createSelenaScene(createScene,plan,{
    gpuDevice:trace, gpuContext:{getCurrentTexture:()=>target}, gpuFormat:"rgba8unorm",
    onGPUError:e=>errors.push(e.message ?? String(e)),
  });
  const equal = (a,b) => b.every((c,i)=>Math.abs(c-a[i])<=1);
  async function readPixels() {
    const encoder = device.createCommandEncoder();
    encoder.copyTextureToBuffer({texture:target},{buffer:pixels,bytesPerRow:256},[64,64]);
    device.queue.submit([encoder.finish()]);
    await pixels.mapAsync(GPUMapMode.READ);
    const data = new Uint8Array(pixels.getMappedRange()).slice();
    pixels.unmap();
    if (errors.length) throw new Error(errors.join("\n"));
    return {data, sample:(x,y) => Array.from(data.subarray(y*256+x*4,y*256+x*4+4))};
  }
  // Every occurrence of a tint must use the same actual GPUBindGroup,
  // even when separated by draws with other colors. Track the peak number
  // of distinct tints per epoch, including groups idle on a later frame.
  function checkBindings(colors,expectedUploads) {
    const keys = colors.map(c=>c.join(","));
    const unique = new Set(keys).size;
    const uploads = expectedUploads ?? new Set(keys.filter(k=>!retained.has(k))).size;
    const capacity = Math.max(retained.size, unique);
    const active = new Set(bindings);
    if (bindCalls !== keys.length || active.size !== unique || createdGroups !== capacity || createdBuffers !== capacity+1 ||
        liveBuffers !== createdBuffers || uniformWrites !== uploads) {
      throw new Error("unexpected material reuse "+JSON.stringify({bindCalls,unique,groups:active.size,capacity,
        createdGroups,createdBuffers,liveBuffers,uniformWrites,uploads}));
    }
    for (const [key,group] of retained) {
      if (!keys.includes(key) && active.has(group)) retained.delete(key);
    }
    for (const [i,key] of keys.entries()) {
      const group = bindings[i];
      if (!group || (retained.has(key) && retained.get(key)!==group)) {
        throw new Error("changed material binding for "+key+" at draw "+i);
      }
      retained.set(key,group);
    }
    return unique;
  }
  function checkPair(sample,split) {
    const left = sample(17,32), right = sample(47,32);
    const expected = split ? [[3,1,0,0],[3,1,0,1]] : [[3,2,0,0]];
    if (JSON.stringify(expected) !== JSON.stringify(draws)) throw new Error("unexpected draws "+JSON.stringify(draws));
    if (!equal(left,teal) || !equal(right,split?orange:left)) {
      throw new Error("unexpected pixels "+JSON.stringify({left,right,split}));
    }
    return {left,right,materials:checkBindings(split?[teal,orange]:[teal])};
  }
  function checkRuns(runLength) {
    const expected = Array.from({length:64/runLength},(_,i)=>[3,runLength,0,i*runLength]);
    if (JSON.stringify(draws)!==JSON.stringify(expected)) throw new Error("unexpected 64-object draws "+JSON.stringify(draws));
    if (poses?.length !== 64*4) throw new Error("missing 64-instance pose buffer");
    return expected;
  }
  function checkWrites(expected) {
    if (JSON.stringify(poseWrites)!==JSON.stringify(expected)) {
      throw new Error("wrong pose writes "+JSON.stringify({poseWrites,expected}));
    }
  }
  const vertexBytes = () => poseWrites.reduce((sum,[,size])=>sum+size,0);
  // KGPU aligns the end of its 96-byte header and command stream to
  // 16 bytes. Bulk data then holds the pose ranges and 32-byte attachment.
  function checkSteadyBytes(bytes) {
    const commands = 104+48*draws.length+24*poseWrites.length;
    const expected = Math.ceil((96+commands)/16)*16+vertexBytes()+32;
    if (uniformWrites || bytes!==expected) throw new Error("unexpected frame "+JSON.stringify({bytes,expected,uniformWrites}));
  }
  function checkGrid(sample,runLength,colorAt,grouped = false) {
    const expected = checkRuns(runLength);
    const cell = i=>grouped ? (64/runLength)*(i%runLength)+Math.floor(i/runLength) : i;
    for (let i=0; i<64; i++) {
      // Check every uploaded cell index, allowing for the animated Y wave.
      const col = Math.floor((poses[4*i]+1)*4), row = Math.floor((1-poses[4*i+1])*4);
      if (row*8+col !== cell(i)) throw new Error("wrong grid pose order at instance "+i);
      const x = 8*(i%8), y = 8*Math.floor(i/8);
      const center = sample(x+4,y+4), gap = sample(x,y);
      const color = colorAt(i);
      if (!equal(center,color) || !equal(gap,[0,0,0,255])) {
        throw new Error("unexpected grid pixels "+JSON.stringify({runLength,i,center,color,gap}));
      }
    }
    return checkBindings(expected.map(draw=>colorAt(cell(draw[3]))));
  }
  function checkStacks(sample,grouped) {
    const expected = checkRuns(grouped ? 16 : 1);
    for (let cell=0; cell<16; cell++) {
      const index = layer=>grouped ? 16*layer+cell : 4*cell+layer;
      for (let layer=0; layer<4; layer++) {
        const p = 4*index(layer);
        const x = (cell%4)*0.5-0.75+0.064*(layer-1.5);
        if (Math.abs(poses[p]-x)>1e-6 || Math.floor((1-poses[p+1])*2)!==Math.floor(cell/4)) {
          throw new Error("wrong stack pose order "+JSON.stringify({cell,layer,grouped}));
        }
      }
      // At the height of layer 2, x+8 is covered by layers 1 and 2 but
      // not 3. Global tint sorting would turn this teal pixel orange.
      const x = (cell%4)*16, y = Math.floor((1-poses[4*index(2)+1])*32);
      const colors = [3,5,8,10].map(dx=>sample(x+dx,y));
      if (![teal,orange,teal,orange].every((c,i)=>equal(colors[i],c))) {
        throw new Error("wrong stack colors "+JSON.stringify({cell,y,colors,grouped}));
      }
    }
    return checkBindings(expected.map((_,i)=>i%2 ? orange : teal));
  }
  function checkMode(sample,mode) {
    if (mode===68 || mode===69) return checkStacks(sample,mode===69);
    const runLength = mode===64 ? 64 : mode===65 ? 8 : mode===67 ? 32 : 1;
    return checkGrid(sample,runLength,i=>{
      const t = mode===64 ? 0 : mode===65 ? Math.floor(i/8)/7 : i%2;
      return [0.0625+0.9375*t,0.75-0.5*t,0.9375-0.875*t,1].map(v=>Math.round(v*255));
    },mode===67);
  }
  function checkMotion(sample,tick) {
    const expected = [[3,27,0,0],[3,1,0,27],[3,36,0,28]];
    if (JSON.stringify(draws)!==JSON.stringify(expected) || poses?.length!==64*4) {
      throw new Error("unexpected motion draws "+JSON.stringify(draws));
    }
    for (let i=0; i<64; i++) {
      const x = (i%8)*8+4, y = Math.floor(i/8)*8+4;
      const radius = i===27 ? 0.044+tick*0.002 : 0.08;
      if (poses[4*i]!==x/32-1 || poses[4*i+1]!==1-y/32 || Math.abs(poses[4*i+2]-radius)>1e-6 ||
          !equal(sample(x,y),i===27 ? orange : teal)) {
        throw new Error("wrong moving grid instance "+i+" at tick "+tick);
      }
    }
    // The orange triangle's lower edge crosses this pixel on tick two.
    if (!equal(sample(28,29),tick===1 ? [0,0,0,255] : orange)) throw new Error("stale orange triangle");
    return checkBindings([teal,orange,teal]);
  }
  function checkEdits(sample,{tints,shift,small},uploads) {
    const colors = Array.from({length:64},(_,i)=>palette[tints[i] ?? 0]);
    const starts = colors.flatMap((color,i)=>color===colors[i-1] ? [] : [i]);
    const expected = starts.map((i,j)=>[3,(starts[j+1] ?? 64)-i,0,i]);
    if (JSON.stringify(draws)!==JSON.stringify(expected)) throw new Error("unexpected edit draws "+JSON.stringify(draws));
    for (let i=0; i<64; i++) {
      const x = (i%8)*8+4, y = Math.floor(i/8)*8+4;
      if (poses?.[4*i+2] !== (small.includes(i) ? 1/32 : 3/32) ||
          !equal(sample(x+shift,y),colors[i]) || (shift && !equal(sample(x,y),[0,0,0,255]))) {
        throw new Error("stale pose, camera or tint "+JSON.stringify({i,shift,expected:colors[i],actual:sample(x+shift,y)}));
      }
    }
    return checkBindings(starts.map(i=>colors[i]),uploads);
  }
  let scene;
  try {
    scene = await open();
    for (const split of [0,0,1,1,0]) {
      resetFrame(results.length===0);
      const bytes = await scene.frame(Uint8Array.of(split));
      const {sample} = await readPixels();
      results.push({bytes,draws:draws.length,...checkPair(sample,split)});
    }
    if (pipelines!==1 || shaders!==1) throw new Error("recreated GPU resources "+JSON.stringify({pipelines,shaders}));
    const demo = {pipelines,shaders,results};
    scene.close();
    scene = undefined;

    // A KSCN epoch fixes the object count, so use a fresh player. Exercise
    // one material, then reuse four tints in 8 and 64 runs. Only the
    // projected boxes allow the same four tints to batch across the grid.
    pipelines = shaders = 0;
    scene = await open();
    const grid = [];
    let unbounded, baseGrid;
    for (const [runLength,bounded] of [[64,false],[8,false],[1,false],[1,true],[64,false]]) {
      resetFrame(grid.length===0);
      const bounds = bounded ? new Float32Array(4*64) : undefined;
      const snapshot = gridSnapshot(grid.length+1,runLength,{bounds});
      const bytes = await scene.frame(bounded ? withSceneBounds(snapshot,bounds) : snapshot);
      const {sample,data} = await readPixels();
      const materials = checkGrid(sample,bounded ? 16 : runLength,i=>palette[Math.floor(i/runLength)%palette.length],bounded);
      // Changing only tints leaves the pose buffer untouched. The first
      // and last rows remain in place in either permutation of the grid.
      checkWrites(!grid.length ? [[0,1024]] : bounded || grid.at(-1).bounded ? [[16,992]] : []);
      if (!uniformWrites) checkSteadyBytes(bytes);
      if (!grid.length) baseGrid = data;
      if (runLength===1) {
        if (!bounded) unbounded = data;
        else if (!unbounded.every((v,i)=>v===data[i])) throw new Error("projected boxes changed the image");
      }
      if (runLength===64 && !baseGrid.every((v,i)=>v===data[i])) throw new Error("failed to restore original grid");
      grid.push({bytes,draws:draws.length,objects:64,materials,uniformWrites,liveBuffers,bounded,vertexBytes:vertexBytes()});
    }
    // Shrink six triangles, including two separated by one clean row.
    // Restore row 63 with one transform record, then repeat the same
    // geometry as a complete snapshot. Compare both edits to cold renders.
    const small = [0,2,12,13,27,63], restored = small.slice(0,-1);
    const edits = [], references = new Map();
    for (const [rows,transformsOnly,writes] of [
      [small,false,[[0,48],[192,32],[432,16],[1008,16]]],
      [restored,true,[[1008,16]]],
      [restored,false,[]],
    ]) {
      resetFrame();
      const packet = gridSnapshot(grid.length+edits.length+1,64,{small:rows,delta:transformsOnly ? {transforms:[63]} : undefined});
      if (transformsOnly && packet.length!==116) throw new Error("expected one KSCN transform");
      const bytes = await scene.frame(packet);
      const {sample,data} = await readPixels();
      checkGrid(sample,64,()=>palette[0]);
      checkWrites(writes);
      checkSteadyBytes(bytes);
      for (let i=0; i<64; i++) {
        if (poses[4*i+2] !== (rows.includes(i) ? 1/32 : 3/32)) throw new Error("stale external pose "+i);
      }
      if (references.has(rows) && !references.get(rows).every((v,i)=>v===data[i])) throw new Error("repeated geometry changed");
      references.set(rows,data);
      edits.push({transformsOnly,inputBytes:packet.length,bytes,poseWrites,vertexBytes:vertexBytes()});
    }
    if (pipelines!==1 || shaders!==1) throw new Error("recreated grid resources "+JSON.stringify({pipelines,shaders}));
    demo.grid = {pipelines,shaders,results:grid,edits};
    scene.close();
    scene = undefined;
    for (const [rows,reference] of references) {
      scene = await open();
      resetFrame(true);
      await scene.frame(gridSnapshot(1,64,{small:rows}));
      const {sample,data} = await readPixels();
      checkGrid(sample,64,()=>palette[0]);
      checkWrites([[0,1024]]);
      if (!reference.every((v,i)=>v===data[i])) throw new Error("sparse grid differs from fresh snapshot");
      scene.close();
      scene = undefined;
    }

    // Leave magenta idle during a camera move. Its next draw must refresh
    // that binding alone. Then change all three sections in one packet.
    const changes = [
      {name:"baseline",shift:0,tints:{27:1},small:[],uploads:2,writes:[[0,1024]]},
      {name:"merge",shift:0,tints:{},small:[],uploads:0,delta:{materials:[27]}},
      {name:"camera",shift:2,tints:{},small:[],uploads:1,delta:{camera:true}},
      {name:"restore",shift:2,tints:{27:1},small:[],uploads:1,delta:{materials:[27]}},
      {name:"mixed",shift:-2,tints:{36:2},small:[0,63],uploads:2,writes:[[0,16],[1008,16]],
        delta:{camera:true,transforms:[0,63],materials:[27,36]}},
      {name:"split",shift:-2,tints:{27:1,36:2},small:[0,63],uploads:1,delta:{materials:[27]}},
    ];
    const fresh = [];
    for (const edit of changes) {
      scene = await open();
      resetFrame(true);
      await scene.frame(gridSnapshot(1,64,{...edit,delta:undefined}));
      const {sample,data} = await readPixels();
      checkEdits(sample,edit);
      checkWrites([[0,1024]]);
      fresh.push(data);
      scene.close();
      scene = undefined;
    }
    pipelines = shaders = 0;
    scene = await open();
    demo.mixedEdits = [];
    for (const [i,edit] of changes.entries()) {
      resetFrame(i===0);
      const packet = gridSnapshot(i+1,64,edit);
      const bytes = await scene.frame(packet);
      const {sample,data} = await readPixels();
      const materials = checkEdits(sample,edit,edit.uploads);
      checkWrites(edit.writes ?? []);
      if (!fresh[i].every((v,p)=>v===data[p])) throw new Error(edit.name+" differs from a fresh full snapshot");
      if (pipelines!==1 || shaders!==1) throw new Error("recreated resources during "+edit.name);
      demo.mixedEdits.push({name:edit.name,inputBytes:packet.length,bytes,draws:draws.length,materials,uniformWrites,poseWrites});
    }
    scene.close();
    scene = undefined;
    if (liveBuffers) throw new Error("mixed edits retained buffers after close");

    // One live player consumes the Kuda-generated packets. KGPU resets on
    // changes in object count and must release the previous epoch's buffers.
    pipelines = shaders = 0;
    scene = await open();
    const modes = [];
    for (const [mode,epoch] of [[0,1],[64,2],[65,2],[66,2],[67,2],[68,2],[69,2],[1,3]]) {
      resetFrame(pipelines!==epoch);
      const bytes = await scene.frame(Uint8Array.of(mode));
      const {sample} = await readPixels();
      const materials = mode < 64 ? checkPair(sample,mode).materials : checkMode(sample,mode);
      checkWrites([[0,mode<64 ? 32 : 1024]]);
      if (mode>=66) checkSteadyBytes(bytes);
      if (pipelines!==epoch || shaders!==epoch) {
        throw new Error("unexpected epoch resources "+JSON.stringify({mode,epoch,pipelines,shaders,liveBuffers}));
      }
      modes.push({mode,bytes,draws:draws.length,pipelines,materials,uniformWrites,liveBuffers});
    }
    scene.close();
    scene = undefined;
    if (liveBuffers) throw new Error("scene retained "+liveBuffers+" buffers after close");
    // Compare every byte of the same animation tick, with independent
    // players so the reordered frame cannot inherit material state.
    const comparison = [];
    let original;
    for (const mode of [66,67,68,69]) {
      scene = await open();
      resetFrame(true);
      const bytes = await scene.frame(Uint8Array.of(mode));
      const {sample,data} = await readPixels();
      const materials = checkMode(sample,mode);
      checkWrites([[0,1024]]);
      if (mode%2===0) {
        original = {data,bytes};
      } else {
        if (!original.data.every((v,i)=>v===data[i])) throw new Error("mode "+mode+" changed the image");
        if (original.bytes-bytes!==48*(64-draws.length)) throw new Error("unexpected grouped frame size for "+mode);
      }
      comparison.push({mode,bytes,draws:draws.length,materials,uniformWrites,liveBuffers});
      scene.close();
      scene = undefined;
      if (liveBuffers) throw new Error("grid retained buffers after close");
    }
    const motion = [], full = [];
    for (const mode of [70,71]) {
      scene = await open();
      for (const tick of [1,2]) {
        resetFrame(tick===1);
        const bytes = await scene.frame(Uint8Array.of(mode));
        const {sample,data} = await readPixels();
        const materials = checkMotion(sample,tick);
        checkWrites(mode===71 && tick===2 ? [[432,16]] : [[0,1024]]);
        if (tick===2) checkSteadyBytes(bytes);
        if (mode===70) full.push(data);
        else if (!full[tick-1].every((v,i)=>v===data[i])) throw new Error("sparse frame differs at tick "+tick);
        motion.push({mode,tick,bytes,draws:draws.length,materials,uniformWrites,poseWrites,vertexBytes:vertexBytes()});
      }
      scene.close();
      scene = undefined;
      if (liveBuffers) throw new Error("moving grid retained buffers after close");
    }
    return {...demo,modes,comparison,motion};
  } finally {
    scene?.close();
    pixels.destroy();
    target.destroy();
  }
}
