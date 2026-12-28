import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {decodeKGPU} from "../../../../examples/kuda/cull/kgpu.mjs";

const {instance:{exports:api}} = await WebAssembly.instantiate(readFileSync(process.argv[2]),{});
const base = api.memory.grow(10)*65536;
const input = base+65536, output = input+131072;
const slice = (p,n)=>BigInt(p)|BigInt(n)<<32n;
const packet = slice(input,131072);
const state = new Uint8Array(api.memory.buffer,base,16384);
for (const mesh of [false,true]) {
  assert.equal(api.snapshot(packet,257,mesh),0);
  for (const count of [1,64,65,256]) {
    state.fill(0);
    let size = api.snapshot(packet,count,mesh);
    assert.ok(size>0);
    function frame(bytes,capacity=393216) {
      return api.scene_frame(slice(base,bytes),slice(input,size),slice(output,capacity));
    }
    const bytes = count>64 ? 16384 : 4096;
    if (count>64) assert.equal(frame(4096),0);
    assert.equal(frame(bytes,128),0);
    const n = frame(bytes);
    assert.ok(n>0);
    const {records} = decodeKGPU(new Uint8Array(api.memory.buffer,output,n));
    const handles = records.filter(r=>r.op<24).map(r=>r.w[0]);
    assert.equal(handles.length,new Set(handles).size);
    assert.equal(records.filter(r=>r.op===42 || r.op===36).length,count);
    assert.equal(frame(bytes),0,"reject replay");
    if (!mesh) continue;
    size = api.hide_last(packet,count);
    assert.ok(size>0);
    assert.equal(frame(bytes,64),0);
    const delta = decodeKGPU(new Uint8Array(api.memory.buffer,output,frame(bytes)));
    assert.equal(delta.records.filter(r=>r.op===42).length,count-1);
    assert.ok(!delta.records.some(r=>r.op<24),"reused mesh resources");
  }
}
console.log("KSCN v1 and mesh v2 passed 1, 64, 65 and 256 objects, overflow, rollback and mesh updates");
