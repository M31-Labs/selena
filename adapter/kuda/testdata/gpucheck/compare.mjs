// Compare native KGPU frames byte for byte with the browser producer.
// Use the real player in Chrome. Node checks the stream without a GPU.
async function bytes(url) {
  if (url.protocol === "file:") return new Uint8Array(await (await import("node:fs/promises")).readFile(url));
  const r = await fetch(url);
  if (!r.ok) throw new Error("Could not load " + url);
  return new Uint8Array(await r.arrayBuffer());
}

async function readback(device, texture, size, reference) {
  const pitch = Math.ceil(size*4/256)*256;
  if (reference.length !== size*size*4) throw new Error("Missing Vulkan pixels");
  const buffer = device.createBuffer({size:pitch*size,usage:GPUBufferUsage.COPY_DST|GPUBufferUsage.MAP_READ});
  try {
    const encoder = device.createCommandEncoder();
    encoder.copyTextureToBuffer({texture},{buffer,bytesPerRow:pitch},[size,size]);
    device.queue.submit([encoder.finish()]);
    await buffer.mapAsync(GPUMapMode.READ);
    const data = new Uint8Array(buffer.getMappedRange());
    let max = 0, total = 0, outliers = 0;
    for (let y=0; y<size; ++y) for (let x=0; x<size*4; ++x) {
      const delta = Math.abs(data[pitch*y+x]-reference[size*4*y+x]);
      if (x%4 === 3 && delta) throw new Error("Different alpha coverage");
      max = Math.max(max,delta);
      total += delta;
      if (delta > 8) ++outliers;
    }
    // Allow half-float rounding and subpixel differences at triangle edges.
    const mean = total/(size*size*3);
    const stats = {mean,max,outliers};
    if (mean > 0.25 || outliers > size*size*3*0.001)
      throw new Error("Vulkan/WebGPU mismatch " + JSON.stringify(stats));
    return stats;
  } finally { buffer.destroy(); }
}

export async function compare(device, web, trace=web) {
  const {createStream} = await import(new URL("device.mjs",web));
  const {createGPUPlayer,decodeKGPU} = await import(new URL("kgpu.mjs",web));
  const wasm = await bytes(new URL("producer.wasm",web));
  const inputs = await bytes(new URL("inputs.bin",trace));
  const frames = await bytes(new URL("frames.bin",trace));
  if (!inputs.length || inputs.length%12) throw new Error("Invalid input trace");
  const side = new DataView(inputs.buffer).getUint32(0,true);
  const expected = await bytes(new URL("indirect.bin",trace));
  const buffers = new Map();
  let pos = 0, count = 0, draws = [], draw = 0;
  function player(config) {
    const gpu = device && createGPUPlayer(config);
    return {
      replay(packet) {
        const bad = packet.findIndex((b,i)=>b!==frames[pos+i]);
        if (bad >= 0) throw new Error("Native KGPU mismatch at frame "+count+", byte "+bad);
        draws = decodeKGPU(packet).records.filter(r=>r.op===43 || r.op===44);
        pos += packet.length;
        ++count;
        return gpu ? gpu.replay(packet) : packet.length;
      },
      close() { gpu?.close(); },
    };
  }
  const format = "rgba8unorm";
  const stream = await createStream(player,device,format,wasm,(id,b)=>buffers.set(id,b));
  let indirect, target;
  const samples = [];
  try {
    const records = stream.feedback && await bytes(new URL("feedback.bin",trace));
    if (records && records.length !== inputs.length/12*64) throw new Error("Invalid feedback trace");
    const reference = records ? await bytes(new URL("arguments.bin",trace)) : expected;
    const stride = records ? 20 : 4;
    if (expected.length%4 || reference.length !== expected.length/4*stride)
      throw new Error("Invalid indirect argument trace");
    if (reference.length) indirect = device?.createBuffer({size:reference.length,
      usage:GPUBufferUsage.MAP_READ|GPUBufferUsage.COPY_DST});
    target = device?.createTexture({size:[side,side],format,
      usage:GPUTextureUsage.COPY_SRC|GPUTextureUsage.RENDER_ATTACHMENT});
    for (let i=0; i<inputs.length; i+=12) {
      stream.draw(target?.createView() ?? {},inputs.subarray(i,i+12));
      if (records) {
        // In a browser wait only in this deterministic test. The preview
        // consumes completed samples asynchronously. Node reuses Vulkan's.
        const event = records.subarray((count-1)*64,count*64);
        if (device) {
          const actual = await stream.readFeedback();
          if (!actual || actual.some((b,j)=>b!==event[j]))
            throw new Error("GPU feedback mismatch at frame "+count);
        } else stream.feedback(event);
      }
      // Sample before the next frame's dispatch. For feedback graphs
      // check the complete argument range and the separate count trace.
      if (draws.length) {
        const copy = device?.createCommandEncoder();
        for (const {op,w:[handle,at]} of draws) {
          const offset = draw*stride;
          if (offset+stride>reference.length) throw new Error("Missing native indirect count");
          if (records) {
            // Plain draws use four words. The fifth stays zero in the
            // fresh WebGPU buffer and must be zero in the native capture.
            for (let j=0; j<4; ++j) {
              if (reference[offset+4+j]!==expected[draw*4+j])
                throw new Error("Native indirect count mismatch for draw "+draw);
              if (op===43 && reference[offset+16+j]) throw new Error("Invalid argument padding for draw "+draw);
            }
            copy?.copyBufferToBuffer(buffers.get(handle),at,indirect,offset,op===43 ? 16 : 20);
          } else copy?.copyBufferToBuffer(buffers.get(handle),at+4,indirect,offset,4);
          ++draw;
        }
        if (copy) device.queue.submit([copy.finish()]);
      }
      if (target && (i===0 || i+12===inputs.length)) {
        const file = i===0 ? "first.rgba" : "last.rgba";
        samples.push(await readback(device,target,side,await bytes(new URL(file,trace))));
      }
    }
    if (pos!==frames.length) throw new Error("Unconsumed native frames");
    if (draw*4!==expected.length) throw new Error("Extra native indirect counts");
    if (indirect) {
      await indirect.mapAsync(GPUMapMode.READ);
      const mismatch = new Uint8Array(indirect.getMappedRange()).findIndex((b,i)=>b!==reference[i]);
      if (mismatch>=0) {
        const field = records ? "argument word "+Math.floor(mismatch%stride/4) : "count";
        throw new Error("Indirect "+field+" mismatch for draw "+Math.floor(mismatch/stride));
      }
    }
    return {count,bytes:pos,draws:draw,samples};
  } finally { stream.destroy(); target?.destroy(); indirect?.destroy(); }
}

if (typeof process !== "undefined" && process.versions?.node) {
  if (process.argv.length!==4) throw new Error("Usage: node compare.mjs WEB-DIR NATIVE-DIR");
  const {pathToFileURL} = await import("node:url");
  const results = await compare(null,...process.argv.slice(2).map(dir => pathToFileURL(dir+"/")));
  console.log("Native and WASM commands match",results);
}
