import {createGPUPlayer} from "./kgpu.mjs";
import {createPointerStream} from "./device.mjs";

export function createLantern(device,format,size) {
  return createPointerStream(createGPUPlayer,device,format,size,new URL("./producer.wasm",import.meta.url));
}

export async function preview(canvas, pause, orbit, report) {
  const adapter = await navigator.gpu?.requestAdapter();
  if (!adapter) throw new Error("Lantern needs a browser with WebGPU enabled.");
  const device = await adapter.requestDevice();
  const context = canvas.getContext("webgpu");
  const format = navigator.gpu.getPreferredCanvasFormat();
  context.configure({device,format});
  const model = await createLantern(device,format,canvas.width);
  let position, request, stopped = matchMedia("(prefers-reduced-motion: reduce)").matches;
  function stop(error) {
    cancelAnimationFrame(request);
    pause.disabled = orbit.disabled = true;
    canvas.onpointerdown = canvas.onpointermove = canvas.onkeydown = null;
    report(error);
  }
  function update() {
    cancelAnimationFrame(request);
    pause.textContent = stopped ? "Play" : "Pause";
    orbit.disabled = !position;
    draw();
  }
  function draw() {
    try {
      model.draw(context.getCurrentTexture().createView(), ...position ?? []);
      if (!stopped) request = requestAnimationFrame(draw);
    } catch (error) { stop(error); }
  }
  const unit = n => Math.min(1, Math.max(0, n));
  function move(x,y) {
    position = [unit(x),unit(y)];
    orbit.disabled = false;
    if (stopped) draw();
  }
  canvas.onpointerdown = e => {
    canvas.setPointerCapture(e.pointerId);
    canvas.onpointermove(e);
  };
  canvas.onpointermove = e => {
    if (!canvas.hasPointerCapture(e.pointerId)) return;
    const r = canvas.getBoundingClientRect();
    move((e.clientX-r.left)/r.width,(e.clientY-r.top)/r.height);
  };
  canvas.onkeydown = e => {
    const [x,y] = position ?? [0.5,0.5];
    const step = e.shiftKey ? 0.15 : 0.04;
    if (e.key === "ArrowLeft") move(x-step,y);
    else if (e.key === "ArrowRight") move(x+step,y);
    else if (e.key === "ArrowUp") move(x,y-step);
    else if (e.key === "ArrowDown") move(x,y+step);
    else if (e.key === "Escape") { position = undefined; update(); }
    else return;
    e.preventDefault();
  };
  pause.onclick = () => { stopped = !stopped; update(); };
  orbit.onclick = () => { position = undefined; update(); };
  device.lost.then(info => {
    if (info.reason !== "destroyed") stop(new Error("WebGPU device lost. Reload the page to reconnect."));
  });
  window.addEventListener("pagehide", e => {
    if (!e.persisted) { cancelAnimationFrame(request); model.close(); device.destroy(); }
  });
  pause.disabled = false;
  update();
}
