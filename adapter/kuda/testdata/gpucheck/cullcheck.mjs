import {createPulse} from "../app/app.mjs";
import {createCulling} from "./app.mjs";

// Read back only after the indirect draw. A stale count, missing barrier
// or out-of-order dispatch must fail even when every candidate is culled.
export async function checkCulling(device) {
  const wasm = await (await fetch(new URL("./app.wasm",import.meta.url))).arrayBuffer();
  const target = device.createTexture({size:[64,64],format:"rgba8unorm",
    usage:GPUTextureUsage.RENDER_ATTACHMENT | GPUTextureUsage.COPY_SRC});
  const read = device.createBuffer({size:32768+16, usage:GPUBufferUsage.MAP_READ | GPUBufferUsage.COPY_DST});
  const view = target.createView();
  const centers = [[20,32],[44,32],[4,32],[60,32],[32,4],[32,60],[32,20],[32,44]];
  const results = {fixture:[],grid:[],layers:[],pulse:[]};
  try {
    // Dispatch → draw → dispatch must keep the GPU buffer alive across frames.
    const source = await (await fetch(new URL("../app/app.wasm",import.meta.url))).arrayBuffer();
    const pulse = await createPulse(device,"rgba8unorm",source);
    try {
      for (let channel=0;channel<3;channel++) {
        pulse.draw(view);
        const copy = device.createCommandEncoder();
        copy.copyTextureToBuffer({texture:target},{buffer:read,bytesPerRow:256},[64,64]);
        device.queue.submit([copy.finish()]);
        await read.mapAsync(GPUMapMode.READ);
        const pixels = new Uint8Array(read.getMappedRange());
        let covered = 0;
        for (let p=0;p<16384;p+=4) {
          if (pixels[p+3]!==255 || pixels[p+(channel+1)%3] || pixels[p+(channel+2)%3]) throw Error("Pulse pass order");
          if (pixels[p+channel]===255) covered++;
        }
        read.unmap();
        if (covered!==2016 && covered!==2080) throw Error("Pulse triangle coverage: "+covered);
        results.pulse.push(covered);
      }
    } finally { pulse.destroy(); }
    for (const fixture of [true,false]) {
      const app = await createCulling(device, "rgba8unorm", wasm, fixture);
      try {
        const views = fixture ? [2,0,1,2] : [32,0,...Array.from({length:16},(_,i)=>2*i+2)];
        const cases = views.map(value=>[value,"grid"]);
        if (!fixture) cases.push([32,"orange"],[16,"orange"],[16,"teal"],[32,"teal"],[32,"grid"]);
        for (const [value,layout] of cases) {
          if (!fixture) app.setLayout(layout);
          const layered = layout !== "grid";
          app.setView(value);
          app.draw(view);
          const encoder = device.createCommandEncoder();
          encoder.copyBufferToBuffer(app.args,0,read,16384,16);
          encoder.copyBufferToBuffer(app.instances,0,read,16400,app.instances.size);
          encoder.copyTextureToBuffer({texture:target},{buffer:read,bytesPerRow:256},[64,64]);
          device.queue.submit([encoder.finish()]);
          await read.mapAsync(GPUMapMode.READ);
          const copy = read.getMappedRange().slice(0);
          read.unmap();
          const args = new Uint32Array(copy,16384,4);
          const pixels = new Uint8Array(copy,0,16384);
          const count = fixture ? [2,0,8][value] : value*value;
          if (args[0]!==3 || args[1]!==count || args[2] || args[3]) {
            throw new Error("bad indirect args "+args+" for view "+value);
          }
          const rows = new Float32Array(copy,16400,4*count);
          function check(x,y,visible,orange=false) {
            const offset = (y*64+x)*4;
            const expected = !visible ? [0,0,0,255] : orange ? [255,64,16,255] : [16,191,239,255];
            if (expected.some((v,i)=>Math.abs(v-pixels[offset+i])>1)) {
              throw new Error("unexpected culling pixel "+x+","+y+" for view "+value+": "+pixels.slice(offset,offset+4));
            }
          }
          if (fixture) {
            centers.forEach(([x,y],i)=>check(x,y,i<count,i===7));
            for (let i=0;i<count;i++) {
              if (rows[4*i]!==centers[i][0]/32-1 || rows[4*i+1]!==1-centers[i][1]/32) throw new Error("fixture order");
            }
            results.fixture.push(count);
          } else {
            // Check all compacted rows, including workgroup boundaries.
            const n = layered ? 16 : 32;
            let j = 0;
            for (let i=0;i<1024;i++) {
              const x = (2*(i%32)+1)/32-1, y = 1-(2*(Math.floor(i/32)%n)+1)/n;
              if (Math.abs(x)>value/32 || Math.abs(y)>value/32) continue;
              const z = !layered ? 0.5 : (i>=512)===(layout==="orange") ? 0.75 : 0.25;
              if (rows[j++]!==x || rows[j++]!==y || rows[j++]!==z || rows[j++]!==15/512) throw new Error("bad compacted row "+i);
            }
            if (j!==rows.length) throw new Error("missing visible instances");
            for (let y=0;y<64;y++) for (let x=0;x<64;x++) {
              const covered = layered ? y%4===2 : y%2===1;
              check(x,y,covered && x>=32-value && x<32+value && y>=32-value && y<32+value,layout==="orange");
            }
            if (layered) results.layers.push({layout,count});
            else results.grid.push(count);
          }
        }
      } finally {
        app.destroy();
      }
    }
    return results;
  } finally {
    read.destroy();
    target.destroy();
  }
}
