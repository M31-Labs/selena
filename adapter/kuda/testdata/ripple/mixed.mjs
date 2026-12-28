// Stage the three --web bundles and the reference WASM beside this file.
// Run with gpucheck/run.mjs --mixed DIR. The CPU never feeds results back
// to the GPU, so a bad step cannot be masked by the next upload.
import {createSelena as createDrop} from "./drop/selena.mjs";
import {createSelena as createStep} from "./step/selena.mjs";
import {createSelena as createNormals} from "./normals/selena.mjs";

const width = 19, height = 13, cells = width * height;
const floats = cells * 4, bytes = floats * 4;
const steps = 12, stride = bytes + 32 * 16;

async function reference() {
  const res = await fetch(new URL("./reference.wasm", import.meta.url));
  if (!res.ok) throw new Error("Cannot load reference.wasm");
  const {instance: {exports: api}} = await WebAssembly.instantiate(await res.arrayBuffer(), {});
  const base = api.memory.grow(Math.ceil(2 * bytes / 65536)) * 65536;
  const slice = i => (BigInt(floats) << 32n) | BigInt(base + bytes * i);
  const views = [0, 1].map(i => new Float32Array(api.memory.buffer, base + bytes * i, floats));
  return (op, src, ...args) => {
    if (!api[op](slice(src), slice(1 - src), width, height, ...args)) {
      throw new Error("Kuda rejected " + op);
    }
    return views[1 - src].slice();
  };
}

function parameters(shader, values) {
  const data = shader.defaults.slice();
  const fields = shader.plan.layout.uniformBlock.fields;
  for (const [name, row] of Object.entries(values)) {
    const field = fields.find(f => f.name === name);
    if (field?.size !== row.length * 4) throw new Error("Unexpected uniform " + name);
    new Float32Array(data.buffer, field.offset, row.length).set(row);
  }
  return data;
}

export async function checkMixed(device) {
  const cpu = await reference();
  const drop = await createDrop(device);
  const step = await createStep(device);
  const normals = await createNormals(device);
  const buffers = [];
  function make(size, usage, data) {
    const b = device.createBuffer({size, usage:usage | GPUBufferUsage.COPY_DST});
    buffers.push(b);
    if (data) device.queue.writeBuffer(b, 0, data);
    return b;
  }
  try {
    // An impulse near the right edge exposes samples wrapping to the left.
    const x = 0.94, y = -0.56, radius = 0.18, strength = 0.35;
    const speed = 0.4, damping = 0.99;
    const usage = GPUBufferUsage.STORAGE | GPUBufferUsage.COPY_SRC;
    const data = [0, 1].map(i => make(stride, usage,
      new Float32Array(stride / 4).fill(-10 - i, i ? 0 : floats)));
    const grid = count => make(16, GPUBufferUsage.UNIFORM, Uint32Array.of(width, height, count, 0));
    const full = grid(cells), short = grid(cells - 1);
    const read = make((steps + 3) * stride, GPUBufferUsage.MAP_READ);

    async function prepare(shader, src, values = {}, dimensions = full) {
      const commands = shader.frame({width, height});
      const [c] = commands;
      if (shader.plan.render || commands.length !== 1 || c.kernel !== 0 || c.x !== 3 || c.y !== 2 || c.z !== 1) {
        throw new Error("Expected one 3×2×1 feedback dispatch");
      }
      const valuesBytes = parameters(shader, values);
      const uniforms = make(valuesBytes.length, GPUBufferUsage.UNIFORM, valuesBytes);
      return (await shader.prepare(commands, {uniforms, grid:dimensions, src:data[src], dst:data[1-src]})).record;
    }

    const dropArgs = {dropCenter:[x,y], dropRadius:[radius], dropStrength:[strength]};
    const stepArgs = {waveSpeed:[speed], damping:[damping]};
    const skip = await prepare(drop, 0, dropArgs, short);
    const impulse = await prepare(drop, 0, dropArgs);
    const advance = [await prepare(step, 0, stepArgs), await prepare(step, 1, stepArgs)];
    const update = await prepare(normals, 1);
    const snapshots = [];
    device.pushErrorScope("validation");
    try {
      const encoder = device.createCommandEncoder();
      function capture(record, dst, expected) {
        record(encoder);
        encoder.copyBufferToBuffer(data[dst], 0, read, snapshots.length * stride, stride);
        snapshots.push({dst, expected});
      }
      capture(skip, 1, new Float32Array(floats).fill(-11));
      capture(impulse, 1, cpu("drop", 0, x, y, radius, strength));
      for (let i = 0; i < steps; i++) {
        const src = 1 - (i % 2);
        capture(advance[src], 1-src, cpu("step", src, speed, damping));
      }
      capture(update, 0, cpu("normals", 1));
      device.queue.submit([encoder.finish()]);
    } finally {
      const error = await device.popErrorScope();
      if (error) throw new Error(error.message);
    }
    await read.mapAsync(GPUMapMode.READ);
    const actual = new Float32Array(read.getMappedRange());
    let maxError = 0;
    for (const [pass, {dst, expected}] of snapshots.entries()) {
      for (let i = 0; i < stride / 4; i++) {
        const value = actual[pass * stride / 4 + i];
        const target = i < floats ? expected[i] : -10 - dst;
        const error = Math.abs(value - target);
        if (!(error <= (i < floats && pass !== 0 ? 0.00002 : 0))) {
          throw new Error(`Feedback pass ${pass}, float ${i}: GPU ${value}, expected ${target}`);
        }
        maxError = Math.max(maxError, error);
      }
    }
    read.unmap();
    return {width, height, steps, passes:snapshots.length, comparedFloats:floats*(steps+2), maxError};
  } finally {
    for (const buffer of buffers) buffer.destroy();
  }
}
