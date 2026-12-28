import {createGPUPlayer} from "./kgpu.mjs";
import {createPointerStream} from "./device.mjs";

export function createTideglass(device,format,size) {
  return createPointerStream(createGPUPlayer,device,format,size,new URL("./producer.wasm",import.meta.url));
}

export async function preview(canvas, button, report) {
  const adapter = await navigator.gpu?.requestAdapter();
  if (!adapter) throw new Error("This preview needs a browser with WebGPU enabled.");
  const device = await adapter.requestDevice();
  const context = canvas.getContext("webgpu");
  const format = navigator.gpu.getPreferredCanvasFormat();
  context.configure({device,format});
  const model = await createTideglass(device,format,canvas.width);
  let handle, pointer;
  const pause = () => {
    cancelAnimationFrame(handle);
    handle = undefined;
    button.textContent = "Resume";
  };
  function draw() {
    model.draw(context.getCurrentTexture().createView(), ...pointer ?? []);
    pointer = undefined;
  }
  function play() {
    try {
      draw();
      handle = requestAnimationFrame(play);
    } catch (e) { pause(); report(e); }
  }
  canvas.onpointerdown = canvas.onpointermove = e => {
    if (e.type === "pointermove" && !e.buttons) return;
    const r = canvas.getBoundingClientRect();
    const unit = v => Math.max(0,Math.min(1,v));
    pointer = [unit((e.clientX-r.left)/r.width),unit((e.clientY-r.top)/r.height)];
    if (handle === undefined) draw();
  };
  button.onclick = () => {
    if (handle !== undefined) return pause();
    button.textContent = "Pause";
    play();
  };
  button.disabled = false;
  device.lost.then(info => {
    pause();
    if (info.reason !== "destroyed") report(new Error("WebGPU device lost. Reload the page to reconnect."));
  });
  window.addEventListener("pagehide", e => {
    if (!e.persisted) { pause(); model.close(); device.destroy(); }
  }, {once:true});
  if (matchMedia("(prefers-reduced-motion: reduce)").matches) { pause(); draw(); }
  else play();
}
