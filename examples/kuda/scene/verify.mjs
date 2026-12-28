// Run against the output of either kuda build or kuda web-build --scene3d.
// Usage: node examples/kuda/scene/verify.mjs dist/scene/scene.wasm [plan.json]
import assert from "node:assert/strict";
import {createHash} from "node:crypto";
import {readFileSync} from "node:fs";
import {withSceneBounds} from "../../../adapter/kuda/scene.mjs";

const plan = readFileSync(process.argv[3] ?? new URL("../scene-shader/plan.json", import.meta.url));
const digest = createHash("sha256").update(plan).digest();
const wasm = new WebAssembly.Module(readFileSync(process.argv[2]));
assert.deepEqual(WebAssembly.Module.imports(wasm), []);
const {memory, scene_frame, scene_packet, scene_plan, scene_digest} = new WebAssembly.Instance(wasm).exports;
const base = memory.grow(3) * 65536, input = base + 65536, output = input + 65536;
const slice = (p, n) => BigInt(p) | BigInt(n) << 32n;
const bytes = packed => Buffer.from(memory.buffer, Number(packed & 0xffffffffn), Number(packed >> 32n));
const state = Buffer.from(memory.buffer, base, 4096);
let epoch = 0, retained;
function reset() {
  state.fill(0);
  epoch = 0;
  retained = undefined;
}

function checksum(b, field) {
  let crc = -1;
  for (let i = 0; i < b.length; i++) {
    if (i < field || i >= field + 4) crc ^= b[i];
    for (let bit = 0; bit < 8; bit++) crc = (crc >>> 1) ^ ((crc & 1) ? 0x82f63b78 : 0);
  }
  return ~crc >>> 0;
}

// Build independent KSCN v1 snapshots, including sizes the two-object demo
// never emits. Each letter is a material. Runs must preserve object order.
function packet(id, colors, scale = 1) {
  const n = colors.length, data = Buffer.alloc(180 + 180*n);
  const word = (p, v) => data.writeUInt32LE(v, p);
  const f32 = (p, v) => data.writeFloatLE(v, p);
  const identity = p => { for (let i = 0; i < 4; i++) f32(p + 20*i, 1); };
  data.write("KSCN");
  word(4, 1);
  data.writeBigUInt64LE(BigInt(id), 8);
  [1, n, 1, n, n, n, data.length].forEach((v, i) => word(16 + 4*i, v));
  identity(48);
  identity(112);
  for (let i = 0; i < n; i++) {
    const t = 180 + 68*i, m = 180 + 68*n + 32*i, a = 180 + 100*n + 80*i;
    for (const p of [t, m, a]) word(p, i + 1);
    identity(t + 4);
    f32(t + 4, scale);
    f32(t + 24, scale);
    f32(t + 52, i / n);
    f32(m + 4, colors.charCodeAt(i) / 128);
    f32(m + 16, 1);
    word(a + 8, 1);
    identity(a + 16);
  }
  word(44, checksum(data, 44));
  return data;
}

// Keep the frame ID, epoch and object count. Copy selected records in
// wire order with their original one-based IDs.
function delta(full, tx = [], materials = [], camera = false) {
  const data = Buffer.alloc(48 + 132*Number(camera) + 68*tx.length + 32*materials.length);
  full.copy(data, 0, 0, 48);
  [Number(camera),tx.length,materials.length,0,data.length].forEach((v,i) => data.writeUInt32LE(v,24+4*i));
  let p = 48;
  if (camera) p += full.copy(data,p,48,180);
  const firstMaterial = 180 + 68*full.readUInt32LE(20);
  for (const [indices,base,stride] of [[tx,180,68],[materials,firstMaterial,32]]) {
    for (const i of indices) p += full.copy(data,p,base+i*stride,base+(i+1)*stride);
  }
  assert.equal(p, data.length);
  data.writeUInt32LE(checksum(data,44),44);
  return data;
}

function frame(data = [], limit = 65536) {
  new Uint8Array(memory.buffer, input, data.length).set(data);
  const previous = Buffer.from(state);
  const size = scene_frame(slice(base, 4096), slice(input, data.length), slice(output, limit));
  if (!size) {
    const changed = state.findIndex((v,i) => v !== previous[i]);
    assert.equal(changed, -1, "failed frame changed retained state at byte " + changed);
    return null;
  }
  assert.ok(size <= limit);
  const b = Buffer.from(memory.buffer, output, size);
  const word = p => b.readUInt32LE(p);
  assert.equal(b.toString("ascii", 0, 4), "KGPU");
  assert.equal(word(4), 0x600002);
  assert.equal(word(8), size);
  assert.equal(word(56), checksum(b, 56));
  assert.deepEqual(b.subarray(64, 96), digest);
  const cold = word(24) !== epoch;
  assert.equal(word(12), cold && epoch ? 5 : 1);
  if (cold) retained = undefined;
  epoch = word(24);
  const draws = [], uniforms = [], writes = [], cameras = [];
  const created = [], bound = [], updated = [];
  let count = 0, p = word(32), last = 0, vertexBound = false;
  const end = p + word(36);
  assert.equal(p, 96);
  assert.ok(end <= word(40) && word(40)+word(44) === size);
  while (p < end) {
    const op = word(p), len = word(p+4);
    assert.ok(len >= 8 && len % 8 === 0 && p + len <= end);
    if (op === 0x10 && word(p+8) === 0x10003) {
      assert.ok(cold && !retained);
      const n = word(p+12);
      assert.ok(n > 0 && n <= 1024 && n % 16 === 0);
      retained = Buffer.alloc(n);
    }
    if (op === 0x11 || op === 0x30) {
      const start = word(p+16), n = word(p+20);
      assert.ok(start >= word(40));
      const blob = b.subarray(start, start+n);
      assert.equal(blob.length, n);
      if (op === 0x11) assert.equal(blob.toString(), JSON.parse(plan).render.source);
      else if (word(p+8) === 0x10003) {
        const offset = word(p+12);
        assert.ok(retained && !vertexBound && offset >= last && offset+n <= retained.length);
        assert.ok(offset % 16 === 0 && n > 0 && n % 16 === 0);
        blob.copy(retained, offset);
        writes.push([offset,n]);
        last = offset+n;
      } else {
        assert.equal(n, 128);
        updated.push(word(p+8) - 0x10004);
        cameras.push(Array.from({length: 16}, (_, i) => blob.readFloatLE(4*i)));
        const normal = Array.from({length: 12}, (_, i) => blob.readFloatLE(64 + 4*i));
        assert.deepEqual(normal, [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0]);
        uniforms.push(Array.from({length: 4}, (_, i) => blob.readFloatLE(112 + 4*i)));
      }
    }
    if (op === 0x23) {
      assert.ok(retained && !vertexBound);
      assert.deepEqual([word(p+8),word(p+12),word(p+16),word(p+20)], [0,0x10003,0,retained.length]);
      vertexBound = true;
    }
    if (op === 0x13) {
      const slot = word(p+8) - 0x10044, entry = word(p+24);
      assert.equal(word(p+20), 1);
      assert.equal(word(entry+8), 0x10004 + slot);
      assert.equal(word(entry+16), 128);
      created.push(slot);
    }
    if (op === 0x22) bound.push(word(p+12) - 0x10044);
    if (op === 0x24) draws.push([word(p+8), word(p+12), word(p+16), word(p+20)]);
    count++;
    p += len;
  }
  assert.equal(count, word(28));
  assert.equal(word(end-8), 0x28);
  assert.equal(bound.length, draws.length);
  assert.ok(vertexBound);
  assert.ok(writes.length <= 4);
  if (cold) assert.deepEqual(writes, [[0,retained.length]]);
  assert.deepEqual(retained, state.subarray(1024,1024+retained.length));
  const rows = Array.from({length:retained.length/16}, (_,i) =>
    Array.from({length:4}, (_,k) => retained.readFloatLE(16*i+4*k)));
  const poses = rows.map(row => row[0]);
  return {draws, uniforms, created, bound, updated, poses, rows, writes, cameras, size,
    id: b.readBigUInt64LE(16), epoch, flags: word(12), wire:Buffer.from(b)};
}

// web-build intentionally retains only the scene_frame entry point.
if (scene_packet) {
  assert.deepEqual(bytes(scene_plan()), plan);
  assert.deepEqual(bytes(scene_digest()), digest);
  assert.equal(scene_packet(slice(input, 539), 1n, true), 0);
  assert.equal(scene_packet(slice(input, 540), 1n, true), 540);
  assert.equal(frame(Buffer.from(memory.buffer, input, 540)).draws.length, 2);
  reset();
}

assert.equal(frame([2]), null);
assert.equal(frame([], 128), null);
const first = frame();
assert.equal(first.id, 1n);
assert.deepEqual(first.draws, [[3, 2, 0, 0]]);
assert.deepEqual(first.poses, [-0.48, 0.48].map(Math.fround));
assert.deepEqual(first.uniforms, [[0.0625, 0.75, 0.9375, 1]]);
assert.deepEqual(first.cameras[0], [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1]);
assert.deepEqual(frame([0]).uniforms, []);
assert.equal(frame([1], 480), null);
const split = frame([1]);
assert.equal(split.id, 3n);
assert.deepEqual(split.draws, [[3, 1, 0, 0], [3, 1, 0, 1]]);
assert.deepEqual(split.uniforms, [[1, 0.25, 0.0625, 1]]);
assert.deepEqual(frame([1]).uniforms, []);
assert.deepEqual(frame().draws, first.draws);

// View translation must be scaled by projection. Run 1 remains idle during
// the update. It must receive the new camera when it becomes active again.
function moved(id, colors) {
  const data = packet(id, colors);
  data.writeFloatLE(0.25, 48 + 48);
  data.writeFloatLE(2, 112);
  data.writeUInt32LE(1, 176);
  data.writeUInt32LE(checksum(data, 44), 44);
  return data;
}
reset();
assert.equal(frame(packet(1, "AB")).cameras.length, 2);
const translated = frame(moved(2, "AA"));
assert.equal(translated.cameras.length, 1);
assert.equal(translated.cameras[0][0], 2);
assert.equal(translated.cameras[0][5], -1);
assert.equal(translated.cameras[0][12], 0.5);
assert.deepEqual(frame(moved(3, "AB")).cameras, translated.cameras);
assert.deepEqual(frame(moved(4, "AB")).cameras, []);
const cameraOnly = frame(packet(5, "AB"));
assert.equal(cameraOnly.cameras.length, 2);
assert.deepEqual(cameraOnly.writes, []);
assert.deepEqual(frame(moved(6, "BB")).updated, [1]);
assert.deepEqual(frame(moved(7, "BA")).updated, [0]);

reset();
const invalid = packet(1, "AA");
invalid[200] ^= 1;
assert.equal(frame(invalid), null);
invalid.writeUInt32LE(checksum(invalid, 44), 44);
assert.equal(frame(invalid), null); // Valid CRC, unsupported transform.
assert.equal(frame(packet(1, "A".repeat(65))), null);
const mixed = frame(packet(1, "AABBBACC"));
assert.deepEqual(mixed.draws, [[3, 2, 0, 0], [3, 3, 0, 2], [3, 1, 0, 5], [3, 2, 0, 6]]);
assert.deepEqual(mixed.poses, Array.from({length: 8}, (_, i) => i / 8));
assert.deepEqual(mixed.created, [0, 1, 2]);
assert.deepEqual(mixed.bound, [0, 1, 0, 2]);
assert.equal(frame(packet(1, "AABBBACC")), null); // Stale frame.
const tintOnly = frame(packet(2, "AABBBADD"));
assert.deepEqual(tintOnly.updated, [2]);
assert.deepEqual(tintOnly.writes, []);
const shuffled = frame(packet(3, "DDBADDBA"));
assert.deepEqual(shuffled.bound, [2, 1, 0, 2, 1, 0]);
assert.deepEqual(shuffled.updated, []);
assert.equal(frame(packet(4, "ECDBBEEA"), 768), null);
const expanded = frame(packet(4, "ECDBBEEA"));
assert.deepEqual(expanded.bound, [3, 4, 2, 1, 3, 0]);
assert.deepEqual(expanded.created, [3, 4]);
assert.deepEqual(expanded.updated, [3, 4]);
reset();
const worst = frame(packet(1, "AB".repeat(32)));
assert.equal(worst.draws.length, 64);
assert.equal(worst.uniforms.length, 2);
assert.deepEqual(worst.bound, Array.from({length: 64}, (_, i) => i%2));
assert.deepEqual(worst.draws.at(-1), [3, 1, 0, 63]);
assert.deepEqual(frame(packet(2, "A".repeat(64))).draws, [[3, 64, 0, 0]]);
assert.deepEqual(frame(packet(3, "AB".repeat(32))).uniforms, []);
reset();
const colors = String.fromCharCode(...Array.from({length: 64}, (_, i) => 32+i));
assert.equal(frame(packet(1, colors), 12288), null);
const full = frame(packet(1, colors));
assert.equal(full.uniforms.length, 64);
assert.equal(full.created.length, 64);
const reverseColors = packet(2, [...colors].reverse().join(""));
const reversed = frame(reverseColors);
assert.deepEqual(reversed.bound, Array.from({length: 64}, (_, i) => 63-i));
assert.deepEqual(reversed.updated, []);
const allIDs = Array.from({length:64}, (_,i) => i);
const allChanged = moved(3,colors);
const refresh = frame(allChanged);
assert.deepEqual(refresh.updated, allIDs);
reset();
frame(packet(1,colors));
assert.deepEqual(frame(delta(reverseColors,[],allIDs)), reversed);
assert.deepEqual(frame(delta(allChanged,allIDs,allIDs,true)), refresh);
reset();
frame(packet(1, colors));
frame(reverseColors);
// Retain physical bindings even when the preceding snapshot remapped
// every logical slot. A transform-only update has no material records.
const changedLast = packet(3, colors, 1/2);
const lastRow = frame(delta(changedLast, [63]));
assert.deepEqual(lastRow.bound, reversed.bound);
assert.deepEqual(lastRow.updated, []);
assert.deepEqual(lastRow.writes, [[63*16,16]]);
assert.deepEqual(lastRow.rows[63], [63/64,0,1/2,0]);
reset();
assert.deepEqual(frame(packet(1, "A")).draws, [[3, 1, 0, 0]]);

// Switch between the two demo sizes in a single player. Only an object
// count change should reset the KGPU resources. A failed submit must not
// advance the sequence or record any of the attempted allocations.
reset();
assert.equal(frame([0]).epoch, 1);
for (const mode of [2, 63, 74, 255]) assert.equal(frame([mode]), null);
assert.equal(frame([64], 128), null);
const grid = frame([64]);
assert.deepEqual([grid.id, grid.epoch, grid.flags], [2n, 2, 5]);
assert.deepEqual(grid.uniforms, first.uniforms);
assert.deepEqual(grid.draws, [[3, 64, 0, 0]]);
assert.equal(grid.rows.length, 64);
for (const [i, [x, y, scale, depth]] of grid.rows.entries()) {
  assert.equal(x, (i%8) * 0.25 - 0.875);
  assert.equal(depth, 0.5);
  const centerY = 0.875 - Math.floor(i/8) * 0.25;
  assert.ok(scale > 0 && Math.abs(centerY - y) + scale < 0.125);
}
const animated = frame([64]);
assert.notDeepEqual(animated.rows, grid.rows);
assert.deepEqual(animated.uniforms, []);
const bands = frame([65]);
assert.deepEqual([bands.id, bands.epoch, bands.flags], [4n, 2, 1]);
assert.deepEqual(bands.draws, Array.from({length: 8}, (_, i) => [3, 8, 0, i*8]));
assert.equal(bands.uniforms.length, 7);
assert.equal(new Set(bands.uniforms.map(color => color.join(","))).size, 7);
assert.deepEqual(frame([65]).uniforms, []);
assert.equal(frame([66], 4096), null);
const alternating = frame([66]);
assert.deepEqual([alternating.id, alternating.epoch, alternating.flags], [6n, 2, 1]);
assert.deepEqual(alternating.draws, Array.from({length: 64}, (_, i) => [3, 1, 0, i]));
// Both colors already exist in the first and last row's physical slots.
assert.deepEqual(alternating.bound, Array.from({length: 64}, (_, i) => i%2 ? 7 : 0));
assert.deepEqual(alternating.updated, []);
assert.deepEqual(alternating.created, []);
const grouped = frame([67]);
assert.deepEqual(grouped.draws, [[3, 32, 0, 0], [3, 32, 0, 32]]);
assert.deepEqual(grouped.bound, [0, 7]);
assert.deepEqual(grouped.updated, []);
assert.deepEqual(grouped.created, []);
assert.deepEqual(frame([64]).draws, grid.draws);
assert.equal(frame([1], 512), null);
const pair = frame([1]);
assert.deepEqual([pair.id, pair.epoch, pair.flags], [9n, 3, 5]);
assert.deepEqual(pair.draws, split.draws);
assert.deepEqual(pair.uniforms, [...first.uniforms, ...split.uniforms]);

// Compare the same animation tick. Stable grouping must preserve every
// position, depth and tint, even though the order of the rows changes.
reset();
const ordered = frame([66]);
reset();
const sorted = frame([67]);
assert.deepEqual(ordered.created, [0, 1]);
assert.deepEqual(ordered.uniforms, [...first.uniforms, ...split.uniforms]);
assert.deepEqual(ordered.bound, Array.from({length: 64}, (_, i) => i%2));
assert.deepEqual(sorted.uniforms, ordered.uniforms);
assert.deepEqual(sorted.bound, [0, 1]);
assert.deepEqual(sorted.draws, grouped.draws);
for (let i = 0; i < 64; i++) {
  const j = 32*(i%2) + Math.floor(i/2);
  assert.deepEqual(sorted.rows[j], ordered.rows[i]);
  assert.equal(sorted.bound[Math.floor(j/32)], ordered.bound[i]);
}
reject(delta(packet(2, "AB".repeat(32)), [27])); // Grouped baseline.
reject(delta(packet(2, "AB".repeat(32)), [], [63]));

// Sixteen stacks of four overlapping triangles. Each layer can share a
// draw across stacks, but later layers must stay behind earlier commands.
reset();
const stacks = frame([68]);
reset();
const layers = frame([69]);
assert.deepEqual(stacks.draws, ordered.draws);
assert.deepEqual(stacks.bound, ordered.bound);
assert.deepEqual(stacks.uniforms, ordered.uniforms);
assert.deepEqual(layers.uniforms, stacks.uniforms);
assert.deepEqual(layers.draws, Array.from({length:4}, (_,i) => [3,16,0,16*i]));
assert.deepEqual(layers.bound, [0,1,0,1]);
for (let i = 0; i < 64; i++) {
  const cell = Math.floor(i/4), layer = i%4;
  const [x,y,r] = stacks.rows[i];
  const [x0,y0,r0] = stacks.rows[4*cell];
  assert.ok(Math.abs(x-x0) < r+r0 && Math.abs(y-y0) < r+r0);
  assert.deepEqual(layers.rows[16*layer + cell], stacks.rows[i]);
  assert.equal(layers.bound[layer], stacks.bound[i]);
}
const replay = frame([68]);
assert.deepEqual([replay.id, replay.epoch, replay.flags], [2n,1,1]);
assert.deepEqual(replay.draws, stacks.draws);
assert.deepEqual(replay.updated, []);
assert.deepEqual(replay.created, []);

// Warm up once, then cover all 72 phases, including the reversal at tick
// 36 and the wrap from tick 72 to 73. Only triangle 27 changes radius.
function singleMover(mode) {
  reset();
  const cold = frame([mode]);
  assert.deepEqual(cold.draws, [[3,27,0,0],[3,1,0,27],[3,36,0,28]]);
  assert.deepEqual(cold.bound, [0,1,0]);
  assert.deepEqual(cold.created, [0,1]);
  assert.deepEqual(cold.writes, [[0,1024]]);
  const frames = [cold];
  for (let tick = 2; tick <= 73; tick++) {
    const next = frame([mode]), phase = tick % 72;
    assert.equal(next.id, BigInt(tick));
    assert.deepEqual(next.draws, cold.draws);
    assert.deepEqual(next.bound, cold.bound);
    assert.deepEqual(next.created, []);
    assert.deepEqual(next.updated, []);
    assert.deepEqual(next.writes, mode === 70 ? [[0,1024]] : [[27*16,16]]);
    const radius = 0.044 + 0.002 * Math.min(phase,72-phase);
    assert.ok(Math.abs(next.rows[27][2] - radius) < 1e-7);
    frames.push(next);
  }
  assert.deepEqual(frames.at(-1).rows, cold.rows);
  return frames;
}
const forced = singleMover(70), sparse = singleMover(71);
assert.deepEqual(sparse[0], forced[0]);
reset();
frame([70]);
reject([71], sparse[1].size-1);
for (let i = 1; i < forced.length; i++) {
  assert.deepEqual(sparse[i].rows, forced[i].rows);
  assert.equal(forced[i].size - sparse[i].size, 1024-16);
  const mode = 70 + i%2, expected = mode === 70 ? forced[i] : sparse[i];
  assert.deepEqual(frame([mode], expected.size), expected, "mode switch at tick " + (i+1));
}

// Camera and material edits share the fixed geometry of tick 18. Run a
// full cycle after setup to catch writes at the turn and the wraparound.
for (const mode of [72,73]) {
  reset();
  for (let tick = 1; tick <= 73; tick++) {
    const next = frame([mode]);
    const phase = Math.min(tick%72,72-tick%72);
    const camera = [...forced[0].cameras[0]];
    const tints = [...forced[0].uniforms];
    const f32 = Math.fround;
    if (mode === 72) camera[12] = f32((phase-18)*f32(0.002));
    else tints[1] = [1,0.25,f32(0.0625 + f32(phase*f32(0.025))),1];
    const uploads = tick === 1 || mode === 72 ? [0,1] : [1];
    assert.equal(next.id, BigInt(tick));
    assert.deepEqual(next.draws, forced[17].draws);
    assert.deepEqual(next.bound, forced[17].bound);
    assert.deepEqual(next.rows, forced[17].rows);
    assert.deepEqual(next.created, tick === 1 ? [0,1] : []);
    assert.deepEqual(next.writes, tick === 1 ? [[0,1024]] : []);
    assert.deepEqual(next.updated, uploads);
    assert.deepEqual(next.uniforms, uploads.map(i => tints[i]));
    assert.deepEqual(next.cameras, uploads.map(() => camera));
  }
}

// A different 64-object scene invalidates the one-row update baseline
// even though the epoch and buffer size stay the same.
for (const other of [[67],packet(2,"AB".repeat(32),1/32)]) {
  reset();
  frame([71]);
  frame(other);
  const resumed = frame([71]);
  assert.deepEqual(resumed.writes, [[0,1024]]);
  assert.deepEqual(resumed.rows, forced[2].rows);
  assert.deepEqual(resumed.draws, forced[2].draws);
  assert.deepEqual(resumed.bound, forced[2].bound);
  assert.deepEqual(resumed.uniforms, other.length === 1 ? [] : forced[0].uniforms);
  assert.deepEqual(frame([71]), sparse[3]);
}

// A raw snapshot preserves order even when geometry is disjoint. A caller
// can opt in using tight bounds, or conservatively combine objects into
// overlapping sets. All three use the same geometry and physical slots.
reset();
const snapshot = id => packet(id, "ABABABAB", 1/32);
const boxes = radius => Float32Array.from(Array.from({length:8}, (_,i) =>
  [i/8-radius,-radius,i/8+radius,radius]).flat());
const plain = frame(snapshot(1));
assert.deepEqual(plain.poses, Array.from({length:8}, (_,i) => i/8));
assert.deepEqual(plain.draws, Array.from({length:8}, (_,i) => [3,1,0,i]));
assert.deepEqual(plain.bound, [0,1,0,1,0,1,0,1]);

function reject(data, limit) {
  assert.equal(frame(data, limit), null);
}
const raw = snapshot(2);
const bounded = withSceneBounds(raw, boxes(1/32));
assert.deepEqual(Buffer.from(bounded.subarray(4,4+raw.length)), raw);
reject(withSceneBounds(snapshot(1), boxes(1/32))); // stale sequence
reject(bounded.subarray(0,51));
reject(bounded.subarray(0,bounded.length-1));
reject(Buffer.concat([bounded,Buffer.alloc(1)]));
for (const offset of [0,4,4+44]) {
  const corrupt = Buffer.from(bounded);
  corrupt[offset] ^= 1;
  reject(corrupt);
}
for (const value of [NaN,Infinity,-Infinity,-1]) {
  const corrupt = Buffer.from(bounded);
  corrupt.writeFloatLE(value,corrupt.length-4); // last maxY, below minY for -1
  reject(corrupt);
}
reject(bounded, 384);
const tight = frame(bounded);
assert.deepEqual([tight.id, tight.epoch, tight.flags], [2n,1,1]);
assert.deepEqual(tight.draws, [[3,4,0,0],[3,4,0,4]]);
assert.deepEqual(tight.bound, [0,1]);
assert.deepEqual(tight.rows, [0,2,4,6,1,3,5,7].map(i => plain.rows[i]));
assert.deepEqual(tight.writes, [[16,96]]);
assert.deepEqual(tight.updated, []);
assert.deepEqual(tight.created, []);
reject(delta(snapshot(3), [0])); // Bounded snapshot changed the row order.
reject(delta(snapshot(3), [], [7], true));

const stacksOfFour = Float32Array.from(Array.from({length:8}, (_,i) =>
  i < 4 ? [-1,-1,0.42,1] : [0.46,-1,1,1]).flat());
const partial = frame(withSceneBounds(snapshot(3), stacksOfFour));
assert.deepEqual(partial.draws, Array.from({length:4}, (_,i) => [3,2,0,2*i]));
assert.deepEqual(partial.bound, [0,1,0,1]);
assert.deepEqual(partial.rows, [0,4,1,5,2,6,3,7].map(i => plain.rows[i]));
assert.deepEqual(partial.writes, [[16,96]]);
const touching = frame(withSceneBounds(snapshot(4), boxes(1/16)));
assert.deepEqual(touching.draws, plain.draws);
assert.deepEqual(touching.rows, plain.rows);
assert.deepEqual(touching.writes, [[16,96]]);
reject(delta(snapshot(5), [0])); // Even unchanged order needs a raw baseline.
reject(delta(snapshot(5), [], [], true));
const stable = frame(snapshot(5));
assert.deepEqual(stable.draws, plain.draws);
assert.deepEqual(stable.writes, []);

// The same edits must produce the same KGPU frames from full snapshots
// and from transform-only KSCN records. Ranges use [firstRow, rowCount].
const paints = "A".repeat(27) + "B" + "A".repeat(36);
const edits = [
  [[63], []], // Resend an unchanged transform.
  [[27], [[27,1]]],
  [[61,62,63], [[61,3]]],
  // One clean row stays inside a write. Two clean rows split the writes.
  [[1,2,3,5,8,9,13,15,63], [[1,5],[8,2],[13,3],[63,1]]],
  // Retain the three largest gaps, keeping earlier ones on ties.
  [[0,3,6,9,12,62], [[0,1],[3,1],[6,7],[62,1]]],
  [Array.from({length:64}, (_,i) => i), [[0,64]]],
];
function invalidDeltas(full) {
  const valid = delta(full, [2,63]);
  reject(delta(full, []));
  reject(delta(full, [2,2]));
  reject(delta(full, [63,2]));
  reject(valid.subarray(0,valid.length-1));
  const corrupt = Buffer.from(valid);
  corrupt[44] ^= 1;
  reject(corrupt);
  for (const [offset,value] of [
    [8,1], [16,2], [20,63], [28,1], // Stale, new epoch, wrong size or count.
    [48,0], [116,65], [116+4,0x3f000000], [116+56,0x7f800000], // ID, scale or Y.
  ]) {
    const malformed = Buffer.from(valid);
    malformed.writeUInt32LE(value,offset);
    malformed.writeUInt32LE(checksum(malformed,44),44);
    reject(malformed);
  }
}
function playEdits(reference) {
  reset();
  const full = packet(1, paints, 1/32);
  reject(delta(full, [0])); // No baseline.
  const baseline = frame(full);
  const rows = baseline.rows.map(row => [...row]);
  const results = [];
  for (const [step,[indices,ranges]] of edits.entries()) {
    full.writeBigUInt64LE(BigInt(step+2), 8);
    for (const i of indices) {
      rows[i][1] = step/32;
      full.writeFloatLE(rows[i][1], 180+68*i+56);
    }
    full.writeUInt32LE(checksum(full,44),44);
    if (step === 0) invalidDeltas(full);
    const payload = reference ? delta(full, indices) : full;
    // Rejection after writing some command data must also roll back the
    // pose cache. Retry the identical packet at exactly the required size.
    const limit = reference?.[step].size;
    if (reference) reject(payload, limit-1);
    const next = frame(payload, limit);
    assert.deepEqual(next.writes, ranges.map(([i,n]) => [16*i,16*n]));
    assert.deepEqual(next.rows, rows);
    assert.deepEqual(next.draws, baseline.draws);
    assert.deepEqual(next.bound, baseline.bound);
    assert.deepEqual(next.created, []);
    assert.deepEqual(next.updated, []);
    if (reference) assert.deepEqual(next.wire, reference[step].wire);
    results.push(next);
    reject(payload); // Stale even when all changes have already landed.
  }
  full.writeBigUInt64LE(BigInt(edits.length+2),8);
  full.writeUInt32LE(checksum(full,44),44);
  const fallback = frame(full);
  assert.deepEqual(fallback.rows, rows);
  assert.deepEqual(fallback.writes, []);
  full.writeBigUInt64LE(BigInt(edits.length+3),8);
  full.writeUInt32LE(2,16);
  full.writeUInt32LE(checksum(full,44),44);
  assert.deepEqual(frame(full).writes, [[0,1024]]); // New epoch, same rows.
  return results;
}
const fullEdits = playEdits();
playEdits(fullEdits);

function invalidMixed(full) {
  const valid = delta(full,[1,4],[0,7],true);
  const last = valid.length - 32;
  reject(delta(full,[],[1,1]));
  reject(delta(full,[0],[7,1],true));
  reject(valid.subarray(0,valid.length-1));
  const corrupt = Buffer.from(valid);
  corrupt[last+4] ^= 1;
  reject(corrupt);
  const overflow = delta(full,[],[],true);
  overflow.writeFloatLE(2**120,48);
  overflow.writeFloatLE(2**120,112);
  overflow.writeUInt32LE(checksum(overflow,44),44);
  reject(overflow); // Both matrices are finite, but their product overflows.
  for (const [offset,value] of [
    [8,1], [16,2], [20,9], [24,2], [32,1], [36,1], // Header.
    [48,0x7fc00000], [112,0x7f800000], [176,2], // Camera.
    [180+68+4,0], // Invalid scale in the second transform.
    [last,0], [last,9], [last+16,0xff800000], // Material ID and alpha.
    [last+20,0x3f000000], [last+24,0x3f000000], [last+28,1], // Unsupported fields.
  ]) {
    const malformed = Buffer.from(valid);
    malformed.writeUInt32LE(value,offset);
    malformed.writeUInt32LE(checksum(malformed,44),44);
    reject(malformed);
  }
}

// Each edit sequence starts from the same plain snapshot. First replay
// complete snapshots as the reference, then send only the edited records.
// Slot 3 differs from slot 0 only in alpha.
function playMixed(reference) {
  reset();
  const full = packet(1,"AABBAACC");
  const colors = [0,1,2,3].map(i => [(65+i%3)/128,0,0,i===3 ? 0.5 : 1]);
  const slots = [0,0,1,1,0,0,2,2];
  const series = [
    {tints:[[2,0],[3,0]]}, // Merge three runs. Slot 1 is dormant.
    {tints:[[2,1],[3,1]]}, // Split again without an upload.
    {tints:[[2,0],[3,0]], camera:true, updated:[0,2]},
    {camera:true}, // Resending the same camera costs no writes.
    {tints:[[2,1],[3,1]], updated:[1]}, // Refresh only the dormant tint.
    {tx:[0,7], tints:[[0,3]], created:[3], updated:[3]},
    {camera:false, updated:[3,0,1,2]},
    {tx:[1,3], tints:[[2,3],[7,0]], camera:true, updated:[3,0,1,2]},
    {tints:[[2,3],[7,0]], camera:true}, // Unchanged material records.
    {tx:[4], camera:false, updated:[3,0,1,2]},
  ];
  reject(delta(full,[],[0]));
  reject(delta(full,[],[],true));
  const rows = frame(full).rows;
  const results = [];
  let shifted = false;
  for (const [step,{tx=[],tints=[],camera,created=[],updated=[]}] of series.entries()) {
    full.writeBigUInt64LE(BigInt(step+2),8);
    if (camera !== undefined) {
      shifted = camera;
      (shifted ? moved : packet)(1,"A").copy(full,48,48,180);
    }
    for (const i of tx) {
      rows[i][1] = (step+1)/32;
      full.writeFloatLE(rows[i][1],180+68*i+56);
    }
    for (const [i,slot] of tints) {
      slots[i] = slot;
      colors[slot].forEach((v,k) => full.writeFloatLE(v,180+68*slots.length+32*i+4+4*k));
    }
    full.writeUInt32LE(checksum(full,44),44);
    const payload = reference ? delta(full,tx,tints.map(([i]) => i),camera !== undefined) : full;
    if (reference) {
      if (!step) invalidMixed(full);
      reject(payload, reference[step].wire.length-1);
    }
    const next = frame(payload,reference?.[step].wire.length);
    const starts = slots.flatMap((slot,i) => slot !== slots[i-1] ? [i] : []);
    assert.deepEqual(next.draws, starts.map((i,k) => [3,(starts[k+1] ?? slots.length)-i,0,i]));
    assert.deepEqual(next.bound, starts.map(i => slots[i]));
    assert.deepEqual(next.rows, rows);
    if (!tx.length) assert.deepEqual(next.writes, []);
    assert.deepEqual(next.created, created);
    assert.deepEqual(next.updated, updated);
    assert.deepEqual(next.uniforms, updated.map(i => colors[i]));
    for (const m of next.cameras) {
      assert.deepEqual([m[0],m[5],m[12]], shifted ? [2,-1,0.5] : [1,1,0]);
    }
    if (reference) {
      assert.deepEqual(next.wire, reference[step].wire);
      assert.deepEqual(state, reference[step].state);
      reject(payload); // Stale after the successful retry.
    } else results.push({wire:next.wire,state:Buffer.from(state)});
  }
  return results;
}
const fullMixed = playMixed();
playMixed(fullMixed);
console.log("Scene3D KGPU frames verified for full and bounded snapshots, mixed KSCN edits, grids, stacks and sparse writes");
