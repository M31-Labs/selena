import {createGPUPlayer} from "../cull/kgpu.mjs";
import {createStream} from "../cull/device.mjs";

export async function createCulling(device, format, wasm, fixture = false) {
  const packet = new Uint8Array([0, fixture ? 3 : 0]);
  let args, instances;
  // These two handles are exposed for the counter and readback tests only.
  const stream = await createStream(createGPUPlayer, device, format, wasm, (handle, buffer) => {
    if (handle === 65546) args = buffer;
    if (handle === 65545) instances = buffer;
  });
  return {
    get args() { return args; },
    get instances() { return instances; },
    setView(value) {
      if (!Number.isInteger(value) || value < 0 || (fixture ? value > 2 : value > 32 || value % 2)) {
        throw new RangeError("Invalid culling view");
      }
      packet[0] = value;
    },
    setLayout(name) {
      const layout = ["grid","orange","teal"].indexOf(name);
      if (fixture || layout < 0) throw new RangeError("Invalid culling layout");
      packet[1] = layout;
    },
    draw(view) { return stream.draw(view,packet); },
    destroy: stream.destroy,
  };
}
