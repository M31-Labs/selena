import {decodeCommands} from "../cull/selena.mjs";
import {createDevicePipeline} from "../cull/device.mjs";

// Kuda owns the scene, planes and command stream. Only GPU setup, recording
// and presentation need a browser. The smaller fixture checks all six planes.
export async function createCulling(device, format, wasm, fixture = false) {
  const {instance} = await WebAssembly.instantiate(wasm, {});
  const kuda = instance.exports;
  const plan = kuda.plan();
  const bytes = new Uint8Array(kuda.memory.buffer, Number(plan & 0xffffffffn), Number(plan >> 32n));
  const shader = JSON.parse(new TextDecoder().decode(bytes));
  const pipeline = await createDevicePipeline(device, shader, {format});
  const count = fixture ? 8 : 1024;
  const base = kuda.memory.grow(1)*65536;
  const slice = size => BigInt(base) | (BigInt(size) << 32n);
  const data = size => new Uint8Array(kuda.memory.buffer, base, size);
  const size = kuda.capacity();
  if (kuda.frame(slice(size), count) !== size) throw new Error("Invalid Kuda frame");
  const commands = decodeCommands(data(size));
  const u = GPUBufferUsage;
  const buffers = [];
  function buffer(size, usage, fill) {
    if (fill && !fill(slice(size))) throw new Error("Kuda could not pack the GPU buffer");
    const result = device.createBuffer({size, usage:usage | (fill ? u.COPY_DST : 0)});
    buffers.push(result);
    if (fill) device.queue.writeBuffer(result, 0, data(size));
    return result;
  }
  function destroy() {
    for (const b of buffers) b.destroy();
  }
  try {
    const candidates = buffer(count*16, u.STORAGE, fixture ? kuda.candidates : kuda.grid);
    const instances = buffer(count*16, u.STORAGE | u.VERTEX | u.COPY_SRC);
    const args = buffer(kuda.argument_bytes(), u.STORAGE | u.INDIRECT | u.COPY_SRC);
    const frustum = buffer(96, u.UNIFORM | u.COPY_DST);
    const uniforms = buffer(shader.layout.uniformBlock.size, u.UNIFORM, kuda.defaults);
    const {record} = await pipeline.prepare(commands, {candidates, instances, args, frustum, uniforms});
    const pack = fixture ? kuda.frustum : kuda.window;
    function setView(value) {
      if (!Number.isInteger(value) || value < 0 || value > 32 || !pack(slice(96),value)) {
        throw new RangeError("Invalid culling view");
      }
      device.queue.writeBuffer(frustum, 0, data(96));
    }
    let layout = "grid";
    function setLayout(next) {
      if (fixture || !["grid","orange","teal"].includes(next)) throw new RangeError("Invalid culling layout");
      if (next === layout) return;
      const rows = slice(count*16);
      const ok = next === "grid" ? kuda.grid(rows) : kuda.layers(rows,next === "teal");
      if (!ok) throw new Error("Kuda could not pack the candidate layers");
      device.queue.writeBuffer(candidates,0,data(count*16));
      layout = next;
    }
    return {setView, setLayout, record, args, instances, destroy};
  } catch (error) {
    destroy();
    throw error;
  }
}
