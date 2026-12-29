import {createGPUPlayer} from "./kgpu.mjs";
import {createPointerStream, previewPointerScene} from "./device.mjs";

export function createInspection(device, format, size) {
  return createPointerStream(createGPUPlayer, device, format, size, new URL("./producer.wasm", import.meta.url), true);
}

export function preview(canvas, pause, orbit, report) {
  return previewPointerScene(createInspection, canvas, pause, orbit, report);
}
