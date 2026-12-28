// Bridge for the x.scene3d pose-and-tint profile. The upstream KGPU v2
// player decodes the frame, creates its inline shader and manages resources.
import {renderDescriptor} from "./device.mjs";

const pipelineID = 1;

// Match std.selena.PackSceneBounds. Keep the KSCN bytes intact for
// SceneApplyWire. The Kuda producer validates and schedules the boxes.
export function withSceneBounds(snapshot, bounds) {
  if (!(snapshot instanceof Uint8Array) || snapshot.length < 48 || !(bounds instanceof Float32Array)) {
    throw new TypeError("expected a KSCN Uint8Array and Float32Array bounds");
  }
  const header = new DataView(snapshot.buffer, snapshot.byteOffset, snapshot.byteLength);
  const count = header.getUint32(20, true);
  if (header.getUint32(0,true) !== 0x4e43534b || header.getUint32(4,true) !== 1 ||
      count < 1 || count > 64 || snapshot.length !== 180 + 180*count ||
      header.getUint32(40,true) !== snapshot.length || bounds.length !== 4*count) {
    throw new RangeError("expected one projected box per KSCN object");
  }
  const offset = 4 + snapshot.length;
  const packet = new Uint8Array(offset + bounds.byteLength);
  const view = new DataView(packet.buffer);
  view.setUint32(0, 0x584f4253, true); // SBOX
  packet.set(snapshot, 4);
  for (let i=0; i<bounds.length; i++) view.setFloat32(offset + 4*i, bounds[i], true);
  return packet;
}

function validateScenePlan(plan) {
  if (plan?.schema !== "selena.kuda.v1" || !plan.render || plan.compute || plan.layout?.kind !== "mesh") {
    throw new Error("x.scene3d requires a Selena mesh render plan");
  }
  const {render, layout} = plan;
  if (!render.source || !render.vertex || !render.fragment ||
      render.vertex !== layout.entryPoints?.vertex || render.fragment !== layout.entryPoints?.fragment ||
      render.outputs !== undefined || render.blend !== "opaque" || render.depthTest || render.depthWrite) {
    throw new Error("x.scene3d requires one opaque color target without depth");
  }
  const buffer = render.buffers?.[0], attr = buffer?.attributes?.[0];
  const pose = layout.instanceAttributes?.[0];
  if (render.buffers?.length !== 1 || buffer?.stepMode !== "instance" || buffer.arrayStride !== 16 ||
      buffer.attributes?.length !== 1 || attr?.format !== "float32x4" || attr.offset !== 0 ||
      attr.shaderLocation !== 0 || layout.instanceStride !== 16 || layout.instanceAttributes?.length !== 1 ||
      pose?.type !== "vec4" || pose.offset !== 0 || pose.location !== 0) {
    throw new Error("x.scene3d requires a 16-byte vec4 instance at location 0");
  }
  const binding = render.groups?.[0]?.[0];
  const block = layout.uniformBlock, tint = block?.fields?.find(f => f.name === "tint");
  if (render.groups?.length !== 1 || render.groups[0]?.length !== 1 ||
      binding?.kind !== "uniform" || binding.binding !== 0 ||
      layout.wgsl?.group !== 0 || layout.wgsl.binding !== 0 || block?.size !== 128 ||
      tint?.type !== "vec4" || tint.offset !== 112 || tint.size !== 16) {
    throw new Error("x.scene3d requires group 0 binding 0 with 128 bytes and vec4 tint at byte 112");
  }
}

// Supply createScene from the JS module emitted by kuda web-build --scene3d
// and plan.json from the same shader build as the scene's WASM. KGPU embeds
// the shader in the frame. Its player takes a descriptor factory at ID 1.
// Other pipeline registrations and ownership of caller-provided devices
// stay with the host. Returns Kuda's scene with frame(packet) and close().
export async function createSelenaScene(createScene, plan, cfg = {}) {
  if (typeof createScene !== "function") throw new TypeError("expected Kuda createScene");
  validateScenePlan(plan);
  if (cfg.gpuPipelines?.[pipelineID] !== undefined) {
    throw new Error("x.scene3d pipeline ID 1 is already registered");
  }
  const gpuPipelines = {
    ...cfg.gpuPipelines,
    [pipelineID]: (device, module, format) => renderDescriptor(device, plan.render, module, {format}),
  };
  return createScene({...cfg, gpuPipelines});
}
