// Use --compile-only to validate an array of Kuda plans without the legacy PBR fixture.
// Set GPU_CHROME_ENDPOINT to a browser CDP WebSocket URL, then run
// node adapter/kuda/testdata/gpucheck/run.mjs plans.json [--mixed DIR] [--bench] [--scene DIR] [--cull examples/kuda].
// DIR is a dedicated fixture folder containing mixed.mjs and its dependencies.
import fs from "node:fs";
import http from "node:http";
import path from "node:path";

const files = new Map([
  ["/device.mjs", new URL("../../device.mjs", import.meta.url)],
  ["/runtime.mjs", new URL("../../runtime.mjs", import.meta.url)],
]);
const mime = {".js":"text/javascript", ".mjs":"text/javascript", ".json":"application/json", ".wasm":"application/wasm"};
const args = process.argv.slice(2);
const pairs = [];
for (let i; (i = args.indexOf("--replay")) >= 0;) {
  const [, web, native] = args.splice(i,3);
  if (!web || !native) throw new Error("--replay needs a web bundle and a native capture directory");
  const root = "/replay/" + pairs.length + "/";
  for (const file of ["producer.wasm","device.mjs","kgpu.mjs"]) files.set(root+file, path.join(web,file));
  for (const file of ["inputs.bin","frames.bin","indirect.bin","arguments.bin","feedback.bin","first.rgba","last.rgba"]) files.set(root+file, path.join(native,file));
  pairs.push(root);
}
if (pairs.length) files.set("/compare.mjs",new URL("./compare.mjs",import.meta.url));
const bench = args.indexOf("--bench");
if (bench >= 0) args.splice(bench,1);
const compileOnly = args.indexOf("--compile-only");
if (compileOnly >= 0) args.splice(compileOnly,1);
const flag = args.indexOf("--mixed");
const mixed = flag < 0 ? process.env.SELENA_MIXED : args.splice(flag, 2)[1];
const sceneFlag = args.indexOf("--scene");
const scene = sceneFlag < 0 ? null : args.splice(sceneFlag,2)[1];
const cullFlag = args.indexOf("--cull");
const cull = cullFlag < 0 ? null : args.splice(cullFlag,2)[1];
const plans = args[0];
if ((compileOnly >= 0 && !plans) || (bench >= 0 && !mixed) || !process.env.GPU_CHROME_ENDPOINT || args.length > 1 || !(plans || mixed || scene || cull || pairs.length) || (cullFlag >= 0 && !cull)) {
  throw new Error("set GPU_CHROME_ENDPOINT and supply plans.json, --mixed DIR, --scene DIR --cull examples/kuda or --replay WEB-DIR NATIVE-DIR");
}
if (plans) files.set("/plans.json", plans);
function addFixture(dir, prefix = "") {
  for (const entry of fs.readdirSync(dir, {withFileTypes:true})) {
    if (entry.name.startsWith(".")) continue;
    const url = prefix + "/" + entry.name;
    const filename = path.join(dir, entry.name);
    if (entry.isDirectory()) addFixture(filename, url);
    if (entry.isFile() && Object.hasOwn(mime, path.extname(url)) && !files.has(url)) files.set(url, filename);
  }
}
if (mixed) addFixture(mixed);
if (cull) {
  for (const file of ["culling/app.mjs","culling/app.wasm","cull/kgpu.mjs","cull/device.mjs",
    "app/app.mjs","app/app.wasm","pulse/kgpu.mjs","pulse/device.mjs","pulse/selena.mjs"]) {
    files.set("/"+file,path.join(cull,file));
  }
  files.set("/culling/probe.mjs",new URL("./cullcheck.mjs",import.meta.url));
}
if (scene) {
  addFixture(scene,"/scene");
  files.set("/scene/probe.mjs",new URL("./scenecheck.mjs",import.meta.url));
}
const server = http.createServer((req, res) => {
  if (req.url === "/") {
    res.writeHead(200, {"Content-Type":"text/html"});
    return res.end("<!doctype html><title>Selena WebGPU check</title>");
  }
  const file = files.get(req.url);
  if (!file) {
    res.writeHead(404);
    return res.end();
  }
  res.writeHead(200, {"Content-Type":mime[path.extname(req.url)] ?? "application/octet-stream"});
  res.end(fs.readFileSync(file));
});

// This function runs in Chrome. Test a front-lit and a back-lit surface,
// then compile every supplied plan with the device used for the readback.
async function checkGPU(hasPlans, hasMixed, benchmark, hasScene, hasCull, compileOnly, pairs) {
  const {createDevicePipeline, requiredFeatures, requiredLimits} = await import("/runtime.mjs");
  const adapter = await navigator.gpu.requestAdapter({powerPreference:"high-performance"});
  if (!adapter) throw new Error("no WebGPU adapter");
  const plans = hasPlans ? await (await fetch("/plans.json")).json() : [];
  const limits = requiredLimits(...plans);
  const features = requiredFeatures(...plans);
  const device = await adapter.requestDevice({requiredLimits: limits, requiredFeatures: features});
  const result = {vendor:adapter.info.vendor, architecture:adapter.info.architecture, limits, features};
  const errors = [];
  device.addEventListener("uncapturederror", e => errors.push(e.error.message));

  // The scan kernel's cooperative workgroup must synchronize before
  // every step. Check every prefix, including the last lane.
  async function scanProbe(pipeline) {
    const input = device.createBuffer({size:256, usage:GPUBufferUsage.STORAGE | GPUBufferUsage.COPY_DST});
    const output = device.createBuffer({size:256, usage:GPUBufferUsage.STORAGE | GPUBufferUsage.COPY_SRC});
    const read = device.createBuffer({size:256, usage:GPUBufferUsage.MAP_READ | GPUBufferUsage.COPY_DST});
    try {
      device.queue.writeBuffer(input, 0, Uint32Array.from({length:64}, (_,i) => i+1));
      const encoder = device.createCommandEncoder();
      await pipeline.encode(encoder,[{kernel:0,x:1,y:1,z:1}],{input,output});
      encoder.copyBufferToBuffer(output,0,read,0,256);
      device.queue.submit([encoder.finish()]);
      await read.mapAsync(GPUMapMode.READ);
      const values = new Uint32Array(read.getMappedRange());
      for (let i=0; i<64; i++) {
        if (values[i] !== (i+1)*(i+2)/2) throw new Error("scan mismatch at lane " + i);
      }
      result.lastPrefix = values[63];
      read.unmap();
    } finally {
      for (const buffer of [input,output,read]) buffer.destroy();
    }
  }

  async function drawProbe(plan, pipeline) {
    const buffer = (size, usage) => device.createBuffer({size, usage: usage | GPUBufferUsage.COPY_DST});
    const vertices = new Float32Array([
      -1,-1,0.5, 0,0,1, 0,0,
       3,-1,0.5, 0,0,1, 2,0,
      -1, 3,0.5, 0,0,1, 0,2,
    ]);
    const frame = new Float32Array(plan.defaultFrame);
    const block = plan.layout.uniformBlock;
    const params = new Float32Array(block.size/4);
    params.set(block.defaults[0].values, block.fields[0].offset/4);
    const resources = {
      vertices: buffer(vertices.byteLength, GPUBufferUsage.VERTEX),
      frame: buffer(frame.byteLength, GPUBufferUsage.UNIFORM),
      uniforms: buffer(params.byteLength, GPUBufferUsage.UNIFORM),
    };
    device.queue.writeBuffer(resources.vertices, 0, vertices);
    device.queue.writeBuffer(resources.uniforms, 0, params);
    const color = device.createTexture({size:[64,64], format:"rgba8unorm", usage:GPUTextureUsage.RENDER_ATTACHMENT|GPUTextureUsage.COPY_SRC});
    const depth = device.createTexture({size:[64,64], format:"depth24plus", usage:GPUTextureUsage.RENDER_ATTACHMENT});
    const pixels = device.createBuffer({size:64*256, usage:GPUBufferUsage.MAP_READ|GPUBufferUsage.COPY_DST});
    const pass = {
      colorAttachments:[{view:color.createView(), clearValue:[0,0,0,0], loadOp:"clear", storeOp:"store"}],
      depthStencilAttachment:{view:depth.createView(), depthClearValue:1, depthLoadOp:"clear", depthStoreOp:"discard"},
    };
    const colors = [];
    for (const direction of [1, -1]) {
      device.pushErrorScope("validation");
      frame[38] = direction;
      device.queue.writeBuffer(resources.frame, 0, frame);
      const encoder = device.createCommandEncoder();
      await pipeline.encode(encoder, [{draw:true, vertices:3}], resources, pass);
      encoder.copyTextureToBuffer({texture:color}, {buffer:pixels, bytesPerRow:256}, [64,64]);
      device.queue.submit([encoder.finish()]);
      const error = await device.popErrorScope();
      if (error) throw new Error(error.message);
      await pixels.mapAsync(GPUMapMode.READ);
      colors.push(Array.from(new Uint8Array(pixels.getMappedRange(), 32*256+32*4, 4)));
      pixels.unmap();
    }
    for (const obj of [...Object.values(resources), pixels, color, depth]) obj.destroy();
    const [lit, ambient] = colors;
    if (lit[3] !== 255 || ambient[3] !== 255 || lit[0] <= 2*lit[1] || lit[0] <= 2*ambient[0] || !ambient[0]) {
      throw new Error("unexpected PBR samples " + JSON.stringify(colors));
    }
    return {lit, ambient};
  }

  try {
    if (hasPlans) {
      if (!Array.isArray(plans) || !plans.length) throw new Error("expected a nonempty array of plans");
      result.compiled = [];
      for (const [i, plan] of plans.entries()) {
        const name = plan.layout?.material ?? plan.compute?.kernels[0].name ?? plan.render.fragment;
        try {
          const pipeline = await createDevicePipeline(device, plan, {format:"rgba8unorm"});
          if (!compileOnly && i === 0) result.surface = await drawProbe(plan, pipeline);
          if (!compileOnly && !plan.render && name === "scan") await scanProbe(pipeline);
          result.compiled.push(name);
        } catch (e) {
          throw new Error(name + " failed: " + e.message);
        }
      }
      if (!compileOnly && !result.surface) throw new Error("missing PBR probe");
    }
    if (pairs.length) {
      result.replay = [];
      const {compare} = await import("/compare.mjs");
      for (const root of pairs) result.replay.push(await compare(device,new URL(root,location.href)));
    }
    if (hasScene) result.scene = await (await import("/scene/probe.mjs")).checkScene(device);
    if (hasCull) result.cull = await (await import("/culling/probe.mjs")).checkCulling(device);
    if (hasMixed) {
      const timings = benchmark ? {} : undefined;
      result.mixed = await (await import("/mixed.mjs")).checkMixed(device,timings);
      if (benchmark) result.host = timings;
    }
    await device.queue.onSubmittedWorkDone();
    if (errors.length) throw new Error(errors.join("\n"));
    return result;
  } finally {
    device.destroy();
  }
}

const deadline = setTimeout(() => { console.error("GPU timeout"); process.exit(1); }, 90000);
await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
const url = "http://127.0.0.1:" + server.address().port + "/";
const ws = new WebSocket(process.env.GPU_CHROME_ENDPOINT);
const pending = new Map();
let serial = 0;
ws.onmessage = event => {
  const message = JSON.parse(event.data);
  pending.get(message.id)?.(message);
  pending.delete(message.id);
};
function send(method, params, sessionId) {
  return new Promise((resolve, reject) => {
    const id = ++serial;
    pending.set(id, m => m.error ? reject(new Error(m.error.message)) : resolve(m.result));
    ws.send(JSON.stringify({id, method, params, sessionId}));
  });
}
let targetId;
try {
  await new Promise((resolve, reject) => { ws.onopen = resolve; ws.onerror = reject; });
  ({targetId} = await send("Target.createTarget", {url}));
  const {sessionId} = await send("Target.attachToTarget", {targetId, flatten:true});
  for (;;) {
    const r = await send("Runtime.evaluate", {expression:"location.href"}, sessionId);
    if (r.result.value === url) break;
    await new Promise(resolve => setTimeout(resolve, 40));
  }
  const expression = "(" + checkGPU.toString() + ")(..." + JSON.stringify([!!plans,!!mixed,bench >= 0,!!scene,!!cull,compileOnly >= 0,pairs]) + ")";
  const {result, exceptionDetails} = await send("Runtime.evaluate", {expression, awaitPromise:true, returnByValue:true}, sessionId);
  if (exceptionDetails) throw new Error(exceptionDetails.exception?.description || exceptionDetails.text);
  console.log(JSON.stringify(result.value));
} finally {
  if (targetId) await send("Target.closeTarget", {targetId});
  ws.close();
  server.close();
  clearTimeout(deadline);
}
