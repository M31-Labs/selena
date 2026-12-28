import {decodeCommands} from "../pulse/selena.mjs";
import {createDevicePipeline} from "../pulse/device.mjs";

// A Kuda wasm32 slice packs the length above the pointer.
function slice(ptr, length) {
  return (BigInt(length) << 32n) | BigInt(ptr);
}

export async function loadApp(wasm) {
  const {instance} = await WebAssembly.instantiate(wasm, {});
  const {memory, plan, defaults, capacity, frame} = instance.exports;
  const data = plan();
  const json = new Uint8Array(memory.buffer, Number(data & 0xffffffffn), Number(data >> 32n));
  const shader = JSON.parse(new TextDecoder().decode(json));
  const size = shader.layout.uniformBlock.size;
  const bytes = capacity();
  const ptr = memory.grow(Math.ceil((size + bytes) / 65536)) * 65536;
  if (!defaults(slice(ptr, size))) throw new Error("uniform packing failed");
  if (frame(slice(ptr + size, bytes)) !== bytes) throw new Error("frame encoding failed");
  return {
    plan: shader,
    defaults: new Uint8Array(memory.buffer, ptr, size),
    commands: decodeCommands(new Uint8Array(memory.buffer, ptr + size, bytes)),
  };
}

// Both the simulation and the vertex stage use the same instance buffer.
// Each record() call advances the simulation twice and draws once.
export async function createPulse(device, format, wasm) {
  const app = await loadApp(wasm);
  const pipeline = await createDevicePipeline(device, app.plan, {format});
  const instances = device.createBuffer({
    size: 16, usage: GPUBufferUsage.COPY_DST | GPUBufferUsage.STORAGE | GPUBufferUsage.VERTEX,
  });
  const uniforms = device.createBuffer({
    size: app.defaults.length, usage: GPUBufferUsage.COPY_DST | GPUBufferUsage.UNIFORM,
  });
  function destroy() { instances.destroy(); uniforms.destroy(); }
  try {
    device.queue.writeBuffer(instances, 0, new Float32Array([0, 1, 0, 1]));
    device.queue.writeBuffer(uniforms, 0, app.defaults);
    const {record} = await pipeline.prepare(app.commands, {instances, uniforms});
    return {record, destroy};
  } catch (error) {
    destroy();
    throw error;
  }
}
