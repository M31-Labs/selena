// Run via gpucheck/run.mjs --mixed with the Tideglass browser package.
import {createTideglass} from "./app.mjs";

export async function checkMixed(device) {
  const size = 256, format = "rgba8unorm";
  const model = await createTideglass(device, format, size);
  const target = device.createTexture({size:[size,size],format,
    usage:GPUTextureUsage.COPY_SRC | GPUTextureUsage.RENDER_ATTACHMENT});
  const read = device.createBuffer({size:size*size*4,usage:GPUBufferUsage.COPY_DST|GPUBufferUsage.MAP_READ});
  const images = [];
  try {
    for (let tick = 0; tick < 33; ++tick) {
      model.draw(target.createView(), tick === 1 ? 0.25 : -1, 0.5);
      if (tick !== 0 && tick !== 32) continue;
      const encoder = device.createCommandEncoder();
      encoder.copyTextureToBuffer({texture:target},{buffer:read,bytesPerRow:size*4},[size,size]);
      device.queue.submit([encoder.finish()]);
      await read.mapAsync(GPUMapMode.READ);
      images.push(new Uint8Array(read.getMappedRange()).slice());
      read.unmap();
    }
    let changed = 0, pointer = 0, outside = 0, teal = 0, brass = 0;
    const [a,b] = images;
    for (let i = 0; i < a.length; i += 4) {
      const x = i / 4 % size, y = Math.floor(i / 4 / size);
      if (b[i+3] !== 255) throw new Error("missing post pass coverage");
      if (b[i+1] > b[i]+40) teal++;
      if (b[i] > b[i+2]+60) brass++;
      if (Math.abs(a[i+1] - b[i+1]) > 4) {
        changed++;
        if (Math.hypot(x-64,y-128) < 36) pointer++;
        if (y < 30 || y > 225) outside++;
      }
    }
    const counts = {changed,pointer,outside,teal,brass};
    if (teal < 10000 || brass < 1000 || pointer < 200 || changed < 600 || outside !== 0)
      throw new Error("unexpected Tideglass readback " + JSON.stringify(counts));
    return counts;
  } finally { model.close(); read.destroy(); target.destroy(); }
}
