// Vulkan 1.1 offscreen tests for the native Kuda graphics examples.
#include <vulkan/vulkan.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#define CHECK(expr) do { if (!(expr)) { fprintf(stderr, "line %d: %s failed\n", __LINE__, #expr); exit(1); } } while (0)
#include "cull.h"
#define VK(call) do { VkResult result = (call); if (result != VK_SUCCESS) { fprintf(stderr, "%s: VkResult %d\n", #call, result); exit(1); } } while (0)

enum { side = 64, frameBytes = side * side * 4, frames = 3 };
static VkDevice device;
static VkPhysicalDeviceMemoryProperties memory;

static VkDeviceMemory allocate(VkMemoryRequirements req, VkMemoryPropertyFlags flags) {
    for (uint32_t i = 0; i < memory.memoryTypeCount; i++) {
        if (!(req.memoryTypeBits & (1u << i)) || (memory.memoryTypes[i].propertyFlags & flags) != flags) continue;
        VkDeviceMemory mem;
        VkMemoryAllocateInfo info = {.sType = VK_STRUCTURE_TYPE_MEMORY_ALLOCATE_INFO,
            .allocationSize = req.size, .memoryTypeIndex = i};
        VK(vkAllocateMemory(device, &info, NULL, &mem));
        return mem;
    }
    fprintf(stderr, "No compatible Vulkan memory type\n");
    exit(1);
}

typedef struct { VkBuffer handle; VkDeviceMemory mem; void *data; } Buffer;

static Buffer buffer(size_t size, VkBufferUsageFlags usage) {
    Buffer b;
    VkBufferCreateInfo info = {.sType = VK_STRUCTURE_TYPE_BUFFER_CREATE_INFO, .size = size, .usage = usage};
    VK(vkCreateBuffer(device, &info, NULL, &b.handle));
    VkMemoryRequirements req;
    vkGetBufferMemoryRequirements(device, b.handle, &req);
    b.mem = allocate(req, VK_MEMORY_PROPERTY_HOST_VISIBLE_BIT | VK_MEMORY_PROPERTY_HOST_COHERENT_BIT);
    VK(vkBindBufferMemory(device, b.handle, b.mem, 0));
    VK(vkMapMemory(device, b.mem, 0, size, 0, &b.data));
    return b;
}

static void destroyBuffer(Buffer b) {
    vkUnmapMemory(device, b.mem);
    vkDestroyBuffer(device, b.handle, NULL);
    vkFreeMemory(device, b.mem, NULL);
}

static VkShaderModule shader(const char *path) {
    FILE *f = fopen(path, "rb");
    CHECK(f && fseek(f, 0, SEEK_END) == 0);
    long bytes = ftell(f);
    CHECK(bytes > 0 && bytes % 4 == 0);
    rewind(f);
    uint32_t *code = malloc(bytes);
    CHECK(code && fread(code, bytes, 1, f) == 1);
    fclose(f);
    VkShaderModuleCreateInfo info = {.sType = VK_STRUCTURE_TYPE_SHADER_MODULE_CREATE_INFO,
        .codeSize = bytes, .pCode = code};
    VkShaderModule mod;
    VK(vkCreateShaderModule(device, &info, NULL, &mod));
    free(code);
    return mod;
}

typedef struct {
    VkDescriptorSetLayout bindings;
    VkDescriptorSet set;
    VkPipelineLayout layout;
    VkPipeline pipeline;
} Stage;

static VkDescriptorSet descriptor(VkDescriptorPool pool, VkDescriptorSetLayout bindings,
                                  const Buffer *buffers, const VkDescriptorType *types, unsigned count) {
    VkDescriptorSet set;
    VkDescriptorSetAllocateInfo alloc = {.sType = VK_STRUCTURE_TYPE_DESCRIPTOR_SET_ALLOCATE_INFO,
        .descriptorPool = pool, .descriptorSetCount = 1, .pSetLayouts = &bindings};
    VK(vkAllocateDescriptorSets(device, &alloc, &set));
    for (unsigned i = 0; i < count; i++) {
        VkDescriptorBufferInfo data = {.buffer = buffers[i].handle, .range = VK_WHOLE_SIZE};
        VkWriteDescriptorSet write = {.sType = VK_STRUCTURE_TYPE_WRITE_DESCRIPTOR_SET, .dstSet = set,
            .dstBinding = i, .descriptorType = types[i], .descriptorCount = 1, .pBufferInfo = &data};
        vkUpdateDescriptorSets(device, 1, &write, 0, NULL);
    }
    return set;
}

static Stage stage(VkDescriptorPool pool, const Buffer *buffers, const VkDescriptorType *types,
                   unsigned count, VkShaderStageFlags flags) {
    Stage s = {0};
    VkDescriptorSetLayoutBinding bindings[4];
    CHECK(count <= 4);
    for (unsigned i = 0; i < count; i++) {
        bindings[i] = (VkDescriptorSetLayoutBinding){.binding = i, .descriptorCount = 1,
            .descriptorType = types[i], .stageFlags = flags};
    }
    VkDescriptorSetLayoutCreateInfo info = {.sType = VK_STRUCTURE_TYPE_DESCRIPTOR_SET_LAYOUT_CREATE_INFO,
        .bindingCount = count, .pBindings = bindings};
    VK(vkCreateDescriptorSetLayout(device, &info, NULL, &s.bindings));
    VkPipelineLayoutCreateInfo layout = {.sType = VK_STRUCTURE_TYPE_PIPELINE_LAYOUT_CREATE_INFO,
        .setLayoutCount = 1, .pSetLayouts = &s.bindings};
    VK(vkCreatePipelineLayout(device, &layout, NULL, &s.layout));
    s.set = descriptor(pool, s.bindings, buffers, types, count);
    return s;
}

static VkPipeline kernel(VkPipelineLayout layout, VkShaderModule module, const char *name) {
    VkComputePipelineCreateInfo info = {.sType = VK_STRUCTURE_TYPE_COMPUTE_PIPELINE_CREATE_INFO,
        .layout = layout, .stage = {.sType = VK_STRUCTURE_TYPE_PIPELINE_SHADER_STAGE_CREATE_INFO,
            .stage = VK_SHADER_STAGE_COMPUTE_BIT, .module = module, .pName = name}};
    VkPipeline pipeline;
    VK(vkCreateComputePipelines(device, VK_NULL_HANDLE, 1, &info, NULL, &pipeline));
    return pipeline;
}

static void destroyStage(Stage s) {
    vkDestroyPipeline(device, s.pipeline, NULL);
    vkDestroyPipelineLayout(device, s.layout, NULL);
    vkDestroyDescriptorSetLayout(device, s.bindings, NULL);
}

static void bind(VkCommandBuffer cmd, VkPipelineBindPoint point, Stage s) {
    vkCmdBindPipeline(cmd, point, s.pipeline);
    vkCmdBindDescriptorSets(cmd, point, s.layout, 0, 1, &s.set, 0, NULL);
}

static void graphics(Stage *s, VkRenderPass pass) {
    VkShaderModule module = shader("render.spv");
    VkPipelineShaderStageCreateInfo stages[] = {
        {.sType = VK_STRUCTURE_TYPE_PIPELINE_SHADER_STAGE_CREATE_INFO, .stage = VK_SHADER_STAGE_VERTEX_BIT,
         .module = module, .pName = "vertexMain"},
        {.sType = VK_STRUCTURE_TYPE_PIPELINE_SHADER_STAGE_CREATE_INFO, .stage = VK_SHADER_STAGE_FRAGMENT_BIT,
         .module = module, .pName = "fragmentMain"},
    };
    VkVertexInputBindingDescription binding = {.stride = 16, .inputRate = VK_VERTEX_INPUT_RATE_INSTANCE};
    VkVertexInputAttributeDescription tint = {.format = VK_FORMAT_R32G32B32A32_SFLOAT};
    VkPipelineVertexInputStateCreateInfo input = {.sType = VK_STRUCTURE_TYPE_PIPELINE_VERTEX_INPUT_STATE_CREATE_INFO,
        .vertexBindingDescriptionCount = 1, .pVertexBindingDescriptions = &binding,
        .vertexAttributeDescriptionCount = 1, .pVertexAttributeDescriptions = &tint};
    VkPipelineInputAssemblyStateCreateInfo assembly = {.sType = VK_STRUCTURE_TYPE_PIPELINE_INPUT_ASSEMBLY_STATE_CREATE_INFO,
        .topology = VK_PRIMITIVE_TOPOLOGY_TRIANGLE_LIST};
    VkViewport vp = {.width = side, .height = side, .maxDepth = 1};
    VkRect2D rect = {.extent = {side, side}};
    VkPipelineViewportStateCreateInfo viewport = {.sType = VK_STRUCTURE_TYPE_PIPELINE_VIEWPORT_STATE_CREATE_INFO,
        .viewportCount = 1, .pViewports = &vp, .scissorCount = 1, .pScissors = &rect};
    VkPipelineRasterizationStateCreateInfo raster = {.sType = VK_STRUCTURE_TYPE_PIPELINE_RASTERIZATION_STATE_CREATE_INFO,
        .lineWidth = 1};
    VkPipelineMultisampleStateCreateInfo samples = {.sType = VK_STRUCTURE_TYPE_PIPELINE_MULTISAMPLE_STATE_CREATE_INFO,
        .rasterizationSamples = VK_SAMPLE_COUNT_1_BIT};
    VkPipelineColorBlendAttachmentState target = {.colorWriteMask = 15};
    VkPipelineColorBlendStateCreateInfo blend = {.sType = VK_STRUCTURE_TYPE_PIPELINE_COLOR_BLEND_STATE_CREATE_INFO,
        .attachmentCount = 1, .pAttachments = &target};
    VkGraphicsPipelineCreateInfo info = {.sType = VK_STRUCTURE_TYPE_GRAPHICS_PIPELINE_CREATE_INFO,
        .stageCount = 2, .pStages = stages, .pVertexInputState = &input, .pInputAssemblyState = &assembly,
        .pViewportState = &viewport, .pRasterizationState = &raster, .pMultisampleState = &samples,
        .pColorBlendState = &blend, .layout = s->layout, .renderPass = pass};
    VK(vkCreateGraphicsPipelines(device, VK_NULL_HANDLE, 1, &info, NULL, &s->pipeline));
    vkDestroyShaderModule(device, module, NULL);
}

typedef struct { uint32_t op, id, x, y, z; } Command;

// Each player reuses its handles across ticks. Keep the submissions in
// separate pose slices because we record them all in one command buffer.
enum { pairPlayer, gridPlayer, groupedPlayer, stackPlayer, layeredPlayer, fullPlayer, sparsePlayer, players };
static const struct { unsigned player, tick, draws, uploads; } expected[] = {
    {pairPlayer,1,1,1},   {pairPlayer,2,2,1},
    {gridPlayer,1,64,2},  {groupedPlayer,1,2,2},
    {gridPlayer,2,64,0},  {groupedPlayer,2,2,0},
    {stackPlayer,1,64,2}, {layeredPlayer,1,4,2},
    {stackPlayer,2,64,0}, {layeredPlayer,2,4,0},
    {fullPlayer,1,3,2},   {sparsePlayer,1,3,2},
    {fullPlayer,2,3,0},   {sparsePlayer,2,3,0},
};
enum { sceneFrames = sizeof(expected)/sizeof(expected[0]), materials = 2*players,
       maxDraws = 64, poseStride = 64*16, focus = 27 };
typedef struct { uint32_t vertices, instances, firstVertex, firstInstance, material; } Draw;
typedef struct { Draw draws[maxDraws]; unsigned count, uploads, poseBytes; } Batch;

// Accept only the KGPU v2 subset produced by the local ScenePaint fixture.
static void readScene(Batch batches[sceneFrames], Buffer poses, Buffer uniforms[materials]) {
    FILE *stream = fopen("scene.bin", "rb");
    CHECK(stream);
    enum { shaderID = 0x10001, pipelineID = 0x10002, poseID = 0x10003, uniformID = 0x10004, groupID = 0x10044 };
    unsigned retained[players] = {0};
    const uint8_t *previous[players] = {0};
    for (unsigned f = 0; f < sceneFrames; f++) {
        const unsigned player = expected[f].player, tick = expected[f].tick;
        const unsigned objects = player == pairPlayer ? 2 : 64;
        const unsigned poseBytes = 16 * objects;
        uint8_t *pose = (uint8_t *)poses.data + f*poseStride;
        const unsigned first = retained[player];
        CHECK(first + expected[f].uploads <= 2 && poseBytes <= poseStride);
        uint32_t packet[4096];
        CHECK(fread(packet, 96, 1, stream) == 1);
        uint32_t size = packet[2], cmd = packet[8], bulk = packet[10];
        CHECK(packet[0] == 0x5550474b && packet[1] == 0x600002 && packet[4] == tick && packet[5] == 0);
        CHECK(size >= 96 && size <= sizeof(packet) && cmd == 96 && bulk >= cmd && bulk <= size);
        CHECK(packet[9] <= bulk-cmd && packet[11] == size-bulk);
        CHECK(fread(packet+24, 1, size-96, stream) == size-96);
        const uint8_t *bytes = (const uint8_t *)packet;
        const uint32_t end = cmd + packet[9];
        uint32_t group = 0, groups = 0, records = 0;
        int shaderSeen = 0, posesSeen = 0, vertexBound = 0;
        Batch *batch = &batches[f];
        while (cmd < end) {
            CHECK(end-cmd >= 8);
            const uint32_t *c = packet + cmd/4;
            CHECK(c[1] >= 8 && !(c[1] % 8) && c[1] <= end-cmd);
            switch (c[0]) {
            case 0x11: { // Shader resource. Verify the exact WGSL sent to Naga.
                CHECK(tick == 1 && !shaderSeen && c[1] == 24 && c[2] == shaderID && c[3] == 1);
                CHECK(c[4] >= bulk && c[4] <= size && c[5] <= size-c[4]);
                FILE *wgsl = fopen("scene-shader/render.wgsl", "rb");
                CHECK(wgsl);
                for (unsigned i = 0; i < c[5]; i++) CHECK(fgetc(wgsl) == bytes[c[4]+i]);
                CHECK(fgetc(wgsl) == EOF);
                fclose(wgsl);
                shaderSeen = 1;
                break;
            }
            case 0x13: { // A single group-0 uniform at binding 0.
                CHECK(groups < expected[f].uploads && c[1] == 32 && c[2] == groupID+first+groups);
                CHECK(c[3] == pipelineID && c[4] == 0 && c[5] == 1 && c[6] >= bulk && c[6] <= size-24 && !(c[6]%4));
                const uint32_t *entry = packet + c[6]/4;
                CHECK(entry[0] == 0 && entry[1] == 1 && entry[2] == uniformID+first+groups);
                CHECK(entry[3] == 0 && entry[4] == 128 && entry[5] == 0);
                groups++;
                break;
            }
            case 0x30: // WriteBuffer
                CHECK(c[1] == 24 && c[4] >= bulk && c[4] <= size && c[5] <= size-c[4]);
                if (c[2] == poseID) {
                    CHECK(!posesSeen);
                    if (player == sparsePlayer && tick == 2) {
                        CHECK(previous[player] && c[3] == focus*16 && c[5] == 16);
                        memcpy(pose, previous[player], poseBytes);
                    } else {
                        CHECK(c[3] == 0 && c[5] == poseBytes);
                    }
                    memcpy(pose+c[3], bytes+c[4], c[5]);
                    batch->poseBytes = c[5];
                    posesSeen = 1;
                } else {
                    CHECK(batch->uploads < groups && c[2] == uniformID+first+batch->uploads && c[3] == 0 && c[5] == 128);
                    memcpy(uniforms[2*player + (c[2]-uniformID)].data, bytes+c[4], c[5]);
                    batch->uploads++;
                }
                break;
            case 0x23: // SetVertexBuffer
                CHECK(posesSeen && c[1] == 24 && c[2] == 0 && c[3] == poseID && c[4] == 0 && c[5] == poseBytes);
                vertexBound = 1;
                break;
            case 0x22: // SetBindGroup
                CHECK(!group && c[1] == 24 && c[2] == 0 && c[4] == 0 && c[5] == 0);
                CHECK(c[3] >= groupID && c[3] < groupID+first+batch->uploads);
                group = c[3];
                break;
            case 0x24: { // Draw
                CHECK(vertexBound && c[1] == 24 && batch->count < expected[f].draws && group == groupID+batch->count%2);
                CHECK(c[2] == 3 && c[4] == 0);
                if (player == fullPlayer || player == sparsePlayer) {
                    const unsigned edges[] = {0, focus, focus+1, 64};
                    CHECK(c[5] == edges[batch->count] && c[3] == edges[batch->count+1]-c[5]);
                } else {
                    CHECK(c[3] == objects/expected[f].draws && c[5] == batch->count*c[3]);
                }
                batch->draws[batch->count++] = (Draw){c[2], c[3], c[4], c[5], 2*player + (group-groupID)};
                group = 0;
                break;
            }
            case 0x10: case 0x12: case 0x18: // Fixed buffers, pipeline, surface.
            case 0x20: case 0x21: case 0x25: case 0x28: // One color-only pass.
                break;
            default: CHECK(0);
            }
            cmd += c[1];
            records++;
        }
        CHECK(records == packet[7] && shaderSeen == (tick == 1) && !group);
        CHECK(groups == expected[f].uploads && batch->uploads == groups && batch->count == expected[f].draws);
        retained[player] += groups;
        previous[player] = pose;
    }
    CHECK(fgetc(stream) == EOF);
    fclose(stream);
}

typedef struct {
    Buffer planes, candidates, args;
    VkPipeline scatter;
} CullResources;

static void record(VkCommandBuffer cmd, const Command *commands, Stage compute, Stage render, VkBuffer instances,
                   VkRenderPass pass, VkFramebuffer framebuffer, VkImage image, VkBuffer readback,
                   const Batch *scene, const VkDescriptorSet sets[materials], const CullResources *cull) {
    VkClearValue black = {.color.float32 = {0, 0, 0, 1}};
    VkRenderPassBeginInfo begin = {.sType = VK_STRUCTURE_TYPE_RENDER_PASS_BEGIN_INFO,
        .renderPass = pass, .framebuffer = framebuffer, .renderArea.extent = {side,side},
        .clearValueCount = 1, .pClearValues = &black};
    VkDeviceSize zero = 0;
    for (int frame = 0; frame < (scene ? sceneFrames : cull ? 1 : frames); frame++) {
        if (scene) {
            VkDeviceSize offset = frame*poseStride;
            vkCmdBeginRenderPass(cmd, &begin, VK_SUBPASS_CONTENTS_INLINE);
            vkCmdBindPipeline(cmd, VK_PIPELINE_BIND_POINT_GRAPHICS, render.pipeline);
            vkCmdBindVertexBuffers(cmd, 0, 1, &instances, &offset);
            for (unsigned i = 0; i < scene[frame].count; i++) {
                Draw d = scene[frame].draws[i];
                vkCmdBindDescriptorSets(cmd, VK_PIPELINE_BIND_POINT_GRAPHICS, render.layout, 0, 1, &sets[d.material], 0, NULL);
                vkCmdDraw(cmd, d.vertices, d.instances, d.firstVertex, d.firstInstance);
            }
            vkCmdEndRenderPass(cmd);
        } else for (int i = 0; i < 3; i++) {
            Command c = commands[i];
            if (!cull) CHECK(c.id == 0 && c.op == (i == 1 ? 2u : 1u));
            if (c.op == 1) {
                if (cull && c.id == 1) compute.pipeline = cull->scatter;
                if (!cull) CHECK(c.x == 1 && c.y == 1 && c.z == 1);
                bind(cmd, VK_PIPELINE_BIND_POINT_COMPUTE, compute);
                vkCmdDispatch(cmd, c.x, c.y, c.z);
                // Publish ranks to the next dispatch, then publish both
                // the compacted vertices and the indirect record to draw.
                VkMemoryBarrier barrier = {.sType = VK_STRUCTURE_TYPE_MEMORY_BARRIER,
                    .srcAccessMask = VK_ACCESS_SHADER_WRITE_BIT,
                    .dstAccessMask = VK_ACCESS_VERTEX_ATTRIBUTE_READ_BIT | VK_ACCESS_SHADER_READ_BIT |
                        VK_ACCESS_SHADER_WRITE_BIT | VK_ACCESS_INDIRECT_COMMAND_READ_BIT};
                vkCmdPipelineBarrier(cmd, VK_PIPELINE_STAGE_COMPUTE_SHADER_BIT,
                    VK_PIPELINE_STAGE_VERTEX_INPUT_BIT | VK_PIPELINE_STAGE_COMPUTE_SHADER_BIT | VK_PIPELINE_STAGE_DRAW_INDIRECT_BIT,
                    0, 1, &barrier, 0, NULL, 0, NULL);
            } else {
                if (!cull) CHECK(c.x == 3 && c.y == 1 && c.z == 0);
                vkCmdBeginRenderPass(cmd, &begin, VK_SUBPASS_CONTENTS_INLINE);
                bind(cmd, VK_PIPELINE_BIND_POINT_GRAPHICS, render);
                vkCmdBindVertexBuffers(cmd, 0, 1, &instances, &zero);
                if (cull) vkCmdDrawIndirect(cmd, cull->args.handle, c.x, 1, sizeof(VkDrawIndirectCommand));
                else vkCmdDraw(cmd, c.x, c.y, 0, 0);
                vkCmdEndRenderPass(cmd);
                // The second dispatch must wait for the instance read.
                if (!cull) vkCmdPipelineBarrier(cmd, VK_PIPELINE_STAGE_VERTEX_INPUT_BIT, VK_PIPELINE_STAGE_COMPUTE_SHADER_BIT,
                    0, 0, NULL, 0, NULL, 0, NULL);
            }
        }
        VkBufferImageCopy copy = {.bufferOffset = frame * frameBytes,
            .imageSubresource = {.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT, .layerCount = 1},
            .imageExtent = {side,side,1}};
        vkCmdCopyImageToBuffer(cmd, image, VK_IMAGE_LAYOUT_TRANSFER_SRC_OPTIMAL, readback, 1, &copy);
    }
    VkMemoryBarrier ready = {.sType = VK_STRUCTURE_TYPE_MEMORY_BARRIER,
        .srcAccessMask = VK_ACCESS_TRANSFER_WRITE_BIT | VK_ACCESS_SHADER_WRITE_BIT, .dstAccessMask = VK_ACCESS_HOST_READ_BIT};
    vkCmdPipelineBarrier(cmd, VK_PIPELINE_STAGE_TRANSFER_BIT | VK_PIPELINE_STAGE_COMPUTE_SHADER_BIT,
        VK_PIPELINE_STAGE_HOST_BIT, 0, 1, &ready, 0, NULL, 0, NULL);
}

static void verifyScene(const uint8_t *pixels, const Batch batches[sceneFrames], const uint8_t *poses) {
    const uint8_t colors[][3] = {{16,191,239}, {255,64,16}};
    for (int frame = 0; frame < 2; frame++) {
        int covered[2] = {0};
        for (int i = 0; i < side*side; i++, pixels += 4) {
            CHECK(pixels[3] == 255);
            if (!(pixels[0] | pixels[1] | pixels[2])) continue;
            int right = (i % side) >= side/2;
            CHECK(!memcmp(pixels, colors[frame && right], 3));
            covered[right]++;
        }
        printf("ScenePaint %s: %d left, %d right pixels\n",
            frame ? "teal/orange" : "shared teal", covered[0], covered[1]);
        // Projected area of each triangle is 0.5 * (0.36 * 64)^2.
        for (int i = 0; i < 2; i++) CHECK(covered[i] >= 250 && covered[i] <= 280);
    }
    int priorOrange = 0;
    for (int f = 2; f < sceneFrames; f += 2, pixels += 2*frameBytes) {
        const int stacks = expected[f].player == stackPlayer, tick = expected[f].tick;
        const int updates = expected[f].player == fullPlayer;
        CHECK(!memcmp(pixels, pixels + frameBytes, frameBytes));
        if (tick == 2) CHECK(memcmp(pixels, pixels - 2*frameBytes, frameBytes));
        if (updates) {
            const uint8_t *rows = poses + f*poseStride;
            CHECK(!memcmp(rows, rows + poseStride, poseStride));
            for (int i = 0; i < 64; i++) {
                float pose[4];
                memcpy(pose, rows + 16*i, sizeof(pose));
                CHECK(pose[0] == (i%8)*0.25f - 0.875f && pose[1] == 0.875f - (i/8)*0.25f);
                const float radius = i == focus ? (tick == 1 ? 0.046f : 0.048f) : 0.08f;
                CHECK(pose[2] > radius-0.000001f && pose[2] < radius+0.000001f);
            }
        }
        if (stacks) {
            // Sample at layer 2's uploaded height. At x+8 it must cover
            // the orange layer behind it even after batching.
            const int dx[] = {3,5,8,10};
            for (int i = 0; i < 16; i++) {
                float ndcY;
                memcpy(&ndcY, poses + f*poseStride + (4*i+2)*16 + 4, sizeof(ndcY));
                CHECK(ndcY > -1 && ndcY < 1);
                int y = (int)((1-ndcY)*(side/2)), x = (i%4)*16;
                CHECK(y/16 == i/4);
                for (int layer = 0; layer < 4; layer++) {
                    CHECK(!memcmp(pixels + 4*(y*side+x+dx[layer]), colors[layer%2], 3));
                }
            }
        }
        const int cell = side/8;
        int covered = 0, orange = 0;
        for (int y = 0; y < side; y++) {
            for (int x = 0; x < side; x++) {
                const uint8_t *p = pixels + 4*(y*side+x);
                const int changedCell = updates && (y/cell)*8 + x/cell == focus;
                if (updates && tick == 2 && !changedCell) CHECK(!memcmp(p, p - 2*frameBytes, 4));
                CHECK(p[3] == 255);
                // Check each grid cell's center, plus every non-background pixel.
                if (!(p[0] | p[1] | p[2])) {
                    CHECK(stacks || x%cell != cell/2 || y%cell != cell/2);
                    continue;
                }
                if (stacks) CHECK(!memcmp(p, colors[0], 3) || !memcmp(p, colors[1], 3));
                else CHECK(!memcmp(p, colors[updates ? changedCell : (x/cell)%2], 3));
                orange += changedCell;
                covered++;
            }
        }
        if (updates) {
            CHECK(orange > priorOrange);
            priorOrange = orange;
        }
        printf("ScenePaint %s tick %d: %u vs %u draws, %u/%u uniform uploads, %u/%u pose bytes, "
            "64 samples, %d colored pixels, %d identical RGBA bytes\n", updates ? "full/sparse" : stacks ? "stacks" : "grid", tick,
            batches[f].count, batches[f+1].count, batches[f].uploads, batches[f+1].uploads,
            batches[f].poseBytes, batches[f+1].poseBytes, covered, frameBytes);
    }
}

static void verify(const uint8_t *pixels) {
    for (int channel = 0; channel < frames; channel++) {
        int count = 0;
        for (int i = 0; i < side * side; i++, pixels += 4) {
            CHECK(pixels[3] == 255 && pixels[(channel+1)%3] == 0 && pixels[(channel+2)%3] == 0);
            CHECK(pixels[channel] == 0 || pixels[channel] == 255);
            count += pixels[channel] == 255;
        }
        printf("Pulse %c: %d colored pixels out of %d\n", "RGB"[channel], count, side*side);
        CHECK(count == 2016 || count == 2080); // Half of the square, excluding or including the diagonal.
    }
}

int main(int argc, char **argv) {
    CHECK(argc == 2 || argc == 3);
    if (argc == 3) CHECK(chdir(argv[2]) == 0);
    int scene = !strcmp(argv[1], "scene");
    int cull = !strcmp(argv[1], "cull");
    CHECK(cull || scene || !strcmp(argv[1], "pulse"));
    const uint32_t endian = 1;
    CHECK(*(const uint8_t *)&endian == 1 && sizeof(Command) == 20);
    VkApplicationInfo app = {.sType = VK_STRUCTURE_TYPE_APPLICATION_INFO, .apiVersion = VK_API_VERSION_1_1};
    VkInstanceCreateInfo instanceInfo = {.sType = VK_STRUCTURE_TYPE_INSTANCE_CREATE_INFO, .pApplicationInfo = &app};
    VkInstance instance;
    VK(vkCreateInstance(&instanceInfo, NULL, &instance));
    uint32_t n = 0, family = 0;
    VK(vkEnumeratePhysicalDevices(instance, &n, NULL));
    CHECK(n > 0);
    VkPhysicalDevice *devices = calloc(n, sizeof(*devices)), physical = VK_NULL_HANDLE;
    CHECK(devices);
    VK(vkEnumeratePhysicalDevices(instance, &n, devices));
    for (uint32_t i = 0; i < n && !physical; i++) {
        VkPhysicalDeviceProperties props;
        vkGetPhysicalDeviceProperties(devices[i], &props);
        if (props.apiVersion < VK_API_VERSION_1_1) continue;
        uint32_t count;
        vkGetPhysicalDeviceQueueFamilyProperties(devices[i], &count, NULL);
        VkQueueFamilyProperties *queues = calloc(count, sizeof(*queues));
        CHECK(queues);
        vkGetPhysicalDeviceQueueFamilyProperties(devices[i], &count, queues);
        const uint32_t needed = VK_QUEUE_COMPUTE_BIT | VK_QUEUE_GRAPHICS_BIT;
        for (family = 0; family < count; family++) {
            if ((queues[family].queueFlags & needed) == needed) {
                physical = devices[i];
                printf("Vulkan device: %s\n", props.deviceName);
                break;
            }
        }
        free(queues);
    }
    free(devices);
    CHECK(physical);
    vkGetPhysicalDeviceMemoryProperties(physical, &memory);
    float priority = 1;
    VkDeviceQueueCreateInfo queueInfo = {.sType = VK_STRUCTURE_TYPE_DEVICE_QUEUE_CREATE_INFO,
        .queueFamilyIndex = family, .queueCount = 1, .pQueuePriorities = &priority};
    VkDeviceCreateInfo deviceInfo = {.sType = VK_STRUCTURE_TYPE_DEVICE_CREATE_INFO,
        .queueCreateInfoCount = 1, .pQueueCreateInfos = &queueInfo};
    VK(vkCreateDevice(physical, &deviceInfo, NULL, &device));
    VkQueue queue;
    vkGetDeviceQueue(device, family, 0, &queue);

    CullFrame input;
    CullResources resources = {0};
    Buffer instances = buffer(scene ? sceneFrames*poseStride : cull ? sizeof(input.rows) : 16,
        VK_BUFFER_USAGE_STORAGE_BUFFER_BIT | VK_BUFFER_USAGE_VERTEX_BUFFER_BIT);
    Buffer uniforms[materials] = {buffer(scene ? 128 : 112, VK_BUFFER_USAGE_UNIFORM_BUFFER_BIT)};
    Buffer pixels = buffer((scene ? sceneFrames : cull ? 1 : frames) * frameBytes, VK_BUFFER_USAGE_TRANSFER_DST_BIT);
    Command commands[3];
    Batch batches[sceneFrames] = {0};
    if (scene) {
        for (unsigned i = 1; i < materials; i++) uniforms[i] = buffer(128, VK_BUFFER_USAGE_UNIFORM_BUFFER_BIT);
        readScene(batches, instances, uniforms);
    } else if (cull) {
        resources.planes = buffer(sizeof(input.planes), VK_BUFFER_USAGE_UNIFORM_BUFFER_BIT);
        resources.candidates = buffer(sizeof(input.candidates), VK_BUFFER_USAGE_STORAGE_BUFFER_BIT);
        resources.args = buffer(argumentBytes, VK_BUFFER_USAGE_STORAGE_BUFFER_BIT | VK_BUFFER_USAGE_INDIRECT_BUFFER_BIT);
    } else {
        memcpy(instances.data, (float[]){0, 1, 0, 1}, 16);
        FILE *file = fopen("pulse.bin", "rb");
        CHECK(file && fread(uniforms[0].data, 112, 1, file) == 1 && fread(commands, sizeof(commands), 1, file) == 1);
        fclose(file);
    }

    VkDescriptorPoolSize sizes[] = {{VK_DESCRIPTOR_TYPE_STORAGE_BUFFER,3}, {VK_DESCRIPTOR_TYPE_UNIFORM_BUFFER,materials}};
    VkDescriptorPoolCreateInfo descInfo = {.sType = VK_STRUCTURE_TYPE_DESCRIPTOR_POOL_CREATE_INFO,
        .maxSets = materials, .poolSizeCount = 2, .pPoolSizes = sizes};
    VkDescriptorPool descriptors;
    VK(vkCreateDescriptorPool(device, &descInfo, NULL, &descriptors));
    Stage compute = {0};
    const VkDescriptorType uniform = VK_DESCRIPTOR_TYPE_UNIFORM_BUFFER, storage = VK_DESCRIPTOR_TYPE_STORAGE_BUFFER;
    Stage render = stage(descriptors, uniforms, &uniform, 1, VK_SHADER_STAGE_ALL_GRAPHICS);
    VkDescriptorSet sets[materials] = {render.set};
    if (scene) {
        for (unsigned i = 1; i < materials; i++) {
            sets[i] = descriptor(descriptors, render.bindings, &uniforms[i], &uniform, 1);
        }
    } else {
        VkShaderModule module = shader("compute.spv");
        if (cull) {
            Buffer buffers[] = {resources.planes, resources.candidates, instances, resources.args};
            const VkDescriptorType types[] = {uniform, storage, storage, storage};
            compute = stage(descriptors, buffers, types, 4, VK_SHADER_STAGE_COMPUTE_BIT);
            compute.pipeline = kernel(compute.layout, module, "classify");
            resources.scatter = kernel(compute.layout, module, "scatter");
        } else {
            compute = stage(descriptors, &instances, &storage, 1, VK_SHADER_STAGE_COMPUTE_BIT);
            compute.pipeline = kernel(compute.layout, module, "advance");
        }
        vkDestroyShaderModule(device, module, NULL);
    }

    VkImage image;
    VkImageCreateInfo imageInfo = {.sType = VK_STRUCTURE_TYPE_IMAGE_CREATE_INFO, .imageType = VK_IMAGE_TYPE_2D,
        .format = VK_FORMAT_R8G8B8A8_UNORM, .extent = {side,side,1}, .mipLevels = 1, .arrayLayers = 1,
        .samples = VK_SAMPLE_COUNT_1_BIT, .usage = VK_IMAGE_USAGE_COLOR_ATTACHMENT_BIT | VK_IMAGE_USAGE_TRANSFER_SRC_BIT};
    VK(vkCreateImage(device, &imageInfo, NULL, &image));
    VkMemoryRequirements req;
    vkGetImageMemoryRequirements(device, image, &req);
    VkDeviceMemory imageMem = allocate(req, 0);
    VK(vkBindImageMemory(device, image, imageMem, 0));
    VkImageViewCreateInfo viewInfo = {.sType = VK_STRUCTURE_TYPE_IMAGE_VIEW_CREATE_INFO,
        .image = image, .viewType = VK_IMAGE_VIEW_TYPE_2D, .format = imageInfo.format,
        .subresourceRange = {.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT, .levelCount = 1, .layerCount = 1}};
    VkImageView view;
    VK(vkCreateImageView(device, &viewInfo, NULL, &view));
    VkAttachmentDescription attachment = {.format = imageInfo.format, .samples = VK_SAMPLE_COUNT_1_BIT,
        .loadOp = VK_ATTACHMENT_LOAD_OP_CLEAR, .storeOp = VK_ATTACHMENT_STORE_OP_STORE,
        .stencilLoadOp = VK_ATTACHMENT_LOAD_OP_DONT_CARE, .stencilStoreOp = VK_ATTACHMENT_STORE_OP_DONT_CARE,
        .finalLayout = VK_IMAGE_LAYOUT_TRANSFER_SRC_OPTIMAL};
    VkAttachmentReference color = {.layout = VK_IMAGE_LAYOUT_COLOR_ATTACHMENT_OPTIMAL};
    VkSubpassDescription subpass = {.pipelineBindPoint = VK_PIPELINE_BIND_POINT_GRAPHICS,
        .colorAttachmentCount = 1, .pColorAttachments = &color};
    // Finish each copy before reusing the target. Transition to transfer
    // source layout after the draw and make the color writes visible.
    VkSubpassDependency deps[] = {
        {.srcSubpass = VK_SUBPASS_EXTERNAL, .srcStageMask = VK_PIPELINE_STAGE_TRANSFER_BIT,
         .dstStageMask = VK_PIPELINE_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT, .srcAccessMask = VK_ACCESS_TRANSFER_READ_BIT,
         .dstAccessMask = VK_ACCESS_COLOR_ATTACHMENT_WRITE_BIT},
        {.dstSubpass = VK_SUBPASS_EXTERNAL, .srcStageMask = VK_PIPELINE_STAGE_COLOR_ATTACHMENT_OUTPUT_BIT,
         .dstStageMask = VK_PIPELINE_STAGE_TRANSFER_BIT, .srcAccessMask = VK_ACCESS_COLOR_ATTACHMENT_WRITE_BIT,
         .dstAccessMask = VK_ACCESS_TRANSFER_READ_BIT},
    };
    VkRenderPassCreateInfo passInfo = {.sType = VK_STRUCTURE_TYPE_RENDER_PASS_CREATE_INFO,
        .attachmentCount = 1, .pAttachments = &attachment, .subpassCount = 1, .pSubpasses = &subpass,
        .dependencyCount = 2, .pDependencies = deps};
    VkRenderPass pass;
    VK(vkCreateRenderPass(device, &passInfo, NULL, &pass));
    VkFramebufferCreateInfo fbInfo = {.sType = VK_STRUCTURE_TYPE_FRAMEBUFFER_CREATE_INFO, .renderPass = pass,
        .attachmentCount = 1, .pAttachments = &view, .width = side, .height = side, .layers = 1};
    VkFramebuffer fb;
    VK(vkCreateFramebuffer(device, &fbInfo, NULL, &fb));
    graphics(&render, pass);

    VkCommandPool pool;
    VkCommandPoolCreateInfo poolInfo = {.sType = VK_STRUCTURE_TYPE_COMMAND_POOL_CREATE_INFO, .queueFamilyIndex = family};
    VK(vkCreateCommandPool(device, &poolInfo, NULL, &pool));
    VkCommandBuffer cmd;
    VkCommandBufferAllocateInfo alloc = {.sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_ALLOCATE_INFO,
        .commandPool = pool, .commandBufferCount = 1};
    VK(vkAllocateCommandBuffers(device, &alloc, &cmd));
    VkCommandBufferBeginInfo begin = {.sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_BEGIN_INFO,
        .flags = VK_COMMAND_BUFFER_USAGE_ONE_TIME_SUBMIT_BIT};
    VkSubmitInfo submit = {.sType = VK_STRUCTURE_TYPE_SUBMIT_INFO, .commandBufferCount = 1, .pCommandBuffers = &cmd};
    for (int frame = 0; frame < (cull ? cullFrames : 1); ++frame) {
        if (frame) VK(vkResetCommandPool(device, pool, 0));
        if (cull) {
            loadCull(&input, frame);
            memcpy(commands, input.commands, sizeof(commands));
            memcpy(uniforms[0].data, input.uniforms, sizeof(input.uniforms));
            memcpy(resources.planes.data, input.planes, sizeof(input.planes));
            memcpy(resources.candidates.data, input.candidates, sizeof(input.candidates));
        }
        VK(vkBeginCommandBuffer(cmd, &begin));
        record(cmd, commands, compute, render, instances.handle, pass, fb, image, pixels.handle,
            scene ? batches : NULL, sets, cull ? &resources : NULL);
        VK(vkEndCommandBuffer(cmd));
        VK(vkQueueSubmit(queue, 1, &submit, VK_NULL_HANDLE));
        VK(vkQueueWaitIdle(queue));
        if (cull) verifyCull(&input, frame, resources.args.data, instances.data, pixels.data);
        else if (scene) verifyScene(pixels.data, batches, instances.data);
        else verify(pixels.data);
    }

    vkDestroyCommandPool(device, pool, NULL);
    vkDestroyFramebuffer(device, fb, NULL);
    vkDestroyRenderPass(device, pass, NULL);
    vkDestroyImageView(device, view, NULL);
    vkDestroyImage(device, image, NULL);
    vkFreeMemory(device, imageMem, NULL);
    vkDestroyDescriptorPool(device, descriptors, NULL);
    destroyStage(render);
    if (cull) {
        vkDestroyPipeline(device, resources.scatter, NULL);
        destroyBuffer(resources.planes);
        destroyBuffer(resources.candidates);
        destroyBuffer(resources.args);
    }
    if (!scene) destroyStage(compute);
    destroyBuffer(pixels);
    for (unsigned i = 0; i < (scene ? materials : 1); i++) destroyBuffer(uniforms[i]);
    destroyBuffer(instances);
    vkDestroyDevice(device, NULL);
    vkDestroyInstance(instance, NULL);
    return 0;
}
