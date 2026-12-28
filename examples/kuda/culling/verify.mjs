// Run after building the cull package and the Kuda application.
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {decodeCommands} from "../cull/selena.mjs";

const read = name => readFileSync(new URL(name,import.meta.url));
const module = new WebAssembly.Module(read("./app.wasm"));
assert.deepEqual(WebAssembly.Module.imports(module),[]);
const api = new WebAssembly.Instance(module).exports;
const plan = api.plan();
assert.deepEqual(Buffer.from(api.memory.buffer,Number(plan & 0xffffffffn),Number(plan >> 32n)),read("../cull/plan.json"));
assert.equal(api.capacity(),60);
assert.equal(api.argument_bytes(),4176);

// Exercise the exported Kuda slice ABI. Rejections must leave the entire
// destination untouched, and successful calls must respect its boundary.
const ptr = api.memory.grow(1)*65536;
const scratch = new Uint8Array(api.memory.buffer,ptr,16*1024+16);
function call(name,size,arg,expected = 1) {
  scratch.fill(0xa5);
  const slice = BigInt(ptr) | BigInt(size)<<32n;
  assert.equal(api[name](slice,arg),expected,name);
  assert.ok(scratch.subarray(expected ? size : 0).every(x=>x===0xa5),name);
  return scratch.slice(0,size);
}
for (const [name,size] of Object.entries({defaults:112,candidates:128,grid:16384,layers:16384,frustum:96,window:96,frame:60})) {
  call(name,size-1,name==="frustum" ? 0 : 8,0);
}
for (const count of [0,1025,0xffffffff]) call("frame",60,count,0);
for (const mode of [3,0xffffffff]) call("frustum",96,mode,0);
for (const width of [1,31,34,0xffffffff]) call("window",96,width,0);
assert.ok(call("defaults",112).every(v=>v===0));
for (const count of [1,8,64,65,1024]) {
  assert.deepEqual(decodeCommands(call("frame",60,count,60)),[
    {kernel:0,x:Math.ceil(count/64),y:1,z:1},
    {kernel:1,x:Math.ceil(count/64),y:1,z:1},
    {draw:true,indirect:"args",offset:0},
  ]);
}

function rows(name,count,arg) {
  const data = new Float32Array(call(name,count*16,arg).buffer);
  return Array.from({length:count},(_,i)=>data.slice(4*i,4*i+4));
}
function outside([x,y,z,r],planes) {
  return planes.findIndex(([a,b,c,d])=>a*x+b*y+c*z+d < -r);
}
// Each rejected sphere exercises a different plane of the narrow view.
const candidates = rows("candidates",8);
const narrow = rows("frustum",6,0), empty = rows("frustum",6,1), wide = rows("frustum",6,2);
assert.deepEqual(candidates.map(s=>outside(s,narrow)),[-1,-1,0,1,2,3,4,5]);
assert.ok(candidates.every(s=>outside(s,empty)>=0 && outside(s,wide)===-1));

const grid = rows("grid",1024);
const layers = rows("layers",1024,0), swapped = rows("layers",1024,1);
for (let i=0;i<1024;i++) {
  assert.deepEqual(layers[i],swapped[i^512]);
  assert.deepEqual(layers[i].slice(0,2),layers[i^512].slice(0,2));
  assert.equal(layers[i][2],i<512 ? 0.25 : 0.75);
}
for (const [i,sphere] of grid.entries()) {
  const col = i%32, row = Math.floor(i/32);
  assert.deepEqual([...sphere],[(2*col+1)/32-1,1-(2*row+1)/32,0.5,15/512]);
}
for (let cols=0; cols<=32; cols+=2) {
  const planes = rows("window",6,cols);
  const start = (32-cols)/2, end = start+cols;
  for (const [i,sphere] of grid.entries()) {
    const col = i%32, row = Math.floor(i/32);
    const inside = col>=start && col<end && row>=start && row<end;
    assert.equal(outside(sphere,planes)===-1,inside,"window "+cols+" candidate "+i);
  }
}
console.log("Kuda culling commands, six-plane fixture and all 17 grid windows passed");
