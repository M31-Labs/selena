import {createGPUPlayer} from "./kgpu.mjs";
import {createPointerStream, previewPointerScene} from "./device.mjs";

export function createSolstice(device,format,size) {
  return createPointerStream(createGPUPlayer,device,format,size,new URL("./producer.wasm",import.meta.url));
}

export function preview(canvas,pause,orbit,report) {
  return previewPointerScene(createSolstice,canvas,pause,orbit,report);
}
