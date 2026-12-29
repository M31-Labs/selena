// Shared WebGPU descriptors and KGPU playback. The host supplies a
// presentation surface and a device. Kuda owns the stream and its resources.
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

export function uint(value, name, max = 0xffffffff) {
  if (!Number.isInteger(value) || value < 0 || value > max) throw new RangeError("invalid " + name);
  return value;
}

export function isBufferBinding(kind) {
  return bufferKinds.has(kind);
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
  if (isBufferBinding(kind)) return {...entry, buffer: {type: kind}};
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

export function computeLayout(device, stage) {
  return pipelineLayout(device, stage, COMPUTE);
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

// The producer exports one compact descriptor per pipeline ID. WGSL travels
// once, in the first KGPU frame. Layouts are resolved only at creation.
function streamDescriptors({memory, plan, gpu_plan, gpu_format}, surface) {
  const gpuPipelines = {}, gpuComputePipelines = {};
  const formats = [surface, "rgba8unorm", "bgra8unorm", "rgba16float", "r32uint",
    "depth24plus", "depth24plus-stencil8", "depth32float", "rgba8unorm-srgb",
    "bgra8unorm-srgb", "rgba32float"];
  const decoder = new TextDecoder();
  for (let id = 1; ; ++id) {
    const packed = gpu_plan ? gpu_plan(id) : plan();
    const size = Number(packed >> 32n);
    if (!size && id > 1) break;
    if (!size || id > 64) throw new Error("Invalid KGPU pipeline table");
    const bytes = new Uint8Array(memory.buffer, Number(packed & 0xffffffffn), size);
    const {schema, compute, render} = JSON.parse(decoder.decode(bytes));
    if (schema !== "selena.kuda.v1" || (!render && !compute)) throw new Error("Invalid Selena pipeline plan");
    if (render) {
      const format = gpu_plan ? formats[gpu_format(id)] : surface;
      if (!format) throw new Error("Unknown KGPU target format");
      // Stream projects bind depth32float to both the light and camera passes.
      // Single-plan producers retain the SDK's depth24plus default.
      gpuPipelines[id] = (d,module) => renderDescriptor(d,render,module,{
        format, depthFormat:gpu_plan ? "depth32float" : "depth24plus",
      });
    }
    if (compute) {
      if (gpu_plan && compute.kernels.length !== 1) throw new Error("Expected one kernel per KGPU descriptor");
      let layout;
      compute.kernels.forEach(({name}, index) => {
        gpuComputePipelines[gpu_plan ? id : index] = (d,module) => ({
          layout: layout || (layout = computeLayout(d,compute)),
          compute: {module,entryPoint:name},
        });
      });
    }
    // Single-plan modules use render ID 1 and zero-based kernel indices.
    if (!gpu_plan) break;
  }
  return {gpuPipelines, gpuComputePipelines};
}

// Connect a Kuda scene_frame producer to the compiler's KGPU v2 player.
// Kuda owns resource creation, uploads, dispatch order, draws and submission.
// The host supplies a surface view and resolves descriptor IDs from the plan.
export async function createStream(createGPUPlayer, device, format, wasm, onGPUBuffer) {
  const {instance} = await WebAssembly.instantiate(wasm, {});
  const {memory, scene_frame, scene_feedback, scene_redraw} = instance.exports;
  const descriptors = streamDescriptors(instance.exports, format);
  const capacity = instance.exports.gpu_frame_capacity?.() ?? 65536;
  if (!Number.isInteger(capacity) || capacity < 96 || capacity > 64*1024*1024)
    throw new Error("Invalid KGPU frame capacity");
  const state = memory.grow(Math.ceil((64+capacity)/65536)) * 65536;
  const input = state + 32, output = state + 64;
  // The producer advances speculatively. A rejected first frame must
  // retry resource creation, and a failed update must not flip buffers.
  const committed = new Uint8Array(32);
  const slice = (p,n) => BigInt(p) | (BigInt(n) << 32n);
  let currentView, failure, mailbox, pending, closed = false;
  const readbacks = [];
  // The host only transports bytes. Kuda validates serials and ignores
  // stale replies, including maps that finish out of submission order.
  function feedback(bytes) {
    if (!scene_feedback || bytes.byteLength !== 64 || closed) throw new Error("Invalid KGPU feedback");
    new Uint8Array(memory.buffer,state,32).set(committed);
    new Uint8Array(memory.buffer,output,64).set(bytes);
    if (scene_feedback(slice(state,32),slice(output,64)) !== 1) throw new Error("Kuda rejected GPU feedback");
    committed.set(new Uint8Array(memory.buffer,state,32));
  }
  function sample() {
    if (!mailbox) return;
    let slot = readbacks.find(s => !s.busy);
    if (!slot) {
      if (readbacks.length === 3) return;
      const buffer = device.createBuffer({size:64,usage:GPUBufferUsage.COPY_DST|GPUBufferUsage.MAP_READ});
      readbacks.push(slot = {buffer, busy:false});
    }
    slot.busy = true;
    const staging = slot.buffer;
    const copy = device.createCommandEncoder();
    copy.copyBufferToBuffer(mailbox,0,staging,0,64);
    device.queue.submit([copy.finish()]);
    pending = staging.mapAsync(GPUMapMode.READ).then(() => {
      if (closed) return;
      const bytes = new Uint8Array(staging.getMappedRange()).slice();
      staging.unmap();
      feedback(bytes);
      return bytes;
    }).catch(error => {
      if (!closed) failure = error;
    }).finally(() => { slot.busy = false; });
  }
  const player = createGPUPlayer({
    gpuDevice: device, gpuFormat: format,
    onGPUBuffer(id,buffer) {
      onGPUBuffer?.(id,buffer);
      if (scene_feedback && buffer.size === 64 && buffer.usage === (GPUBufferUsage.STORAGE|GPUBufferUsage.COPY_SRC))
        mailbox = buffer;
    },
    onGPUError(error) { failure = error; },
    gpuSurfaceView() { return currentView; },
    ...descriptors,
  });
  function draw(view, packet = new Uint8Array()) {
    if (failure) throw failure;
    if (!view || packet.length > 32) throw new Error("Invalid KGPU frame input");
    const args = new Uint8Array(memory.buffer,state,64);
    args.set(committed);
    args.set(packet,32);
    const n = scene_frame(slice(state,32),slice(input,packet.length),slice(output,capacity));
    if (n <= 0 || n > capacity) throw new Error("Kuda rejected the frame");
    currentView = view;
    try {
      const result = player.replay(new Uint8Array(memory.buffer,output,n));
      if (result !== n) throw failure ?? new Error("KGPU replay failed ("+result+")");
      committed.set(new Uint8Array(memory.buffer,state,32));
      sample();
      return n;
    } finally {
      currentView = undefined;
    }
  }
  function destroy() {
    closed = true;
    for (const {buffer} of readbacks) buffer.destroy();
    player.close();
  }
  async function readFeedback() {
    const bytes = await pending;
    if (failure) throw failure;
    return bytes;
  }
  // Only the paused preview waits for a reply. Kuda decides whether
  // the static view needs another draw after that reply arrives.
  async function redraw(extra) {
    await readFeedback();
    if (closed) return false;
    new Uint8Array(memory.buffer,state,32).set(committed);
    return scene_redraw(slice(state,32),extra) === 1;
  }
  return {draw, destroy, readFeedback, feedback:scene_feedback ? feedback : undefined,
    redraw:scene_redraw ? redraw : undefined};
}

// A timed preview appends elapsed microseconds. Passing no time keeps
// the original 12-byte input for recordings and direct callers.
export async function createPointerStream(player, device, format, size, url, timed = false) {
  if (!Number.isInteger(size) || size < 1 || size > 8192) throw new Error("Invalid canvas size");
  const response = await fetch(url);
  if (!response.ok) throw new Error("Could not load the Kuda frame producer");
  const stream = await createStream(player,device,format,await response.arrayBuffer());
  const packet = new Uint8Array(timed ? 16 : 12);
  const pointer = packet.subarray(0,12);
  const input = new DataView(packet.buffer);
  input.setUint32(0,size,true);
  return {
    draw(view,x=-1,y=-1,elapsedMicros) {
      input.setFloat32(4,x,true);
      input.setFloat32(8,y,true);
      if (!timed || elapsedMicros === undefined) return stream.draw(view,pointer);
      if (!Number.isInteger(elapsedMicros) || elapsedMicros < 0 || elapsedMicros > 0xffffffff)
        throw new Error("Invalid elapsed microseconds");
      input.setUint32(12,elapsedMicros,true);
      return stream.draw(view,packet);
    },
    redraw:timed ? stream.redraw : undefined,
    close:stream.destroy,
  };
}

// The browser forwards input to the Kuda producer. Rendering, animation
// and camera state live in Kuda. The browser supplies display timestamps.
export async function previewPointerScene(createScene, canvas, pause, orbit, report) {
  const adapter = await navigator.gpu?.requestAdapter();
  if (!adapter) throw new Error("This scene needs a browser with WebGPU enabled.");
  const device = await adapter.requestDevice();
  const context = canvas.getContext("webgpu");
  if (!context) { device.destroy(); throw new Error("WebGPU canvas unavailable."); }
  const format = navigator.gpu.getPreferredCanvasFormat();
  context.configure({device,format});
  const model = await createScene(device,format,canvas.width);
  let previousMicros, revision = 0;
  let position, request, stopped = matchMedia("(prefers-reduced-motion: reduce)").matches;
  function stop(error) {
    revision++;
    cancelAnimationFrame(request);
    pause.disabled = orbit.disabled = true;
    canvas.onpointerdown = canvas.onpointermove = canvas.onkeydown = null;
    report(error);
  }
  function update() {
    previousMicros = undefined;
    pause.textContent = stopped ? "Play" : "Pause";
    orbit.disabled = !position;
    draw();
  }
  async function draw(timestamp, extra = 0) {
    const current = ++revision;
    cancelAnimationFrame(request);
    try {
      // Difference consecutive rounded timestamps to avoid cumulative
      // rate error. Input while paused never advances the simulation.
      const now = timestamp === undefined ? undefined : Math.round(timestamp * 1000);
      const elapsed = now === undefined || previousMicros === undefined
        ? 0 : Math.min(0xffffffff, Math.max(0, now - previousMicros));
      previousMicros = now;
      model.draw(context.getCurrentTexture().createView(),position?.[0],position?.[1],elapsed);
      if (!stopped) request = requestAnimationFrame(draw);
      else if (model.redraw && await model.redraw(extra) && current === revision) {
        request = requestAnimationFrame(() => draw(undefined, extra + 1));
      }
    } catch (error) { if (current === revision) stop(error); }
  }
  const unit = n => Math.min(1, Math.max(0, n));
  function move(x,y) {
    position = [unit(x),unit(y)];
    orbit.disabled = false;
    if (stopped) draw();
  }
  canvas.onpointerdown = e => {
    canvas.setPointerCapture(e.pointerId);
    canvas.onpointermove(e);
  };
  canvas.onpointermove = e => {
    if (!canvas.hasPointerCapture(e.pointerId)) return;
    const r = canvas.getBoundingClientRect();
    move((e.clientX-r.left)/r.width,(e.clientY-r.top)/r.height);
  };
  canvas.onkeydown = e => {
    const [x,y] = position ?? [0.5,0.5];
    const step = e.shiftKey ? 0.15 : 0.04;
    if (e.key === "ArrowLeft") move(x-step,y);
    else if (e.key === "ArrowRight") move(x+step,y);
    else if (e.key === "ArrowUp") move(x,y-step);
    else if (e.key === "ArrowDown") move(x,y+step);
    else if (e.key === "Escape") { position = undefined; update(); }
    else return;
    e.preventDefault();
  };
  pause.onclick = () => { stopped = !stopped; update(); };
  orbit.onclick = () => { position = undefined; update(); };
  device.lost.then(info => {
    if (info.reason !== "destroyed") stop(new Error("WebGPU device lost. Reload the page to reconnect."));
  });
  window.addEventListener("pagehide", e => {
    if (!e.persisted) { revision++; cancelAnimationFrame(request); model.close(); device.destroy(); }
  });
  pause.disabled = false;
  update();
}
