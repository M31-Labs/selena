// WebGPU bridge for the Kuda module compiled from this bundle.
import {createDevicePipeline, renderDescriptor} from "./device.mjs";
export {requiredFeatures, requiredLimits} from "./device.mjs";

function uint(n, name) {
  if (!Number.isInteger(n) || n < 0 || n > 0xffffffff) throw new RangeError("invalid " + name);
  return n;
}

// Kuda wasm32 represents a slice as (length << 32) | pointer.
function slice(ptr, len) { return (BigInt(len) << 32n) | BigInt(ptr); }

export function decodeCommands(bytes) {
  if (!(bytes instanceof Uint8Array) || bytes.length % 20) throw new Error("malformed Selena commands");
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const commands = [];
  for (let i = 0; i < bytes.length; i += 20) {
    const op = view.getUint32(i, true), kernel = view.getUint32(i + 4, true);
    const x = view.getUint32(i + 8, true), y = view.getUint32(i + 12, true), z = view.getUint32(i + 16, true);
    switch (op) {
      case 1: commands.push({kernel, x, y, z}); break;
      case 2: commands.push({draw:true, vertices:x, instances:y}); break;
      case 3: commands.push({draw:true, index:"indices", vertices:x, instances:y}); break;
      case 4: commands.push({kernel, indirect:"args", offset:x}); break;
      case 5: commands.push({draw:true, indirect:"args", offset:x}); break;
      case 6: commands.push({draw:true, index:"indices", indirect:"args", offset:x}); break;
      default: throw new Error("unknown Selena command " + op);
    }
  }
  return commands;
}

// Supply compiled bytes to run offline. Reading the plan and uniform defaults
// works on hosts without WebGPU, including server-side validation tools.
export async function loadSelena(wasm) {
  if (!wasm) {
    const response = await fetch(new URL("./selena.wasm", import.meta.url));
    if (!response.ok) throw new Error("selena.wasm: HTTP " + response.status);
    wasm = await response.arrayBuffer();
  }
  const loaded = await WebAssembly.instantiate(wasm, {});
  const api = (loaded.instance ?? loaded).exports;
  const {memory} = api;
  const value = api.selena_plan();
  const ptr = Number(value & 0xffffffffn), len = Number(BigInt.asUintN(64, value) >> 32n);
  const plan = JSON.parse(new TextDecoder("utf-8", {fatal:true}).decode(new Uint8Array(memory.buffer, ptr, len)));
  if (plan.schema !== "selena.kuda.v1") throw new Error("unknown Selena plan version");
  const capacity = 20 * ((plan.compute?.kernels.length ?? 0) + Number(!!plan.render));
  const size = plan.layout?.uniformBlock.size ?? 0;
  const base = memory.grow(Math.ceil(Math.max(capacity, size) / 65536)) * 65536;
  const defaults = new Uint8Array(size);
  if (size) {
    if (!api.selena_defaults(slice(base, size))) throw new Error("invalid uniform defaults");
    defaults.set(new Uint8Array(memory.buffer, base, size));
  }
  function frame({width = 1, height = 1, layers = 1, vertices = 3, instances = 1} = {}) {
    const n = Number(api.selena_frame(slice(base, capacity), uint(width,"width"), uint(height,"height"),
      uint(layers,"layers"), uint(vertices,"vertices"), uint(instances,"instances")));
    if (n !== capacity) throw new RangeError("frame exceeds device dispatch limits");
    return decodeCommands(new Uint8Array(memory.buffer, base, n));
  }
  return {plan, defaults, frame};
}

// KGPU v2 users can register this callback in cfg.gpuPipelines[id].
export function kgpuPipeline(plan, options = {}) {
  if (!plan.render) throw new Error("render stage required");
  return (device, module, format) => renderDescriptor(device, plan.render, module, {...options, format});
}

export async function createSelena(device, {wasm, ...options} = {}) {
  const host = await loadSelena(wasm);
  const gpu = await createDevicePipeline(device, host.plan, options);
  return {...host, encode:gpu.encode, prepare:gpu.prepare};
}
