// Run with gpucheck/run.mjs --mixed and the Opal browser assets.
import {createOpal} from "./app.mjs";

export async function checkMixed(device) {
  const size = 256, format = "rgba8unorm";
  const model = await createOpal(device, format, size);
  const target = device.createTexture({size:[size,size],format,
    usage:GPUTextureUsage.COPY_SRC | GPUTextureUsage.RENDER_ATTACHMENT});
  const readback = device.createBuffer({size:size*size*4,usage:GPUBufferUsage.COPY_DST|GPUBufferUsage.MAP_READ});
  const images = [];
  try {
    for (const tick of [0,60,120]) {
      model.draw(target.createView(), tick);
      const encoder = device.createCommandEncoder();
      encoder.copyTextureToBuffer({texture:target},{buffer:readback,bytesPerRow:size*4},[size,size]);
      device.queue.submit([encoder.finish()]);
      await readback.mapAsync(GPUMapMode.READ);
      images.push(new Uint32Array(readback.getMappedRange()).slice());
      readback.unmap();
    }
    let changed = 0, covered = 0;
    const [left,right,repeat] = images;
    for (let i = 0; i < left.length; ++i) {
      if (left[i] !== repeat[i]) throw new Error("light cycle did not repeat");
      if ((left[i] >>> 24) !== (right[i] >>> 24)) throw new Error("light changed coverage");
      if (left[i] >>> 24) covered++;
      if (left[i] !== right[i]) changed++;
    }
    if (covered < 37000 || covered > 39000 || changed < covered/2 || model.triangles !== 3968)
      throw new Error("unexpected mesh or lighting: " + JSON.stringify({covered,changed}));
    return {triangles:model.triangles,covered,changed};
  } finally { model.close(); target.destroy(); readback.destroy(); }
}
