// Check the pointer transport against the generated Kuda Wasm producer.
// The GPU player only captures the bytes Kuda would send to the device.
import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import {resolve} from "node:path";
import {pathToFileURL} from "node:url";

const web = pathToFileURL(resolve(process.argv[2]) + "/");
const {createPointerStream, createStream} = await import(new URL("device.mjs", web));
const {decodeKGPU} = await import(new URL("kgpu.mjs", web));
const wasm = await readFile(new URL("producer.wasm", web));
const url = "data:application/wasm;base64," + wasm.toString("base64");

let reference;
for (const hz of [30, 60, 144]) {
  let serial = 0, phase, matrix, clock;
  const player = () => ({
    replay(bytes) {
      const {records} = decodeKGPU(bytes);
      if (!serial) clock = records.find(r => r.op === 16 && r.w[1] === 16 && r.w[2] === 136).w[0];
      const uploads = records.filter(r => r.op === 48);
      const data = uploads.find(r => r.w[0] === clock).data;
      const words = new DataView(data.buffer, data.byteOffset, data.length);
      assert.equal(words.getUint32(0, true), serial++);
      const timing = words.getUint32(4, true);
      assert.equal(timing >>> 31, 1);
      phase = (timing >>> 20) & 511;
      if (serial > 1) matrix = uploads.find(r => r.data.length === 64).data.slice();
      return bytes.length;
    },
    close() {},
  });
  const scene = await createPointerStream(player, {}, "bgra8unorm", 256, url, true);
  const draw = elapsed => scene.draw({}, -1, -1, elapsed);
  try {
    draw(0);
    assert.equal(phase, 0);
    let previous = 0;
    for (let i = 1; i <= hz; i++) {
      const now = Math.round(i * 1e6 / hz);
      draw(now - previous);
      previous = now;
    }
    assert.equal(phase, 60);
    reference ??= matrix;
    assert.deepEqual(matrix, reference);
    draw(0);
    assert.equal(phase, 60);
    assert.deepEqual(matrix, reference);
    for (const invalid of [-1, 0.5, 2 ** 32, NaN]) {
      assert.throws(() => draw(invalid), /Invalid elapsed microseconds/);
    }
    draw(500000);
    assert.equal(phase, 64);
    assert.notDeepEqual(matrix, reference);
  } finally {
    scene.close();
  }
}
console.log("Kuda Wasm camera and simulation phase agree at 30, 60 and 144 Hz");

// A paused simulation must still process geometry requests and use
// render serials to discard late GPU replies. Exercise the highest ID.
let frame;
const stream = await createStream(() => ({
  replay(bytes) {
    const uploads = decodeKGPU(bytes).records.filter(r => r.op === 48);
    const data = uploads.find(r => r.data.length === 16 && r.w[1] === 0).data;
    frame = new DataView(data.buffer, data.byteOffset, data.length);
    return bytes.length;
  },
  close() {},
}), {}, "bgra8unorm", wasm);
const packet = new Uint8Array(16);
new DataView(packet.buffer).setUint32(0, 256, true);
function reply(serial, live, demand, ahead, queue) {
  const data = new DataView(new ArrayBuffer(64));
  for (const [word, value] of [[0,live], [3,demand], [6,ahead], [14,serial], [15,queue]]) {
    data.setUint32(word * 4, value, true);
  }
  stream.feedback(new Uint8Array(data.buffer));
}
try {
  stream.draw({}, packet);
  stream.draw({}, packet);
  const path = 0x80008000;
  assert.throws(() => reply(3, 0, path, 0, 16), /rejected GPU feedback/);
  assert.throws(() => reply(2, 0, path, 0, 32), /rejected GPU feedback/);
  assert.throws(() => reply(2, 0x80000000, 0, 0, 0), /rejected GPU feedback/);
  assert.throws(() => reply(2, 0, path, 1, 1 | (16 << 6)), /rejected GPU feedback/);
  reply(2, 0x8000, path, 1, 32 | (1 << 6));
  reply(1, 0, 0, 0, 0);
  stream.draw({}, packet);
  assert.equal(frame.getUint32(8, true) >>> 12, 2);
  // Pending IDs are packed in ascending order, independent of priority.
  assert.equal(frame.getUint32(8, true) & 4095, 1 | (32 << 6));
  stream.draw({}, packet);
  assert.equal(frame.getUint32(4, true) & 255, 32);
  assert.equal((frame.getUint32(4, true) >>> 20) & 511, 0);
  reply(4, path, path, 0, 0);
  assert.equal(await stream.redraw(0), true);
  assert.equal(await stream.redraw(15), true); // The last page still needs to fade in.
  for (let serial = 5; serial <= 19; serial++) {
    stream.draw({}, packet);
    reply(serial, path, path, 0, 0);
    assert.equal((frame.getUint32(4, true) >>> 20) & 511, 0);
  }
  assert.equal(await stream.redraw(18), false);
  stream.draw({}, packet);
  assert.equal(await stream.redraw(19), true); // No reply yet.
  assert.equal(await stream.redraw(48), false);
} finally {
  stream.destroy();
}
console.log("Paused Kuda producer verified parent order, stale replies, page 32 and bounded redraws");
