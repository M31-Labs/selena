// WebGPU host. The Kuda producer owns geometry, all material values and the draw.
import {createSelena, decodeCommands} from "./selena.mjs";

export async function createOpal(device, format, size) {
  const shader = await createSelena(device, {format});
  const response = await fetch(new URL("./producer.wasm", import.meta.url));
  if (!response.ok) throw new Error("Failed to load the Kuda mesh");
  const {instance: {exports: api}} = await WebAssembly.instantiate(await response.arrayBuffer(), {});
  const nv = api.vertex_count(), ni = api.index_count();
  const stride = shader.plan.render.buffers[0].arrayStride;
  const fields = shader.plan.layout.uniformBlock.fields;
  const key = fields.find(f => f.name === "key");
  if (stride !== 32 || key?.offset !== 128 || key.size !== 16 || shader.defaults.length !== 144)
    throw new Error("Opal shader layout differs from the mesh producer");
  const iv = nv * stride, iu = iv + ni * 4, ic = iu + shader.defaults.length;
  const base = api.memory.grow(Math.ceil((ic + 20) / 65536)) * 65536;
  const data = new Uint8Array(api.memory.buffer, base, ic + 20);
  const slice = (offset, count) => BigInt(base + offset) | BigInt(count) << 32n;
  const frame = slice(iu, (ic - iu) / 4);
  if (!api.mesh(slice(0, iv / 4), slice(iv, ni)) || !api.uniforms(frame, 0)
      || api.commands(slice(ic, 20)) !== 20) throw new Error("Invalid Opal producer output");
  const commands = decodeCommands(data.subarray(ic));
  const upload = (offset, size, usage) => {
    const buffer = device.createBuffer({size, usage: usage | GPUBufferUsage.COPY_DST});
    device.queue.writeBuffer(buffer, 0, data, offset, size);
    return buffer;
  };
  const vertices = upload(0, iv, GPUBufferUsage.VERTEX);
  const indices = upload(iv, ni * 4, GPUBufferUsage.INDEX);
  const uniforms = upload(iu, ic - iu, GPUBufferUsage.UNIFORM);
  const depth = device.createTexture({size:[size, size], format:"depth24plus", usage:GPUTextureUsage.RENDER_ATTACHMENT});
  const depthStencilAttachment = {view: depth.createView(), depthClearValue:1, depthLoadOp:"clear", depthStoreOp:"discard"};
  const close = () => { for (const item of [vertices, indices, uniforms, depth]) item.destroy(); };
  try {
    const {record} = await shader.prepare(commands, {vertices, indices, uniforms});
    return {close, triangles: ni/3, draw(view, tick) {
      if (!api.uniforms(frame, tick)) throw new Error("Invalid Opal frame");
      device.queue.writeBuffer(uniforms, key.offset, data, iu + key.offset, key.size);
      const encoder = device.createCommandEncoder();
      record(encoder, {colorAttachments:[{view, loadOp:"clear", storeOp:"store", clearValue:[0,0,0,0]}], depthStencilAttachment});
      device.queue.submit([encoder.finish()]);
    }};
  } catch (error) { close(); throw error; }
}

export async function preview(canvas, slider, button) {
  const adapter = await navigator.gpu?.requestAdapter();
  if (!adapter) throw new Error("Open this page in a browser with WebGPU enabled.");
  const device = await adapter.requestDevice();
  const context = canvas.getContext("webgpu");
  const format = navigator.gpu.getPreferredCanvasFormat();
  context.configure({device, format, alphaMode:"premultiplied"});
  const model = await createOpal(device, format, canvas.width);
  const render = () => model.draw(context.getCurrentTexture().createView(), slider.valueAsNumber);
  let handle, start;
  function play(time) {
    start ??= time - slider.valueAsNumber * 80;
    slider.value = Math.floor((time - start) / 80) % 120;
    render();
    handle = requestAnimationFrame(play);
  }
  function pause() {
    cancelAnimationFrame(handle);
    handle = start = undefined;
    button.textContent = "Play";
  }
  slider.oninput = () => { pause(); render(); };
  button.onclick = () => {
    if (handle !== undefined) return pause();
    button.textContent = "Pause";
    handle = requestAnimationFrame(play);
  };
  render();
  button.disabled = slider.disabled = false;
  window.addEventListener("pagehide", event => {
    if (!event.persisted) { pause(); model.close(); device.destroy(); }
  }, {once:true});
}
