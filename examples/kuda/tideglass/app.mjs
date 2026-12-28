// Browser bindings only. The Kuda producer supplies the brush and pass order.
// The simulation never crosses the GPU/CPU boundary.
import {createSelena} from "./selena.mjs";

async function bytes(file) {
  const response = await fetch(new URL(file, import.meta.url));
  if (!response.ok) throw new Error("Could not load " + file);
  return response.arrayBuffer();
}

export async function createTideglass(device, format, size) {
  const {instance:{exports:api}} = await WebAssembly.instantiate(await bytes("producer.wasm"), {});
  const resolution = api.resolution(), hdr = "rgba16float";
  const step = await createSelena(device);
  const water = await createSelena(device, {wasm:await bytes("water.wasm"), formats:[hdr,hdr]});
  const finish = await createSelena(device, {wasm:await bytes("finish.wasm"), format});
  const brush = step.plan.layout.uniformBlock.fields.find(f => f.name === "impulse");
  if (brush?.size !== 16 || water.plan.render.outputs?.length !== 2) throw new Error("Tideglass shader layout mismatch");
  const base = api.memory.grow(1) * 65536;
  const slice = offset => (4n << 32n) | BigInt(base + offset);
  const data = new Uint8Array(api.memory.buffer, base, 16);
  const order = new Uint8Array(api.memory.buffer, base + 16, 4);
  const allocated = [];
  function buffer(size, usage, init) {
    const b = device.createBuffer({size, usage:usage | GPUBufferUsage.COPY_DST});
    allocated.push(b);
    if (init) device.queue.writeBuffer(b, 0, init);
    return b;
  }
  const uniforms = shader => buffer(shader.defaults.length, GPUBufferUsage.UNIFORM, shader.defaults);
  function texture(width, format, usage) {
    const t = device.createTexture({size:[width,width], format, usage:usage | GPUTextureUsage.TEXTURE_BINDING});
    allocated.push(t);
    return t;
  }
  const pass = (...views) => ({colorAttachments:views.map(view =>
    ({view, loadOp:"clear", storeOp:"store", clearValue:[0,0,0,0]}))});
  const close = () => allocated.forEach(item => item.destroy());
  try {
    const cells = resolution * resolution;
    const values = uniforms(step);
    const grid = buffer(16, GPUBufferUsage.UNIFORM, Uint32Array.of(resolution,resolution,cells,0));
    const state = [0,1].map(() => buffer(16 * cells, GPUBufferUsage.STORAGE | GPUBufferUsage.COPY_SRC));
    const waves = texture(resolution, "rgba32float", GPUTextureUsage.COPY_DST);
    const attachments = [0,1].map(() => texture(size, hdr, GPUTextureUsage.RENDER_ATTACHMENT).createView());
    const sampler = device.createSampler({magFilter:"linear",minFilter:"linear"});
    const jobs = [];
    for (const i of [0,1]) {
      const resources = {uniforms:values, grid, src:state[i], dst:state[1-i]};
      const stepFrame = step.frame({width:resolution, height:resolution});
      const compute = await step.prepare(stepFrame, resources);
      jobs[i] = encoder => compute.record(encoder);
      jobs[2+i] = encoder => encoder.copyBufferToTexture(
        {buffer:resources.dst, bytesPerRow:16 * resolution}, {texture:waves}, [resolution,resolution]);
    }
    const paint = await water.prepare(water.frame(), {uniforms:uniforms(water), waves:waves.createView()});
    const develop = await finish.prepare(finish.frame(), {uniforms:uniforms(finish),
      selScene:attachments[0], sam_selScene:sampler, glow:attachments[1], sam_glow:sampler});
    const targets = pass(...attachments);
    jobs[4] = encoder => paint.record(encoder, targets);
    jobs[5] = (encoder,view) => develop.record(encoder, pass(view));
    let tick = 0;
    return {close, draw(view, x = -1, y = -1) {
      if (!api.frame(slice(0), slice(16), tick++, x, y)) throw new Error("Invalid Tideglass frame");
      device.queue.writeBuffer(values, brush.offset, data);
      const encoder = device.createCommandEncoder();
      for (const index of order) jobs[index](encoder,view);
      device.queue.submit([encoder.finish()]);
    }};
  } catch (err) { close(); throw err; }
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
    pointer = [(e.clientX-r.left)/r.width,(e.clientY-r.top)/r.height];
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
