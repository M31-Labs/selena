// Use the gpucheck --mixed fixture interface with the stock Kuda scene loader.
import {createScene} from "./capacity.js";

export async function checkMixed(device) {
  const {instance:{exports:producer}} = await WebAssembly.instantiate(
    await (await fetch("./producer.wasm")).arrayBuffer(),{});
  const base = producer.memory.grow(2)*65536;
  const slice = BigInt(base) | 131072n<<32n;
  const target = device.createTexture({size:[64,64], format:"bgra8unorm",
    usage:GPUTextureUsage.COPY_SRC | GPUTextureUsage.RENDER_ATTACHMENT});
  const read = device.createBuffer({size:16384,usage:GPUBufferUsage.COPY_DST|GPUBufferUsage.MAP_READ});
  const scene = await createScene({gpuDevice:device,gpuContext:{getCurrentTexture:()=>target}});
  const counts = [];
  try {
    for (const expected of [256,255]) {
      const n = expected===256 ? producer.snapshot(slice,256,true) : producer.hide_last(slice,256);
      await scene.frame(new Uint8Array(producer.memory.buffer,base,n));
      const encoder = device.createCommandEncoder();
      encoder.copyTextureToBuffer({texture:target},{buffer:read,bytesPerRow:256},[64,64]);
      device.queue.submit([encoder.finish()]);
      await read.mapAsync(GPUMapMode.READ);
      const pixels = new Uint32Array(read.getMappedRange());
      let count = 0;
      for (let i=0;i<256;i++) {
        const corner = (63-4*Math.floor(i/16))*64 + 4*(i%16);
        const lit = (pixels[corner]&0xffffff)!==0;
        if (lit!==(i<expected)) throw new Error("Incorrect visibility for mesh "+(i+1));
        if (lit) count++;
      }
      read.unmap();
      counts.push(count);
    }
    return {meshObjects:counts};
  } finally { scene.close(); read.destroy(); target.destroy(); }
}
