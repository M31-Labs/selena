// Build examples/kuda/pulse.sel with 'kuda selena --web'. Place this test in
// that output directory, then pass the directory to run.mjs --mixed.
import {createSelena} from "./selena.mjs";

export async function checkMixed(device, timings) {
  const api = await createSelena(device, {format:"rgba8unorm"});
  const make = (size, usage) => device.createBuffer({size, usage:usage|GPUBufferUsage.COPY_DST});
  // No COPY_SRC, staging copy, or CPU mapping of the shared storage/vertex buffer.
  const instances = make(16, GPUBufferUsage.STORAGE|GPUBufferUsage.VERTEX);
  const uniforms = make(api.defaults.length, GPUBufferUsage.UNIFORM);
  const pixels = make(64*256, GPUBufferUsage.MAP_READ);
  const color = device.createTexture({size:[64,64],format:"rgba8unorm",
    usage:GPUTextureUsage.RENDER_ATTACHMENT|GPUTextureUsage.COPY_SRC});
  const resources = {instances, uniforms};
  device.queue.writeBuffer(uniforms, 0, api.defaults);
  device.queue.writeBuffer(instances, 0, new Float32Array([0,1,0,1]));
  const pass = {colorAttachments:[{view:color.createView(),loadOp:"clear",storeOp:"store",clearValue:[0,0,0,1]}]};
  const results = [];
  try {
    const commands = api.frame({width:1,vertices:3,instances:1});
    const {record} = await api.prepare(commands,resources);
    for (const channel of [0,2,1]) {
      device.pushErrorScope("validation");
      const encoder = device.createCommandEncoder();
      record(encoder,pass);
      encoder.copyTextureToBuffer({texture:color},{buffer:pixels,bytesPerRow:256},[64,64]);
      device.queue.submit([encoder.finish()]);
      const error = await device.popErrorScope();
      if (error) throw new Error(error.message);
      await pixels.mapAsync(GPUMapMode.READ);
      const bytes = new Uint8Array(pixels.getMappedRange());
      let count=0;
      for (let i=0;i<bytes.length;i+=4) {
        if (bytes[i+channel]===255) count++;
        if (bytes[i+3]!==255 || bytes[i+(channel+1)%3] || bytes[i+(channel+2)%3]) {
          throw new Error("unexpected color at pixel "+i/4);
        }
      }
      pixels.unmap();
      if (count!==2016 && count!==2080) throw new Error("unexpected triangle coverage: "+count);
      results.push({channel:["red","green","blue"][channel],pixels:count});
    }
    if (timings) await benchmarkRecording(device, api, resources, record, pass, timings);
  } finally {
    for (const item of [instances,uniforms,pixels,color]) item.destroy();
  }
  return results;
}

// Measure host wall time through submit. Dynamic recording includes its
// per-call validation promise. Prepared recording checks one whole batch.
// Both paths wait for GPU completion outside the timed interval.
async function benchmarkRecording(device, api, resources, record, pass, timings) {
  async function sample(prepared, count) {
    device.pushErrorScope("validation");
    const start = performance.now();
    for (let i = 0; i < count; i++) {
      const encoder = device.createCommandEncoder();
      if (prepared) record(encoder, pass);
      else await api.encode(encoder, api.frame(), resources, pass);
      device.queue.submit([encoder.finish()]);
    }
    const elapsed = performance.now() - start;
    const error = await device.popErrorScope();
    if (error) throw new Error(error.message);
    await device.queue.onSubmittedWorkDone();
    return Math.round(elapsed * 10000 / count) / 10;
  }
  await sample(false, 48);
  await sample(true, 48);
  timings.framesPerSample = 128;
  timings.dynamicUs = [];
  timings.preparedUs = [];
  for (let i = 0; i < 6; i++) {
    for (const prepared of [i % 2 === 1, i % 2 === 0]) {
      const times = prepared ? timings.preparedUs : timings.dynamicUs;
      times.push(await sample(prepared, timings.framesPerSample));
    }
  }
}
