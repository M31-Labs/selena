// Exercise the freestanding Kuda producers and the actual generated KGPU decoder.
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {decodeKGPU} from "../cull/kgpu.mjs";

async function producer(dir) {
  const bytes = readFileSync(new URL("../"+dir+"/app.wasm",import.meta.url));
  const {instance:{exports:app}} = await WebAssembly.instantiate(bytes,{});
  const state = app.memory.grow(2)*65536;
  const slice = (p,n) => BigInt(p) | BigInt(n)<<32n;
  return (packet,limit=65536) => {
    new Uint8Array(app.memory.buffer,state+32,packet.length).set(packet);
    const n = app.scene_frame(slice(state,32),slice(state+32,packet.length),slice(state+64,limit));
    if (!n) return null;
    const frame = new Uint8Array(app.memory.buffer,state+64,n).slice();
    return {...decodeKGPU(frame),frame};
  };
}

// Recompute CRC after each mutation so rejection tests reach the record checks.
function corrupt(frame,find,change) {
  const copy = frame.slice(), v = new DataView(copy.buffer);
  const get = p=>v.getUint32(p,true), set = (p,w)=>v.setUint32(p,w,true);
  for(let p=96;p<96+get(36);p+=get(p+4)) {
    if(get(p)!==find) continue;
    change(p,set);
    set(56,0);
    let crc = -1;
    for(const b of copy) {
      crc ^= b;
      for(let i=0;i<8;i++) crc = (crc>>>1)^((crc&1)?0x82f63b78:0);
    }
    set(56,~crc);
    return copy;
  }
  assert.fail("missing record "+find);
}

const cull = await producer("culling");
assert.equal(cull([1,0]),null);
assert.equal(cull([16,0],256),null);
const start = cull([16,0]);
assert.equal(start.id,1n);
const passes = ({records})=>records.filter(r=>[32,38].includes(r.op)).map(r=>[r.op,r.w[0]]);
assert.deepEqual(passes(start),[[38,1],[38,2],[32,3]]);
assert.deepEqual(start.records.filter(r=>r.op===39).map(r=>r.w),[[16,1,1],[16,1,1]]);
assert.deepEqual(start.records.find(r=>r.op===43).w,[65546,0]);
assert.equal(cull([15,0]),null);
assert.equal(cull([16,0],575),null);
const moved = cull([0,0]);
assert.equal(moved.id,2n);
assert.equal(moved.frame.length,576);
assert.deepEqual(moved.records.filter(r=>r.op===48).map(r=>r.data.length),[96]);
assert.deepEqual(cull([8,1]).records.filter(r=>r.op===48).map(r=>r.data.length),[16384,96]);
assert.throws(()=>decodeKGPU(corrupt(start.frame,38,(p,set)=>set(p+8,2))),/compute pass/);
assert.throws(()=>decodeKGPU(corrupt(start.frame,43,(p,set)=>set(p+12,2))),/indirect offset/);
assert.throws(()=>decodeKGPU(corrupt(start.frame,39,(p,set)=>set(p,36))),/pass kind/);
assert.throws(()=>decodeKGPU(corrupt(start.frame,18,(p,set)=>set(p+12,2))),/pipeline kind/);
const pulse = await producer("app");
const first = pulse([]);
assert.deepEqual(passes(first),[[38,1],[32,2],[38,3]]);
assert.deepEqual(first.records.filter(r=>[39,36].includes(r.op)).map(r=>r.op),[39,36,39]);
const next = pulse([]);
assert.equal(next.frame.length,464);
assert.ok(!next.records.some(r=>r.op===48 || r.op<24));
assert.throws(()=>decodeKGPU(corrupt(first.frame,36,(p,set)=>set(p,39))),/pass kind/);
console.log("KGPU compute, draw, indirect, sparse updates and rejection checks passed");
