// Only single-shader packages need the host-side command encoder.
// Stream packages record the complete KGPU frame in Kuda.
import {computeLayout, isBufferBinding, renderDescriptor, requiredLimits, uint} from "./device.mjs";
export {requiredLimits};
export {requiredFeatures} from "./device.mjs";

// Kuda wasm32 represents a slice as (length << 32) | pointer.
function slice(ptr, len) { return (BigInt(len) << 32n) | BigInt(ptr); }

export function decodeCommands(bytes) {
  if (!(bytes instanceof Uint8Array) || bytes.length % 20) throw new Error("malformed Selena commands");
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const commands = [];
  for (let i = 0; i < bytes.length; i += 20) {
    const op = view.getUint32(i, true), kernel = view.getUint32(i + 4, true);
    const x = view.getUint32(i + 8, true), y = view.getUint32(i + 12, true), z = view.getUint32(i + 16, true);
    switch (op) {
      case 1: commands.push({kernel, x, y, z}); break;
      case 2: commands.push({draw:true, vertices:x, instances:y}); break;
      case 3: commands.push({draw:true, index:"indices", vertices:x, instances:y}); break;
      case 4: commands.push({kernel, indirect:"args", offset:x}); break;
      case 5: commands.push({draw:true, indirect:"args", offset:x}); break;
      case 6: commands.push({draw:true, index:"indices", indirect:"args", offset:x}); break;
      default: throw new Error("unknown Selena command " + op);
    }
  }
  return commands;
}

// Supply compiled bytes to run offline. Reading the plan and uniform defaults
// works on hosts without WebGPU, including server-side validation tools.
export async function loadSelena(wasm) {
  if (!wasm) {
    const response = await fetch(new URL("./selena.wasm", import.meta.url));
    if (!response.ok) throw new Error("selena.wasm: HTTP " + response.status);
    wasm = await response.arrayBuffer();
  }
  const loaded = await WebAssembly.instantiate(wasm, {});
  const api = (loaded.instance ?? loaded).exports;
  const {memory} = api;
  const value = api.selena_plan();
  const ptr = Number(value & 0xffffffffn), len = Number(BigInt.asUintN(64, value) >> 32n);
  const plan = JSON.parse(new TextDecoder("utf-8", {fatal:true}).decode(new Uint8Array(memory.buffer, ptr, len)));
  if (plan.schema !== "selena.kuda.v1") throw new Error("unknown Selena plan version");
  const capacity = 20 * ((plan.compute?.kernels.length ?? 0) + Number(!!plan.render));
  const size = plan.layout?.uniformBlock.size ?? 0;
  const base = memory.grow(Math.ceil(Math.max(capacity, size) / 65536)) * 65536;
  const defaults = new Uint8Array(size);
  if (size) {
    if (!api.selena_defaults(slice(base, size))) throw new Error("invalid uniform defaults");
    defaults.set(new Uint8Array(memory.buffer, base, size));
  }
  function frame({width = 1, height = 1, layers = 1, vertices = 3, instances = 1} = {}) {
    const n = Number(api.selena_frame(slice(base, capacity), uint(width,"width"), uint(height,"height"),
      uint(layers,"layers"), uint(vertices,"vertices"), uint(instances,"instances")));
    if (n !== capacity) throw new RangeError("frame exceeds device dispatch limits");
    return decodeCommands(new Uint8Array(memory.buffer, base, n));
  }
  return {plan, defaults, frame};
}

// KGPU v2 users can register this callback in cfg.gpuPipelines[id].
export function kgpuPipeline(plan, options = {}) {
  if (!plan.render) throw new Error("render stage required");
  return (device, module, format) => renderDescriptor(device, plan.render, module, {...options, format});
}

export async function createSelena(device, {wasm, ...options} = {}) {
  const host = await loadSelena(wasm);
  const gpu = await createDevicePipeline(device, host.plan, options);
  return {...host, encode:gpu.encode, prepare:gpu.prepare};
}

function resource(resources, name) {
  if (typeof name !== "string" || !name || !Object.hasOwn(resources, name) || !resources[name]) {
    throw new Error("missing GPU resource " + name);
  }
  return resources[name];
}

// Pop before awaiting anything. Multiple pipelines can compile concurrently
// without taking errors from another application's validation scope.
function checked(device, operation) {
  device.pushErrorScope("validation");
  let result;
  try {
    result = operation();
  } catch (e) {
    device.popErrorScope().catch(() => {});
    throw e;
  }
  return Promise.all([result, device.popErrorScope()]).then(([value, error]) => {
    if (error) throw new Error(error.message);
    return value;
  });
}

async function compile(device, stage, options, compute) {
  const module = await checked(device, () => device.createShaderModule({code: stage.source}));
  const info = await module.getCompilationInfo();
  const errors = info.messages.filter(m => m.type === "error");
  if (errors.length) throw new Error(errors.map(m => m.lineNum + ":" + m.linePos + " " + m.message).join("\n"));
  if (!compute) {
    return [await checked(device, () => device.createRenderPipelineAsync(renderDescriptor(device, stage, module, options)))];
  }
  if (!stage.kernels?.length) throw new Error("compute requires a kernel");
  return checked(device, () => {
    const layout = computeLayout(device, stage);
    return Promise.all(stage.kernels.map(({name}) =>
      device.createComputePipelineAsync({layout, compute: {module, entryPoint: name}})));
  });
}

// Keep a single set per stage. Rebinding a resized texture or a swapped
// simulation buffer invalidates only groups that reference that object.
function bindGroups(device, stage, pipeline) {
  const groups = (stage.groups ?? []).map((entries, i) => ({
    entries: entries ?? [], layout: pipeline.getBindGroupLayout(i),
  }));
  return (resources, pending) => groups.map(g => {
    const values = g.entries.map(e => resource(resources, e.name));
    if (!g.group || values.some((value, i) => value !== g.values[i])) {
      const entries = g.entries.map(({binding, kind}, i) => ({
        binding, resource: isBufferBinding(kind) ? {buffer: values[i]} : values[i],
      }));
      // An invalid WebGPU group is still an object. Publish it in the cache
      // only after this batch's device validation has succeeded.
      const group = device.createBindGroup({layout: g.layout, entries});
      pending.push({g, group, values});
      return group;
    }
    return g.group;
  });
}

function validateCommand(command, resources, kernels, render, limit) {
  const c = command;
  const draw = c.draw === true;
  if (draw === (c.kernel !== undefined)) throw new Error("expected one draw or dispatch");
  if (draw) {
    if (!render) throw new Error("draw requires a render pipeline");
    if (c.index !== undefined) {
      resource(resources, c.index);
      if (!["uint16", "uint32"].includes(c.indexFormat ?? "uint32")) throw new Error("invalid index format");
    }
  } else {
    uint(c.kernel, "kernel index", kernels.length - 1);
  }
  if (c.indirect !== undefined) {
    const args = resource(resources, c.indirect);
    const offset = uint(c.offset ?? 0, "indirect offset", Number.MAX_SAFE_INTEGER);
    const bytes = draw ? (c.index === undefined ? 16 : 20) : 12;
    if (offset % 4 || offset > args.size - bytes) throw new Error("invalid indirect argument range");
  } else if (draw) {
    uint(c.vertices, "vertex or index count");
    uint(c.instances ?? 1, "instance count");
  } else {
    uint(c.x, "x workgroups", limit);
    uint(c.y ?? 1, "y workgroups", limit);
    uint(c.z ?? 1, "z workgroups", limit);
  }
}

// Resolve resource names and copy scalar arguments once. A prepared batch
// remains usable after its caller reuses the command and resource objects.
function operation(c, resources, kernels, render, limit) {
  validateCommand(c, resources, kernels, render, limit);
  const indirect = c.indirect === undefined ? null : resources[c.indirect];
  if (c.draw === true) {
    return {
      index: c.index === undefined ? null : resources[c.index],
      indexFormat: c.indexFormat ?? "uint32", indirect, offset: c.offset ?? 0,
      vertices: c.vertices, instances: c.instances ?? 1,
    };
  }
  return {
    pipeline: kernels[c.kernel], indirect, offset: c.offset ?? 0,
    x: c.x, y: c.y ?? 1, z: c.z ?? 1,
  };
}

function draw(pass, op) {
  if (op.index) pass.setIndexBuffer(op.index, op.indexFormat);
  if (op.indirect) {
    if (op.index) pass.drawIndexedIndirect(op.indirect, op.offset);
    else pass.drawIndirect(op.indirect, op.offset);
  } else if (op.index) pass.drawIndexed(op.vertices, op.instances);
  else pass.draw(op.vertices, op.instances);
}

// A compute dispatch between draws requires a fresh render pass. Reuse the
// descriptor dictionaries across frames, picking up new swapchain views and
// clearing optional fields omitted by the current pass.
function copyFields(dest, src) {
  for (const key in dest) if (!Object.hasOwn(src, key)) dest[key] = undefined;
  return Object.assign(dest, src);
}

function splitPass(first, last) {
  const out = {}, colors = [], depth = {};
  return desc => {
    copyFields(out, desc);
    out.colorAttachments = colors;
    colors.length = desc.colorAttachments.length;
    for (let i = 0; i < colors.length; i++) {
      const src = desc.colorAttachments[i];
      if (!src) { colors[i] = null; continue; }
      const color = colors[i] = copyFields(colors[i] ?? {}, src);
      if (!first) color.loadOp = "load";
      if (!last) color.storeOp = "store";
    }
    if (desc.depthStencilAttachment) {
      out.depthStencilAttachment = copyFields(depth, desc.depthStencilAttachment);
      if (!first && depth.depthLoadOp) depth.depthLoadOp = "load";
      if (!first && depth.stencilLoadOp) depth.stencilLoadOp = "load";
      if (!last && depth.depthStoreOp) depth.depthStoreOp = "store";
      if (!last && depth.stencilStoreOp) depth.stencilStoreOp = "store";
    }
    return out;
  };
}

// Compile once. commands use dispatch counts in workgroups and draw counts in
// vertices (indices when index is set). Indirect argument offsets are in bytes.
// encode records synchronously. Await its result for device validation before
// submitting. The caller should also scope validation around encoder.finish().
export async function createDevicePipeline(device, plan, options = {}) {
  const {compute, render} = plan;
  if (!compute && !render) throw new Error("empty GPU plan");
  for (const [key, count] of Object.entries(requiredLimits(plan))) {
    if (count > device.limits[key]) {
      throw new Error("shader needs " + key + " = " + count + ", device has " + device.limits[key] +
        ". Pass requiredLimits(plan) to adapter.requestDevice when supported.");
    }
  }
  const [kernels, [raster]] = await Promise.all([
    compute ? compile(device, compute, options, true) : [],
    render ? compile(device, render, options, false) : [],
  ]);
  const computeGroups = compute && bindGroups(device, compute, kernels[0]);
  const renderGroups = render && bindGroups(device, render, raster);
  const limit = device.limits.maxComputeWorkgroupsPerDimension;

  function batch(commands, resources, pending) {
    const runs = [];
    let run, firstDraw, lastDraw, needsCompute = false;
    for (const c of commands) {
      const op = operation(c, resources, kernels, render, limit);
      const drawing = c.draw === true;
      if (!run || run.drawing !== drawing) {
        run = {drawing, ops: [], split: null};
        runs.push(run);
        if (drawing) {
          if (!firstDraw) firstDraw = run;
          lastDraw = run;
        } else needsCompute = true;
      }
      run.ops.push(op);
    }
    if (firstDraw !== lastDraw) {
      for (const r of runs) {
        if (r.drawing) r.split = splitPass(r === firstDraw, r === lastDraw);
      }
    }
    const vertices = firstDraw && (render.buffers ?? []).map(b => resource(resources, b.name));
    const computeBinds = needsCompute && computeGroups(resources, pending);
    const renderBinds = firstDraw && renderGroups(resources, pending);

    function record(encoder, pass) {
      if (firstDraw && !pass) throw new Error("missing render pass");
      for (let i = 0; i < runs.length; ++i) {
        const r = runs[i];
        const p = r.drawing ? encoder.beginRenderPass(r.split ? r.split(pass) : pass) : encoder.beginComputePass();
        try {
          if (r.drawing) {
            p.setPipeline(raster);
            for (let j = 0; j < vertices.length; ++j) p.setVertexBuffer(j, vertices[j]);
          }
          const groups = r.drawing ? renderBinds : computeBinds;
          for (let j = 0; j < groups.length; ++j) p.setBindGroup(j, groups[j]);
          for (let j = 0; j < r.ops.length; ++j) {
            const op = r.ops[j];
            if (r.drawing) draw(p, op);
            else {
              p.setPipeline(op.pipeline);
              if (op.indirect) p.dispatchWorkgroupsIndirect(op.indirect, op.offset);
              else p.dispatchWorkgroups(op.x, op.y, op.z);
            }
          }
        } finally {
          p.end();
        }
      }
    }
    return {record};
  }

  function checkedBatch(commands, resources, execute) {
    const pending = [];
    const result = checked(device, () => {
      const replay = batch(commands, resources, pending);
      return execute ? execute(replay) : replay;
    });
    if (!pending.length) return result;
    return result.then(value => {
      for (const {g, group, values} of pending) {
        g.group = group;
        g.values = values;
      }
      return value;
    });
  }

  // Await once for command and bind-group validation. record(encoder, pass)
  // then runs synchronously without building commands or waiting on the GPU.
  // Bound resources must stay alive through submission. Update their contents
  // in place or prepare again to change identities, counts or command order.
  // Pass attachments remain dynamic. Scope recording and finish() together
  // on the caller's device when per-frame error reporting is needed.
  async function prepare(commands, resources) {
    return checkedBatch(commands, resources);
  }

  function encode(encoder, commands, resources, pass) {
    return checkedBatch(commands, resources, replay => replay.record(encoder, pass));
  }
  return {encode, prepare};
}
