// KUDA=/path/to/kuda node adapter/kuda/stdlib/testdata/commands.mjs [--bench]
// Add --import to exercise an installed std.selena and report code size.
// --require-dce additionally checks that a dispatch-only build drops packers.
import assert from "node:assert/strict";
import {execFileSync} from "node:child_process";
import {mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {join} from "node:path";
import {decodeCommands} from "../../runtime.mjs";
import {withSceneBounds} from "../../scene.mjs";

const fixtures = `
// Test the same fixed-array field and borrowed view a generated packer uses.
struct Uniforms {
    normal: [9]f32,
}
func packField(v: &Uniforms, mut dst: []mut u8) -> bool {
    return PackMat3(dst, 0, v.normal[0..9])
}
@export("PackNormal")
func PackNormal(mut dst: []mut u8) -> bool {
    var u: Uniforms
    for i in 0..9 { u.normal[i] = i as f32 }
    return packField(&u, dst)
}

// Keep both baselines in Kuda to isolate the JS-to-Wasm call overhead.
@export("SeparatePair")
func SeparatePair(mut dst: []mut u8, pos: usize, kernel: u32, width: u32, height: u32, layers: u32, gx: u32, gy: u32, gz: u32, vertices: u32, instances: u32, indexed: bool) -> usize {
    let next = DispatchGrid(dst, pos, kernel, width, height, layers, gx, gy, gz)
    if next == 0 { return 0 }
    if indexed { return DrawIndexed(dst, next, vertices, instances) }
    return Draw(dst, next, vertices, instances)
}
@export("SeparateDispatches")
func SeparateDispatches(mut dst: []mut u8, pos: usize, kernel: u32, count: u32, x: u32, y: u32, z: u32) -> usize {
    var cursor = pos
    var i: u32 = 0
    while i < count {
        cursor = Dispatch(dst, cursor, kernel+i, x, y, z)
        if cursor == 0 { return 0 }
        i = i+1
    }
    return cursor
}
`;

const std = readFileSync(new URL("../selena.kd", import.meta.url), "utf8");
const header = "pkg probe\nimport std.selena as shader\n";
function importedModule() {
  let source = header;
  for (const [,name,signature,params] of std.matchAll(/^func ([A-Z]\w*)(\(([^)]*)\) -> \w+) \{/gm)) {
    const args = params.split(",").map(p => p.split(":")[0].trim().replace(/^mut /,""));
    source += '@export("' + name + '")\nfunc ' + name + signature + " { return shader." + name + "(" + args.join(", ") + ") }\n";
  }
  return source;
}

function compile(source, flags = []) {
  const dir = mkdtempSync(join(tmpdir(), "selena-commands-"));
  try {
    writeFileSync(join(dir, "main.kd"), source);
    writeFileSync(join(dir, "kuda.toml"), '[package]\nname = "probe"\nversion = "0.1.0"\n');
    execFileSync(process.env.KUDA || "kuda", ["build", "--no-cache", "--target=wasm32", ...flags, "-o", "main.wasm", "."], {cwd:dir});
    const wasm = readFileSync(join(dir, "main.wasm"));
    const receipt = JSON.parse(readFileSync(join(dir, "main.wasm.kdreceipt.json"), "utf8"));
    const mod = new WebAssembly.Module(wasm);
    assert.deepEqual(WebAssembly.Module.imports(mod), []);
    return {api:new WebAssembly.Instance(mod).exports, size:wasm.length, functions:receipt.functions.map(f => f.name)};
  } finally {
    rmSync(dir, {recursive:true, force:true});
  }
}

const requireDCE = process.argv.includes("--require-dce");
const installed = process.argv.includes("--import") || requireDCE;
const source = installed ? importedModule() : std.replace("pkg std.selena", "pkg probe")
  .replace(/^func ([A-Z]\w*)\(/gm, '@export("$1")\nfunc $1(');
const {api} = compile(source + fixtures);
const start = api.memory.grow(1)*65536;
const bytes = new Uint8Array(api.memory.buffer, start, 4096);
const slice = n => BigInt(n)<<32n | BigInt(start);
const max = 0xffffffff;
const grid = [65,31,7, 8,8,4];
const dispatch = {kernel:5,x:9,y:4,z:2};
const draw = {draw:true,vertices:15,instances:3};
const indexed = {...draw,index:"indices"};

// Compare only the first two bytes of each record. Ignore its changing
// payload, including the final record's missing padding.
{
  const starts = new Uint32Array(api.memory.buffer, start, 6);
  const keys = start + 64;
  const records = n => (BigInt(n) << 32n) | BigInt(keys);
  bytes.set([1,2,0, 1,2,1, 1,3,2, 1,3,3, 1,2], 64);
  for (const [capacity, length, count, stride, key] of [
    [5,14,5,3,2], [6,13,5,3,2], [6,14,0,3,2], [6,14,5,0,2],
    [6,14,5,3,0], [6,14,5,3,4], [6,14,5,max,2], [6,14,max,3,2],
  ]) {
    starts.fill(max);
    assert.equal(api.MaterialRuns(slice(capacity), records(length), count, stride, key), 0);
    assert.ok(starts.every(v => v === max));
  }
  assert.equal(api.MaterialRuns(slice(6), records(14), 5, 3, 2), 3);
  assert.deepEqual([...starts], [0,2,4,5,max,max]);
}

// The same exports cover both the local source and the installed std.selena.
// Use disjoint buffers with spare capacity to catch writes after count.
{
  const order = new Uint32Array(api.memory.buffer, start, 65);
  const slots = new Uint32Array(api.memory.buffer, start + 320, 65);
  const records = bytes.subarray(640);
  const view = (array, n) => BigInt(n) << 32n | BigInt(array.byteOffset);
  function groups(a, b, length, count, stride, key) {
    return api.MaterialGroups(view(order,a), view(slots,b), view(records,length), count, stride, key);
  }
  for (const args of [
    [4,5,14,5,3,2], [5,4,14,5,3,2], [5,5,13,5,3,2], [0,0,0,0,3,2],
    [5,5,14,5,0,2], [5,5,14,5,3,0], [5,5,14,5,3,4], [5,5,1,5,3,2],
    [65,65,65,65,1,1], [65,65,65,max,1,1], [5,5,14,5,max,2],
    [3,3,2,3,0x80000000,2], [5,5,14,5,max,max],
  ]) {
    bytes.fill(0xa5);
    assert.equal(groups(...args), 0);
    assert.ok(bytes.every(v => v === 0xa5), "invalid grouping wrote partial results: " + args);
  }
  function checkGroups(keys, stride = 32, key = 16) {
    const count = keys.length, length = (count - 1) * stride + key;
    const expected = new Map();
    order.fill(max);
    slots.fill(max);
    keys.forEach((value, i) => {
      const offset = i * stride;
      records.fill(0, offset, offset + key);
      records[offset] = value >> 8;
      records[offset + key - 1] = value & 255;
      if (i + 1 < count) records.fill(i, offset + key, offset + stride);
      if (!expected.has(value)) expected.set(value, []);
      expected.get(value).push(i);
    });
    const before = records.slice();
    assert.equal(groups(count,count,length,count,stride,key), expected.size);
    const ids = [...expected.keys()];
    assert.deepEqual([...order.slice(0,count)], [...expected.values()].flat());
    assert.deepEqual([...slots.slice(0,count)], keys.map(k => ids.indexOf(k)));
    assert.ok(order.subarray(count).every(v => v === max));
    assert.ok(slots.subarray(count).every(v => v === max));
    assert.deepEqual(records, before);
  }
  checkGroups([42], max, 1);
  checkGroups([513,257,513,258,257,513,258,514,257], 3, 2);
  checkGroups(Array(64).fill(0), 1, 1);
  checkGroups(Array.from({length:64}, (_, i) => 63-i));
  checkGroups(Array.from({length:64}, (_, i) => ((i * 97) ^ (i >> 2)) % 13));
}

{
  const order = new Uint32Array(api.memory.buffer, start, 65);
  const slots = new Uint32Array(api.memory.buffer, start + 320, 65);
  const bounds = new Float32Array(api.memory.buffer, start + 640, 260);
  function schedule(count, length = count * 4, capacity = count) {
    const view = (array, n) => BigInt(n) << 32n | BigInt(array.byteOffset);
    return api.MaterialOrder(view(order,capacity), view(slots,count), view(bounds,length));
  }
  function invalid(...args) {
    order.fill(max);
    assert.equal(schedule(...args), 0);
    assert.ok(order.every(i => i === max), "invalid bounds changed the order");
  }
  bounds.fill(0);
  for (const args of [[0], [65], [2,7], [2,9], [2,8,1], [max,0,max], [0x40000001,4,max]]) {
    invalid(...args);
  }
  for (let k = 0; k < 4; k++) {
    for (const value of [NaN,Infinity,-Infinity]) {
      bounds[252+k] = value;
      invalid(64);
      bounds[252+k] = 0;
    }
  }
  for (const box of [[2,0,1,1], [0,2,1,1]]) {
    bounds.set(box, 4);
    invalid(2);
  }

  // Reference implementation recomputes blocked pairs at every step.
  function checkOrder(ids, boxes, want) {
    const n = ids.length;
    const overlap = (a,b) => !(a[2]<b[0] || b[2]<a[0] || a[3]<b[1] || b[3]<a[1]);
    const runs = list => list.filter((i,p) => !p || ids[i] !== ids[list[p-1]]).length;
    const original = ids.map((_,i) => i);
    const remaining = original.slice(), greedy = [];
    while (remaining.length) {
      const ready = remaining.filter(i => !remaining.some(j => j<i && overlap(boxes[i],boxes[j])));
      const next = ready.find(i => ids[i] === ids[greedy.at(-1)]) ?? ready[0];
      remaining.splice(remaining.indexOf(next), 1);
      greedy.push(next);
    }
    const expected = runs(greedy) < runs(original) ? greedy : original;
    order.fill(max);
    slots.set(ids);
    bounds.set(boxes.flat());
    const before = bytes.slice(320);
    const result = schedule(n);
    const actual = [...order.slice(0,n)];
    assert.equal(result, runs(expected));
    assert.deepEqual(actual, expected);
    if (want) assert.deepEqual(actual, want);
    assert.ok(order.subarray(n).every(i => i === max));
    assert.deepEqual(bytes.subarray(320), before);
    const rank = original.map(i => actual.indexOf(i));
    for (let i = 0; i < n; i++) {
      for (let j = i+1; j < n; j++) {
        if (overlap(boxes[i],boxes[j])) assert.ok(rank[i] < rank[j], "painter order changed");
      }
    }
    return result;
  }
  const row = (...xs) => xs.map(x => [x,0,x+1,1]);
  checkOrder([max], [[0,0,0,0]], [0]);
  checkOrder([max,0,max], row(0,3,0), [0,2,1]);
  checkOrder([1,2,1], row(0,1,2), [0,1,2]); // touching chain
  checkOrder([1,2,1], [[0,0,1,1],[1,1,2,2],[2,2,3,3]], [0,1,2]);
  checkOrder([2,1,2,2], row(1,4,1,3), [0,1,2,3]); // reordered candidate ties
  const alternating = Array.from({length:64}, (_,i) => i % 2 ? 0 : max);
  const twoColumns = alternating.map((_,i) => [i%2*3,0,i%2*3+1,1]);
  assert.equal(checkOrder(alternating,twoColumns), 2); // 64 draws, overlaps within each column
  checkOrder(alternating, Array(64).fill([0,0,1,1]));

  let seed = 431;
  function random(n) {
    seed = (Math.imul(seed,1664525) + 1013904223) >>> 0;
    return Math.floor(seed * n / 2**32);
  }
  for (let n = 1; n <= 64; n++) {
    const ids = Array.from({length:n}, () => random(5));
    checkOrder(ids, ids.map(() => {
      const x = random(12)-6, y = random(12)-6;
      return [x,y,x+random(4),y+random(4)];
    }));
  }
}

// Replay pose writes against the previous GPU contents. Independently sort
// all eligible gaps by savings to check the four-write limit and tie order.
{
  const spans = new Uint32Array(api.memory.buffer, start, 10);
  const previous = bytes.subarray(64,1088), current = bytes.subarray(1088,2112);
  const view = (array,n) => BigInt(n) << 32n | BigInt(array.byteOffset);
  function plan(capacity, oldSize, newSize) {
    spans.fill(max);
    return api.PoseUpdates(slice(capacity), view(previous,oldSize), view(current,newSize));
  }
  function invalid(...args) {
    assert.equal(plan(...args), -1);
    assert.ok(spans.every(x => x === max), "invalid pose update changed spans");
  }
  for (const [a,b] of [[0,0],[0,15],[17,17],[16,32],[32,16],[1,16],[0,1040],[max,max]]) {
    invalid(8,a,b);
  }
  const reference = dirty => {
    if (!dirty.length) return [];
    const gaps = dirty.slice(1).map((row,i) => [dirty[i]+1,row])
      .filter(([lo,hi]) => hi-lo >= 2)
      .sort(([a,b],[c,d]) => (d-c)-(b-a) || a-c)
      .slice(0,3).sort(([a],[b]) => a-b);
    return [dirty[0], ...gaps.flat(), dirty.at(-1)+1].map(row => 16*row);
  };
  function checkPoses(rows, dirty, cold = false) {
    const n = rows * 16, oldSize = cold ? 0 : n;
    for (let i = 0; i < n; i++) previous[i] = (i*31 + rows) & 255;
    current.set(previous);
    for (const i of dirty) current[i*16 + i%16] ^= 0x80;
    const want = cold ? [0,n] : reference(dirty);
    const before = bytes.slice(64);
    if (want.length) invalid(want.length-1,oldSize,n);
    for (const capacity of [want.length, spans.length]) {
      const count = plan(capacity,oldSize,n);
      assert.equal(count, want.length/2);
      assert.deepEqual([...spans.slice(0,want.length)], want);
      assert.ok(spans.subarray(want.length).every(x => x === max));
      const replay = cold ? new Uint8Array(n) : previous.slice(0,n);
      for (let i = 0; i < 2*count; i += 2) {
        const [lo,hi] = spans.subarray(i,i+2);
        replay.set(current.subarray(lo,hi),lo);
      }
      assert.deepEqual(replay, current.subarray(0,n));
    }
    assert.deepEqual(bytes.subarray(64), before);
  }
  checkPoses(1,[],true);
  checkPoses(64,[],true);
  checkPoses(1,[0]);
  checkPoses(64,[]);
  checkPoses(64,[63]); // last byte of the last row
  checkPoses(64,[0,63]);
  checkPoses(64,[2,4,7]); // merge across one row, split across two
  checkPoses(64,[0,3,6,9,12]); // retain the three earliest equal gaps
  checkPoses(64,[0,3,6,9,63]); // evict only the last tie
  checkPoses(64,[1,4,12,21,31,44,63]);
  checkPoses(64,Array.from({length:64}, (_,i) => i));
  let seed = 195;
  for (let n = 1; n <= 64; n++) {
    for (const density of [0.1,0.35,0.9]) {
      const dirty = [];
      for (let i = 0; i < n; i++) {
        seed = (Math.imul(seed,1664525) + 1013904223) >>> 0;
        if (seed / 2**32 < density) dirty.push(i);
      }
      checkPoses(n,dirty);
    }
  }
}

// Wrap a full external KSCN snapshot in the same WASM page as the other
// tests. Keep the input, projected boxes and destination disjoint.
{
  const count = 64;
  const snapshot = new Uint8Array(api.memory.buffer, start+4096, 180+180*count);
  const bounds = new Float32Array(api.memory.buffer, start+16384, 4*count);
  const dst = new Uint8Array(api.memory.buffer, start+32768, 16384);
  const data = new DataView(snapshot.buffer, snapshot.byteOffset, snapshot.byteLength);
  const word = (p,v) => data.setUint32(p,v,true);
  const scalar = (p,v) => data.setFloat32(p,v,true);
  const identity = p => { for (let i=0; i<4; i++) scalar(p+20*i,1); };
  [0x4e43534b,1,1,0,1,count,1,count,count,count,snapshot.length].forEach((v,i) => word(i*4,v));
  identity(48);
  identity(112);
  for (let i=0; i<count; i++) {
    const t = 180+68*i, m = 180+68*count+32*i, a = 180+100*count+80*i;
    const x = (i%8)/4-0.875, y = 0.875-Math.floor(i/8)/4, radius = 3/32;
    for (const p of [t,m,a]) word(p,i+1);
    identity(t+4);
    scalar(t+4,radius);
    scalar(t+24,radius);
    scalar(t+52,x);
    scalar(t+56,y);
    scalar(m+4,i%2);
    scalar(m+16,1);
    word(a+8,1);
    identity(a+16);
    bounds.set([x-radius,y-radius,x+radius,y+radius],4*i);
  }
  let crc = -1;
  for (const byte of snapshot) {
    crc ^= byte;
    for (let bit=0; bit<8; bit++) crc = (crc>>>1) ^ ((crc&1) ? 0x82f63b78 : 0);
  }
  word(44,~crc);
  const expected = withSceneBounds(snapshot,bounds);
  const view = (array,n) => BigInt(n) << 32n | BigInt(array.byteOffset);
  function pack(capacity=expected.length, length=snapshot.length, coords=bounds.length) {
    return api.PackSceneBounds(view(dst,capacity),view(snapshot,length),view(bounds,coords));
  }
  function invalid(...args) {
    dst.fill(0xa5);
    assert.equal(pack(...args),0);
    assert.ok(dst.every(b => b === 0xa5), "invalid scene wrote partial output");
  }
  invalid(expected.length-1);
  invalid(dst.length,47);
  invalid(dst.length,snapshot.length-1);
  invalid(dst.length,snapshot.length,bounds.length-1);
  invalid(dst.length,snapshot.length,bounds.length+1);
  for (const [p,bad] of [[0,0],[4,2],[40,snapshot.length+1]]) {
    const saved = data.getUint32(p,true);
    word(p,bad);
    invalid();
    word(p,saved);
  }
  for (const n of [0,65]) {
    word(20,n);
    word(40,180+180*n);
    invalid(dst.length,180+180*n,4*n);
  }
  word(20,count);
  word(40,snapshot.length);
  // A bad final box must reject the entire packet before the header is written.
  const last = bounds.slice(-4);
  for (const box of [[2,0,1,1],[0,2,1,1],[NaN,0,1,1],[0,-Infinity,1,1],[0,0,Infinity,1]]) {
    bounds.set(box,bounds.length-4);
    invalid();
  }
  bounds.set(last,bounds.length-4);
  assert.equal(pack(),expected.length);
  assert.deepEqual(dst.subarray(0,expected.length),expected);
  assert.ok(dst.subarray(expected.length).every(b => b === 0xa5));
}

function check(name, args, commands) {
  const pos = 20, end = pos + 20*commands.length;
  reject(name, args, pos, end-1);
  bytes.fill(0xa5);
  assert.equal(api[name](slice(end), pos, ...args), end, name);
  assert.deepEqual(decodeCommands(bytes.subarray(pos,end)), commands, name);
  assert.ok(bytes.subarray(0,pos).every(b => b === 0xa5));
  assert.ok(bytes.subarray(end).every(b => b === 0xa5));
}
function reject(name, args, pos=0, capacity=bytes.length) {
  bytes.fill(0xa5);
  assert.equal(api[name](slice(capacity), pos, ...args), 0, name);
  assert.ok(bytes.every(b => b === 0xa5), name + " left a partial command");
}

check("Dispatch", [5,9,4,2], [dispatch]);
check("Draw", [15,3], [draw]);
check("DrawIndexed", [15,3], [indexed]);
check("DispatchGrid", [5,...grid], [dispatch]);
check("DispatchGrid", [max,0,65535*256,1,1,256,1], [{kernel:max,x:0,y:65535,z:1}]);
check("DispatchBatch", [5,3,9,4,2], [dispatch, {...dispatch,kernel:6}, {...dispatch,kernel:7}]);
check("DispatchBatch", [max,1,9,4,2], [{...dispatch,kernel:max}]);
for (const flag of [0,1]) {
  const indirect = {kernel:5,indirect:"args",offset:4};
  const indirectDraw = {draw:true,indirect:"args",offset:16};
  if (flag) indirectDraw.index = "indices";
  check("DispatchIndirect", [5,4], [indirect]);
  check("DrawIndirect", [16,flag], [indirectDraw]);
  check("DispatchGridDraw", [5,...grid,15,3,flag], [dispatch,flag ? indexed : draw]);
  check("DispatchGridDrawIndirect", [5,...grid,16,flag], [dispatch,indirectDraw]);
  check("DispatchDrawIndirect", [5,4,16,flag], [indirect,indirectDraw]);
}
for (const dims of [[1,1,1,0,1,1], [1,1,1,1,1,65], [1,1,1,256,2,1], [max,1,1,1,1,1], [1,1,65536,1,1,1]]) {
  assert.equal(api.GridFits(...dims), 0);
  reject("DispatchGrid", [0,...dims]);
  reject("DispatchGridDraw", [0,...dims,1,1,0]);
  reject("DispatchGridDrawIndirect", [0,...dims,0,0]);
}
reject("DispatchDrawIndirect", [0,4,6,0]);
reject("DispatchDrawIndirect", [0,1,8,1]);
reject("DispatchGridDrawIndirect", [0,...grid,6,0]);
reject("DispatchGridDrawIndirect", [0,...grid,0,1], 1);
reject("DispatchBatch", [1,0,1,1,1]);
reject("DispatchBatch", [0,max,1,1,1]);
reject("DispatchBatch", [max,2,1,1,1]);
reject("DispatchBatch", [0,1,1,65536,1]);
reject("DispatchGridDraw", [0,...grid,1,1,0], 1);
reject("DispatchBatch", [0,1,1,1,1], max-15);

const counts = new Uint32Array(api.memory.buffer, start, 4);
counts.fill(max);
assert.equal(api.GridSize(slice(2),...grid), 0);
assert.equal(api.GridSize(slice(4),1,1,1,0,1,1), 0);
assert.deepEqual([...counts], [max,max,max,max]);
assert.equal(api.GridSize(slice(3),...grid), 1);
assert.deepEqual([...counts], [9,4,2,max]);
assert.equal(api.GridSize(slice(4),0,4,1,16,4,1), 1);
assert.deepEqual([...counts], [0,1,1,max]);

function pack(name, pos, value, expected) {
  const end = pos + expected.length;
  reject(name, [value], pos, end-1);
  reject(name, [value], pos-1);
  reject(name, [value], max-15);
  bytes.fill(0xa5);
  assert.equal(api[name](slice(end),pos,value), 1, name);
  const want = new Uint8Array(bytes.length).fill(0xa5);
  want.set(expected,pos);
  assert.deepEqual(bytes, want, name);
}
pack("PackU32",4,0xfedcba98,[0x98,0xba,0xdc,0xfe]);
pack("PackI32",4,-2,[0xfe,0xff,0xff,0xff]);
pack("PackBool",4,1,[1,0,0,0]);
pack("PackBool",4,0,[0,0,0,0]);
pack("PackF32",4,-0,[0,0,0,0x80]);
for (const value of [Infinity,-Infinity,NaN]) reject("PackF32",[value],4);

const floats = new Float32Array(api.memory.buffer, start + bytes.length, 17);
const values = n => BigInt(n)<<32n | BigInt(floats.byteOffset);
for (const [name,n] of [["PackVec4",4],["PackMat3",9],["PackMat4",16]]) {
  for (let i = 0; i < n; i++) floats[i] = i * 1.5 - 0.25;
  const expected = new DataView(new ArrayBuffer(n === 9 ? 48 : n*4));
  for (let i = 0; i < n; i++) {
    const padding = n === 9 ? Math.floor(i/3) : 0;
    expected.setFloat32(4*(i+padding),floats[i],true);
  }
  pack(name,16,values(n),new Uint8Array(expected.buffer));
  reject(name,[values(n)],4);
  reject(name,[values(n-1)],16);
  reject(name,[values(n+1)],16);
  for (const value of [Infinity,-Infinity,NaN]) {
    floats[n-1] = value;
    reject(name,[values(n)],16);
  }
}
{
  const identity = [1,0,0,0, 0,1,0,0, 0,0,1,0, 0,0,0,1];
  const cube = new Float32Array([1,0,0,1, -1,0,0,1, 0,-1,0,1, 0,1,0,1, 0,0,1,0, 0,0,-1,1]);
  // Rescaling the same clip volume must not overflow or underflow the norm.
  for (const factor of [1,2**120,2**-120]) {
    floats.set(identity.map(v=>v*factor));
    pack("PackFrustum",16,values(16),new Uint8Array(cube.buffer));
  }
  // Camera at (3,-2,5), looking along -Z. Near and far distances are 1
  // and 9. At depth d the half-width is d/2 and the half-height is d/3.
  const perspective = [2,0,0,0, 0,3,0,0, 0,0,-9/8,-1, -6,6,4.5,5];
  floats.set(perspective);
  bytes.fill(0xa5);
  assert.equal(api.PackFrustum(slice(96),0,values(16)),1);
  assert.ok(bytes.subarray(96).every(b=>b===0xa5));
  assert.deepEqual([...floats.subarray(0,16)],perspective);
  const planes = new Float32Array(api.memory.buffer,start,24);
  const expected = [[2,0,-1,-1],[-2,0,-1,11],[0,-3,-1,-1],[0,3,-1,11],[0,0,-1,4],[0,0,1,4]];
  for (const [i,row] of expected.entries()) {
    const norm = Math.hypot(...row.slice(0,3));
    for (let j=0; j<4; j++) assert.ok(Math.abs(planes[4*i+j]-row[j]/norm)<1e-6, "plane "+i+" term "+j);
  }
  for (const n of [0,15,17]) reject("PackFrustum",[values(n)],16);
  reject("PackFrustum",[values(16)],4);
  for (let i=0; i<16; i++) {
    for (const v of [NaN,Infinity,-Infinity]) {
      floats[i] = v;
      reject("PackFrustum",[values(16)],16);
    }
    floats[i] = perspective[i];
  }
  // Collapse each plane in turn, including a projection at infinite far.
  for (const [row,sign] of [[0,-1],[0,1],[1,1],[1,-1],[2,0],[2,1]]) {
    floats.set(perspective);
    for (let j=0; j<3; j++) floats[4*j+row] = sign*floats[4*j+3];
    reject("PackFrustum",[values(16)],16);
  }
  floats.set(identity);
  floats[10] = 2**-120;
  floats[14] = 2**120;
  reject("PackFrustum",[values(16)],16); // Normalized offset exceeds f32.
}
assert.equal(api.PackNormal(slice(48)), 1);
assert.deepEqual([...new Float32Array(api.memory.buffer,start,12)], [0,1,2,0,3,4,5,0,6,7,8,0]);
console.log("std.selena wasm32 command checks passed");

if (installed) {
  const single = header + '@export("run")\nfunc Run(mut dst: []mut u8) -> usize { return shader.Dispatch(dst,0,5,9,4,2) }\n';
  const packer = '@export("pack")\nfunc Pack(mut dst: []mut u8, values: []f32) -> bool { return shader.PackMat4(dst,0,values) }\n';
  const normal = compile(single);
  const lean = compile(single, ["--opt-dce"]);
  const both = compile(single + packer, ["--opt-dce"]);
  for (const {api} of [normal, lean, both]) {
    const base = api.memory.grow(1)*65536;
    assert.equal(api.run(20n<<32n | BigInt(base)), 20);
    assert.deepEqual(decodeCommands(new Uint8Array(api.memory.buffer,base,20)), [dispatch]);
  }
  const retained = Object.keys(lean.api).filter(name => name.startsWith("std_selena__"));
  console.log("wasm bytes", {dispatch:normal.size, dispatchDCE:lean.size, dispatchAndMat4DCE:both.size});
  console.log("dispatch-only DCE", {functions:lean.functions.length, stdExports:retained.length});
  if (requireDCE) {
    assert.deepEqual(retained, []);
    assert.ok(lean.functions.includes("std_selena__Dispatch"));
    assert.ok(!lean.functions.includes("std_selena__PackMat4"));
    assert.ok(both.functions.includes("std_selena__PackMat4"));
    assert.ok(lean.size < both.size);
  }
}

// Include the JS-to-Wasm boundary. Measure complete streams, without GPU
// work, decoding or allocations in the timed functions.
if (process.argv.includes("--bench")) {
  const dst = slice(bytes.length);
  function equivalent(first, second, ...args) {
    bytes.fill(0xa5);
    const end = api[first](dst, ...args);
    assert.ok(end > 0);
    const want = bytes.slice();
    bytes.fill(0xa5);
    assert.equal(api[second](dst, ...args), end);
    assert.deepEqual(bytes, want);
  }
  equivalent("DispatchGridDraw", "SeparatePair", 0,5,...grid,15,3,0);
  equivalent("DispatchBatch", "SeparateDispatches", 0,0,64,9,4,2);
  const cases = [];
  function bench(label, n, f) {
    for (let i = 0; i < n; i++) f();
    cases.push({label, n, f, samples:[]});
  }
  bench("grid + draw, 2 calls", 200000, () => api.Draw(dst, api.DispatchGrid(dst,0,5,65,31,7,8,8,4),15,3));
  bench("separate inside Kuda", 200000, () => api.SeparatePair(dst,0,5,65,31,7,8,8,4,15,3,0));
  bench("grid + draw, 1 call ", 200000, () => api.DispatchGridDraw(dst,0,5,65,31,7,8,8,4,15,3,0));
  bench("64 kernels, 64 calls", 20000, () => {
    let pos = 0;
    for (let k = 0; k < 64; k++) pos = api.Dispatch(dst,pos,k,9,4,2);
  });
  bench("loop inside Kuda    ", 20000, () => api.SeparateDispatches(dst,0,0,64,9,4,2));
  bench("64 kernels, 1 call  ", 20000, () => api.DispatchBatch(dst,0,0,64,9,4,2));
  // Interleave cases and rotate the first one to reduce scheduling bias.
  for (let trial = 0; trial < 9; trial++) {
    for (let j = 0; j < cases.length; j++) {
      const {f,n,samples} = cases[(j+trial)%cases.length];
      const begin = performance.now();
      for (let i = 0; i < n; i++) f();
      samples.push((performance.now() - begin)*1e6/n);
    }
  }
  for (const {label,samples} of cases) {
    samples.sort((a,b) => a-b);
    console.log(label, samples[4].toFixed(1), "ns/stream (median of 9)");
  }
}
