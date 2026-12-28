// WebGPU execution for Selena compute and render plans. The application owns all GPU
// resources, command encoders, submission, presentation and device recovery.
const VERTEX = 1, FRAGMENT = 2, COMPUTE = 4;
const bufferKinds = new Set(["uniform", "storage", "read-only-storage"]);
const rgbFeature = "rg11b10ufloat-renderable";

// The only RGB render attachment needs an optional WebGPU feature. Author
// a vec4 output for a portable RGBA alternative.
export function requiredFeatures(...plans) {
  return plans.some(p => p.render?.outputs?.some(o => o.type === "vec3")) ? [rgbFeature] : [];
}

// Request the largest per-stage binding budget needed across all the
// pipelines sharing a device. Count the explicit layout even if a particular
// entry point uses only a subset of the bindings. Do not sum separate passes.
export function requiredLimits(...plans) {
  const limits = {};
  for (const plan of plans) {
    for (const stage of [plan.compute, plan.render]) {
      if (!stage) continue;
      const count = {};
      for (const group of stage.groups ?? []) for (const {kind} of group ?? []) {
        let key;
        if (kind === "read-only-storage" || kind === "storage") key = "maxStorageBuffersPerShaderStage";
        else if (kind === "uniform") key = "maxUniformBuffersPerShaderStage";
        else if (kind === "storage-texture") key = "maxStorageTexturesPerShaderStage";
        else if (kind.startsWith("texture")) key = "maxSampledTexturesPerShaderStage";
        else if (kind.endsWith("sampler")) key = "maxSamplersPerShaderStage";
        if (key) count[key] = (count[key] ?? 0) + 1;
      }
      for (const [key, n] of Object.entries(count)) limits[key] = Math.max(limits[key] ?? 0, n);
    }
  }
  return limits;
}

function uint(value, name, max = 0xffffffff) {
  if (!Number.isInteger(value) || value < 0 || value > max) throw new RangeError("invalid " + name);
  return value;
}

function resource(resources, name) {
  if (typeof name !== "string" || !name || !Object.hasOwn(resources, name) || !resources[name]) {
    throw new Error("missing GPU resource " + name);
  }
  return resources[name];
}

function layoutEntry({name, binding, kind, format, visibility: stage}, visibility) {
  if (typeof name !== "string" || !name) throw new Error("unnamed GPU binding");
  const entry = {binding: uint(binding, "binding"), visibility};
  if (visibility !== COMPUTE) {
    if (stage === "vertex") entry.visibility = VERTEX;
    else if (stage === "fragment") entry.visibility = FRAGMENT;
  }
  // Writable storage is forbidden in a vertex stage.
  if (kind === "storage" || kind === "storage-texture") entry.visibility &= ~VERTEX;
  if (!entry.visibility) throw new Error("writable storage in vertex stage: " + name);
  if (bufferKinds.has(kind)) return {...entry, buffer: {type: kind}};
  switch (kind) {
    case "texture": return {...entry, texture: {}};
    case "texture-depth": return {...entry, texture: {sampleType: "depth"}};
    case "texture-depth-array": return {...entry, texture: {sampleType: "depth", viewDimension: "2d-array"}};
    case "texture-cube": return {...entry, texture: {viewDimension: "cube"}};
    case "texture-unfilterable": return {...entry, texture: {sampleType: "unfilterable-float"}};
    case "sampler": return {...entry, sampler: {}};
    case "non-filtering-sampler": return {...entry, sampler: {type: "non-filtering"}};
    case "storage-texture":
      if (!format) throw new Error("missing storage texture format for " + name);
      return {...entry, storageTexture: {format, access: "write-only"}};
    default: throw new Error("unsupported GPU binding kind " + kind);
  }
}

function pipelineLayout(device, stage, visibility) {
  const bindGroupLayouts = (stage.groups ?? []).map(group => {
    const entries = (group ?? []).map(b => {
      if (stage.vertex === "vertexStorageMain" && b.kind === "read-only-storage") {
        return layoutEntry(b, VERTEX);
      }
      return layoutEntry(b, visibility);
    });
    if (new Set(entries.map(e => e.binding)).size !== entries.length) {
      throw new Error("duplicate GPU binding in group");
    }
    return device.createBindGroupLayout({entries});
  });
  return device.createPipelineLayout({bindGroupLayouts});
}

function colorTarget(format, blend = "opaque") {
  if (blend === "opaque") return {format};
  if (!["alpha", "premultiplied", "additive"].includes(blend)) {
    throw new Error("unsupported blend mode " + blend);
  }
  const dstFactor = blend === "additive" ? "one" : "one-minus-src-alpha";
  const srcFactor = blend === "premultiplied" ? "one" : "src-alpha";
  return {format, blend: {color: {srcFactor, dstFactor}, alpha: {srcFactor: "one", dstFactor}}};
}

const defaultFormats = {float:"r16float", vec2:"rg16float", vec3:"rg11b10ufloat", int:"r32sint", uint:"r32uint"};
const channels = {float:1, vec2:2, vec3:3, vec4:4, color:4, int:1, uint:1};

function checkTargetFormat(device, output, format, blend) {
  const {name, type} = output;
  if (typeof format !== "string") throw new Error("invalid attachment format for " + name);
  if (type === "int" || type === "uint") {
    if (blend !== "opaque") throw new Error("integer output " + name + " requires opaque blending");
    const suffix = type === "int" ? "sint" : "uint";
    if (/^r(8|16|32)(sint|uint)$/.test(format) && format.endsWith(suffix)) return;
  } else {
    // A WGSL fragment result must supply every component of the target.
    const normal = /^(r|rg|rgba)(8unorm|8snorm|16snorm|16unorm|16float|32float)$/.exec(format);
    let width = normal?.[1].length;
    if (/^(bgra8unorm|rgba8unorm-srgb|bgra8unorm-srgb|rgb10a2unorm)$/.test(format)) width = 4;
    if (format === "rg11b10ufloat") {
      width = 3;
      if (device.features && !device.features.has(rgbFeature)) {
        throw new Error("output " + name + " requires " + rgbFeature +
          ". Pass requiredFeatures(plan) to adapter.requestDevice when supported, or use vec4.");
      }
    }
    if (width <= channels[type]) return;
  }
  throw new Error("incompatible attachment format " + format + " for " + type + " output " + name);
}

// Locations index both formats and colorAttachments. A gap needs a null
// entry, including gaps before the first target. [] is depth-only.
function colorTargets(device, {outputs, blend = "opaque"}, format, formats = []) {
  if (outputs === undefined) outputs = [{name:"color", type:"vec4", location:0}];
  if (!Array.isArray(outputs) || outputs.length > 4) throw new Error("invalid fragment outputs");
  if (!Array.isArray(formats) || formats.length > 4) throw new Error("invalid attachment formats");
  const names = new Set(), targets = [];
  for (const output of outputs) {
    const {name, type, location} = output ?? {};
    if (typeof name !== "string" || !name.trim() || names.has(name)) throw new Error("invalid fragment output name " + name);
    names.add(name);
    if (typeof type !== "string" || !Object.hasOwn(channels, type)) throw new Error("unsupported fragment output type " + type);
    uint(location, "fragment output location", 3);
    if (targets[location]) throw new Error("duplicate fragment output location " + location);
    const selected = formats[location] ?? defaultFormats[type] ?? format;
    checkTargetFormat(device, output, selected, blend);
    while (targets.length < location) targets.push(null);
    // Screen materials default to alpha blending. Scalar, normal and
    // motion targets do not supply a source alpha for that operation.
    targets[location] = colorTarget(selected, channels[type] === 4 ? blend : "opaque");
  }
  for (let i = 0; i < formats.length; ++i) {
    if (formats[i] != null && !targets[i]) throw new Error("format without fragment output at location " + i);
  }
  return targets;
}

// Also usable as a KGPU v2 gpuPipelines[id] callback by closing over render.
export function renderDescriptor(device, render, module, {
  format = "bgra8unorm", formats, topology = "triangle-list", depthFormat = "depth24plus", stripIndexFormat,
} = {}) {
  const targets = colorTargets(device, render, format, formats);
  const buffers = (render.buffers ?? []).map(({arrayStride, stepMode, attributes}) =>
    ({arrayStride, stepMode, attributes}));
  const desc = {
    layout: pipelineLayout(device, render, VERTEX | FRAGMENT),
    vertex: {module, entryPoint: render.vertex, buffers},
    fragment: {module, entryPoint: render.fragment, targets},
    primitive: {topology, stripIndexFormat},
  };
  if (render.depthTest || render.depthWrite) {
    desc.depthStencil = {format: depthFormat, depthCompare: render.depthTest ? "less" : "always",
                         depthWriteEnabled: !!render.depthWrite};
  }
  return desc;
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
    const layout = pipelineLayout(device, stage, COMPUTE);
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
        binding, resource: bufferKinds.has(kind) ? {buffer: values[i]} : values[i],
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

// Connect a Kuda scene_frame producer to the compiler's KGPU v2 player.
// Kuda owns resource creation, uploads, dispatch order, draws and submission.
// The host supplies a surface view and resolves descriptor IDs from the plan.
export async function createStream(createGPUPlayer, device, format, wasm, onGPUBuffer) {
  const {instance} = await WebAssembly.instantiate(wasm, {});
  const {memory, plan, scene_frame} = instance.exports;
  const packed = plan();
  const bytes = new Uint8Array(memory.buffer, Number(packed & 0xffffffffn), Number(packed >> 32n));
  const {compute, render} = JSON.parse(new TextDecoder().decode(bytes));
  const state = memory.grow(2) * 65536;
  const input = state + 32, output = state + 64;
  const slice = (p,n) => BigInt(p) | (BigInt(n) << 32n);
  let currentView, layout, failure;
  const player = createGPUPlayer({
    gpuDevice: device, gpuFormat: format, onGPUBuffer,
    onGPUError(error) { failure = error; },
    gpuSurfaceView() { return currentView; },
    gpuPipelines: {1: (d,module) => renderDescriptor(d,render,module,{format})},
    gpuComputePipelines: compute.kernels.map(({name}) => (d,module) => ({
      layout: layout || (layout = pipelineLayout(d,compute,COMPUTE)),
      compute: {module,entryPoint:name},
    })),
  });
  function draw(view, packet = new Uint8Array()) {
    if (failure) throw failure;
    if (!view || packet.length > 32) throw new Error("Invalid KGPU frame input");
    new Uint8Array(memory.buffer,input,packet.length).set(packet);
    const n = scene_frame(slice(state,32),slice(input,packet.length),slice(output,65536));
    if (!n || n > 65536) throw new Error("Kuda rejected the frame");
    currentView = view;
    try {
      const result = player.replay(new Uint8Array(memory.buffer,output,n));
      if (result !== n) throw failure ?? new Error("KGPU replay failed ("+result+")");
      return n;
    } finally {
      currentView = undefined;
    }
  }
  return {draw, destroy: () => player.close()};
}
