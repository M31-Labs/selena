import {decodeCommands} from "../pulse/selena.mjs";
import {createGPUPlayer} from "../pulse/kgpu.mjs";
import {createStream} from "../pulse/device.mjs";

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

// Keep loadApp for native-command inspection. KGPU owns browser playback.
export function createPulse(device, format, wasm) {
  return createStream(createGPUPlayer, device, format, wasm);
}
