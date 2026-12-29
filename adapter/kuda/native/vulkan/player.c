// Vulkan 1.1 binding for Kuda-validated KGPU v2 streams. The producer owns
// frame sequencing, shader selection and the pipeline table. This process
// runs one offscreen surface. Live queues retire readbacks in submit order.
#include <vulkan/vulkan.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#ifdef _WIN32
#include <fcntl.h>
#include <io.h>
#endif

#define REQUIRE(x) do { if (!(x)) { fprintf(stderr, "player.c:%d: %s\n", __LINE__, #x); exit(1); } } while (0)
#define VK(x) do { VkResult r_ = (x); if (r_ != VK_SUCCESS) { fprintf(stderr, "%s returned %d\n", #x, r_); exit(1); } } while (0)

enum { MAX_TARGETS = 4, MAX_ATTACHMENTS = MAX_TARGETS + 1, MAX_BINDINGS = 16, MAX_SLOTS = 256, MAX_COMMANDS = 65536 };
enum { BUFFER = 16, SHADER, PIPELINE, GROUP, VIEW, TEXTURE, SAMPLER, SURFACE = 24 };

typedef struct {
    uint32_t id, flags, stride, format, targets, computeBindings, renderBindings, depth;
    char entry[64];
} PipelineInfo;
_Static_assert(sizeof(PipelineInfo) == 96, "pipeline table layout");

typedef struct {
    VkBuffer handle;
    VkDeviceMemory memory;
    uint8_t *mapped;
    uint32_t size;
} Buffer;

typedef struct {
    VkImage handle;
    VkDeviceMemory memory;
    VkImageView view;
    VkImageLayout layout;
    VkImageUsageFlags usage;
    VkImageSubresourceRange range;
    VkFormat format;
    VkExtent2D size;
} Image;

typedef struct {
    const PipelineInfo *info;
    VkPipelineBindPoint point;
    VkShaderModule shader;
    VkDescriptorSetLayout bindings;
    VkPipelineLayout layout;
    VkPipeline handle;
} Pipeline;

typedef struct {
    VkDescriptorPool pool;
    VkDescriptorSet set;
} Group;

typedef struct {
    uint32_t id, kind;
    union {
        Buffer buffer;
        Image image, *view;
        VkShaderModule shader;
        VkSampler sampler;
        Pipeline pipeline;
        Group group;
    };
} Resource;

typedef struct Pass {
    VkRenderPass handle;
    VkFramebuffer framebuffer;
    VkExtent2D size;
    Image *targets[MAX_ATTACHMENTS];
    uint32_t colors, count;
    struct Pass *next;
} Pass;

// The graph, immutable descriptor sets and resource handles are shared.
// Only the command recording, pass objects and readbacks belong to a frame.
enum { QUEUE_DEPTH = 3, MAX_TIMESTAMPS = 2 + 2*4096 };
typedef struct {
    VkCommandBuffer command;
    VkFence done;
    Pass *passes;
    Buffer pixels, counts;
    uint32_t id, drawCount, queryBase, queryCount;
} Submission;
static Submission ring[QUEUE_DEPTH];

static VkInstance instance;
static VkDevice device;
static VkPhysicalDeviceMemoryProperties memoryTypes;
static VkPhysicalDeviceLimits limits;
static VkQueue queue;
static VkCommandPool commands;
static VkCommandBuffer cmd;
static Resource resources[MAX_SLOTS];
static PipelineInfo table[65];
static Image surface;
static uint32_t surfaceId;
static VkBuffer feedback;
static FILE *feedbackFile, *argumentsFile;
enum { FEEDBACK_BYTES = 64, ARG_BYTES = 20 };
_Static_assert(sizeof(VkDrawIndexedIndirectCommand) == ARG_BYTES, "indexed argument layout");
_Static_assert(sizeof(VkDrawIndirectCommand) == ARG_BYTES - 4, "argument layout");

// Optional raw timestamp transport. The Kuda preflight permits 4096
// passes per frame. Each outstanding submission owns a disjoint range.
static VkQueryPool timestampPool;
static uint32_t timestampBits;
static FILE *timestamps;

static void openTimestamps(const char *path, uint32_t depth) {
    timestamps = fopen(path, "wb");
    REQUIRE(timestamps);
    VkResult result = VK_SUCCESS;
    if (timestampBits) {
        VkQueryPoolCreateInfo info = {.sType = VK_STRUCTURE_TYPE_QUERY_POOL_CREATE_INFO,
            .queryType = VK_QUERY_TYPE_TIMESTAMP, .queryCount = depth * MAX_TIMESTAMPS};
        result = vkCreateQueryPool(device, &info, NULL, &timestampPool);
        if (result != VK_SUCCESS) timestampPool = VK_NULL_HANDLE;
    }
    uint32_t header[4] = {0x3153544b, timestampBits, 0, (uint32_t)result};
    memcpy(header + 2, &limits.timestampPeriod, 4);
    REQUIRE(fwrite(header, sizeof(header), 1, timestamps) == 1);
}

static void timestamp(Submission *slot) {
    if (!timestampPool) return;
    REQUIRE(slot->queryCount < MAX_TIMESTAMPS);
    vkCmdWriteTimestamp(cmd, VK_PIPELINE_STAGE_BOTTOM_OF_PIPE_BIT, timestampPool, slot->queryBase + slot->queryCount++);
}

static void readTimestamps(const Submission *slot) {
    static uint64_t ticks[MAX_TIMESTAMPS];
    VkResult result = vkGetQueryPoolResults(device, timestampPool, slot->queryBase, slot->queryCount,
        sizeof(ticks), ticks, sizeof(*ticks), VK_QUERY_RESULT_64_BIT);
    uint32_t header[4] = {slot->id, (slot->queryCount - 2)/2, (uint32_t)result, 0};
    REQUIRE(fwrite(header, sizeof(header), 1, timestamps) == 1);
    if (result == VK_SUCCESS) REQUIRE(fwrite(ticks, sizeof(*ticks), slot->queryCount, timestamps) == slot->queryCount);
}

static void reportDevice(FILE *out, uint32_t index, VkPhysicalDevice physical, const VkPhysicalDeviceProperties *props) {
    uint32_t api = props->apiVersion;
    // driverVersion is vendor-specific. Keep its raw bits instead of
    // interpreting them as Vulkan major/minor/patch numbers.
    fprintf(out, "Vulkan device %u: %s, API %u.%u.%u, driver 0x%08x, vendor/device %04x:%04x\n",
            index, props->deviceName, VK_VERSION_MAJOR(api), VK_VERSION_MINOR(api), VK_VERSION_PATCH(api),
            props->driverVersion, props->vendorID, props->deviceID);
#if defined(VK_VERSION_1_2)
    if (api >= VK_API_VERSION_1_2) {
        VkPhysicalDeviceDriverProperties driver = {.sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_DRIVER_PROPERTIES};
        VkPhysicalDeviceProperties2 details = {.sType = VK_STRUCTURE_TYPE_PHYSICAL_DEVICE_PROPERTIES_2, .pNext = &driver};
        vkGetPhysicalDeviceProperties2(physical, &details);
        fprintf(out, "Vulkan driver: %s %s\n", driver.driverName, driver.driverInfo);
    }
#else
    (void)physical;
#endif
    fflush(out);
}

static void init(uint32_t requested, FILE *out) {
    VkApplicationInfo app = {.sType = VK_STRUCTURE_TYPE_APPLICATION_INFO, .apiVersion = VK_API_VERSION_1_1};
    VkInstanceCreateInfo create = {.sType = VK_STRUCTURE_TYPE_INSTANCE_CREATE_INFO, .pApplicationInfo = &app};
    VK(vkCreateInstance(&create, NULL, &instance));
    uint32_t n = 0, family = 0;
    VK(vkEnumeratePhysicalDevices(instance, &n, NULL));
    REQUIRE(n);
    VkPhysicalDevice *devices = calloc(n, sizeof(*devices)), physical = VK_NULL_HANDLE;
    REQUIRE(devices);
    VK(vkEnumeratePhysicalDevices(instance, &n, devices));
    for (uint32_t i = 0; i < n && !physical; ++i) {
        if (requested != UINT32_MAX && requested != i) continue;
        VkPhysicalDeviceProperties props;
        vkGetPhysicalDeviceProperties(devices[i], &props);
        if (props.apiVersion < VK_API_VERSION_1_1) continue;
        uint32_t count;
        vkGetPhysicalDeviceQueueFamilyProperties(devices[i], &count, NULL);
        VkQueueFamilyProperties *families = calloc(count, sizeof(*families));
        REQUIRE(families);
        vkGetPhysicalDeviceQueueFamilyProperties(devices[i], &count, families);
        const VkQueueFlags needed = VK_QUEUE_GRAPHICS_BIT | VK_QUEUE_COMPUTE_BIT;
        for (family = 0; family < count; ++family) {
            if ((families[family].queueFlags & needed) == needed) {
                physical = devices[i];
                limits = props.limits;
                timestampBits = families[family].timestampValidBits;
                reportDevice(out, i, physical, &props);
                break;
            }
        }
        free(families);
    }
    free(devices);
    if (!physical) {
        if (requested == UINT32_MAX) fprintf(stderr, "No compatible Vulkan 1.1 graphics and compute device\n");
        else fprintf(stderr, "Vulkan device %u is unavailable or incompatible (%u enumerated)\n", requested, n);
        exit(1);
    }
    vkGetPhysicalDeviceMemoryProperties(physical, &memoryTypes);
    VkPhysicalDeviceFeatures available;
    vkGetPhysicalDeviceFeatures(physical, &available);
    VkPhysicalDeviceFeatures features = {.drawIndirectFirstInstance = available.drawIndirectFirstInstance,
        .robustBufferAccess = available.robustBufferAccess};
    float priority = 1;
    VkDeviceQueueCreateInfo queues = {.sType = VK_STRUCTURE_TYPE_DEVICE_QUEUE_CREATE_INFO,
        .queueFamilyIndex = family, .queueCount = 1, .pQueuePriorities = &priority};
    VkDeviceCreateInfo info = {.sType = VK_STRUCTURE_TYPE_DEVICE_CREATE_INFO, .pEnabledFeatures = &features,
        .queueCreateInfoCount = 1, .pQueueCreateInfos = &queues};
    VK(vkCreateDevice(physical, &info, NULL, &device));
    vkGetDeviceQueue(device, family, 0, &queue);
    VkCommandPoolCreateInfo pool = {.sType = VK_STRUCTURE_TYPE_COMMAND_POOL_CREATE_INFO, .queueFamilyIndex = family,
        .flags = VK_COMMAND_POOL_CREATE_RESET_COMMAND_BUFFER_BIT};
    VK(vkCreateCommandPool(device, &pool, NULL, &commands));
}

static VkDeviceMemory allocate(VkMemoryRequirements req, VkMemoryPropertyFlags flags) {
    for (uint32_t i = 0; i < memoryTypes.memoryTypeCount; ++i) {
        if (!(req.memoryTypeBits & (1u << i)) || (memoryTypes.memoryTypes[i].propertyFlags & flags) != flags) continue;
        VkMemoryAllocateInfo alloc = {.sType = VK_STRUCTURE_TYPE_MEMORY_ALLOCATE_INFO,
            .allocationSize = req.size, .memoryTypeIndex = i};
        VkDeviceMemory memory;
        VK(vkAllocateMemory(device, &alloc, NULL, &memory));
        return memory;
    }
    fprintf(stderr, "No compatible Vulkan memory type\n");
    exit(1);
}

static Buffer makeBuffer(uint32_t size, VkBufferUsageFlags usage) {
    REQUIRE(size && size <= 16u * 1024 * 1024);
    Buffer b = {.size = size};
    // Kuda omits COPY_DST for GPU-owned storage. Keep those writes in
    // device memory, including the intervening reads of the depth pyramid.
    const int resident = (usage & VK_BUFFER_USAGE_STORAGE_BUFFER_BIT) && !(usage & VK_BUFFER_USAGE_TRANSFER_DST_BIT);
    if (resident) usage |= VK_BUFFER_USAGE_TRANSFER_DST_BIT; // initial zero fill only
    VkBufferCreateInfo info = {.sType = VK_STRUCTURE_TYPE_BUFFER_CREATE_INFO, .size = size, .usage = usage};
    VK(vkCreateBuffer(device, &info, NULL, &b.handle));
    VkMemoryRequirements req;
    vkGetBufferMemoryRequirements(device, b.handle, &req);
    b.memory = allocate(req, resident ? VK_MEMORY_PROPERTY_DEVICE_LOCAL_BIT :
                                      VK_MEMORY_PROPERTY_HOST_VISIBLE_BIT | VK_MEMORY_PROPERTY_HOST_COHERENT_BIT);
    VK(vkBindBufferMemory(device, b.handle, b.memory, 0));
    if (resident) {
        vkCmdFillBuffer(cmd, b.handle, 0, size, 0);
        VkMemoryBarrier ready = {.sType = VK_STRUCTURE_TYPE_MEMORY_BARRIER,
            .srcAccessMask = VK_ACCESS_TRANSFER_WRITE_BIT,
            .dstAccessMask = VK_ACCESS_MEMORY_READ_BIT | VK_ACCESS_MEMORY_WRITE_BIT};
        vkCmdPipelineBarrier(cmd, VK_PIPELINE_STAGE_TRANSFER_BIT, VK_PIPELINE_STAGE_ALL_COMMANDS_BIT,
                             0, 1, &ready, 0, NULL, 0, NULL);
        return b;
    }
    void *mapped;
    VK(vkMapMemory(device, b.memory, 0, size, 0, &mapped));
    b.mapped = mapped;
    memset(b.mapped, 0, size);
    return b;
}

static VkBufferUsageFlags bufferUsage(uint32_t usage) {
    VkBufferUsageFlags flags = 0;
    if (usage & 4) flags |= VK_BUFFER_USAGE_TRANSFER_SRC_BIT;
    if (usage & 8) flags |= VK_BUFFER_USAGE_TRANSFER_DST_BIT;
    if (usage & 16) flags |= VK_BUFFER_USAGE_INDEX_BUFFER_BIT;
    if (usage & 32) flags |= VK_BUFFER_USAGE_VERTEX_BUFFER_BIT;
    if (usage & 64) flags |= VK_BUFFER_USAGE_UNIFORM_BUFFER_BIT;
    if (usage & 128) flags |= VK_BUFFER_USAGE_STORAGE_BUFFER_BIT;
    if (usage & 256) flags |= VK_BUFFER_USAGE_INDIRECT_BUFFER_BIT | VK_BUFFER_USAGE_TRANSFER_SRC_BIT;
    return flags;
}

static void freeBuffer(Buffer b) {
    if (b.mapped) vkUnmapMemory(device, b.memory);
    vkDestroyBuffer(device, b.handle, NULL);
    vkFreeMemory(device, b.memory, NULL);
}

static void initSlot(Submission *slot, uint32_t index, uint32_t side) {
    VkCommandBufferAllocateInfo alloc = {.sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_ALLOCATE_INFO,
        .commandPool = commands, .level = VK_COMMAND_BUFFER_LEVEL_PRIMARY, .commandBufferCount = 1};
    VK(vkAllocateCommandBuffers(device, &alloc, &slot->command));
    VkFenceCreateInfo fence = {.sType = VK_STRUCTURE_TYPE_FENCE_CREATE_INFO};
    VK(vkCreateFence(device, &fence, NULL, &slot->done));
    slot->pixels = makeBuffer(side*side*4, VK_BUFFER_USAGE_TRANSFER_DST_BIT);
    slot->queryBase = index * MAX_TIMESTAMPS;
}

// Keep writes to a shared buffer on the queue while other frames are
// outstanding. Vulkan copies the payload into the command buffer at
// record time. Each update is word aligned and at most 64 KiB.
static void upload(Buffer *b, uint32_t offset, const uint32_t *data, uint32_t bytes, int queued) {
    REQUIRE(b->mapped && offset <= b->size && bytes <= b->size - offset);
    if (!queued) {
        memcpy(b->mapped + offset, data, bytes);
        return;
    }
    REQUIRE(bytes && !(bytes % 4) && !(offset % 4));
    while (bytes) {
        uint32_t n = bytes > 65536 ? 65536 : bytes;
        vkCmdUpdateBuffer(cmd, b->handle, offset, n, data);
        offset += n;
        data += n/4;
        bytes -= n;
    }
    VkMemoryBarrier ready = {.sType = VK_STRUCTURE_TYPE_MEMORY_BARRIER,
        .srcAccessMask = VK_ACCESS_TRANSFER_WRITE_BIT,
        .dstAccessMask = VK_ACCESS_MEMORY_READ_BIT | VK_ACCESS_MEMORY_WRITE_BIT};
    vkCmdPipelineBarrier(cmd, VK_PIPELINE_STAGE_TRANSFER_BIT, VK_PIPELINE_STAGE_ALL_COMMANDS_BIT,
                         0, 1, &ready, 0, NULL, 0, NULL);
}

static VkFormat format(uint32_t id) {
    switch (id) {
    case 0: case 1: return VK_FORMAT_R8G8B8A8_UNORM;
    case 8: return VK_FORMAT_R8G8B8A8_SRGB;
    case 3: return VK_FORMAT_R16G16B16A16_SFLOAT;
    case 7: return VK_FORMAT_D32_SFLOAT;
    case 10: return VK_FORMAT_R32G32B32A32_SFLOAT;
    default: fprintf(stderr, "Unsupported texture format %u\n", id); exit(1);
    }
}

static Image makeImage(uint32_t width, uint32_t height, VkFormat fmt, VkImageUsageFlags usage) {
    REQUIRE(width && width <= 2048 && height && height <= 2048);
    VkImageAspectFlags aspect = fmt == VK_FORMAT_D32_SFLOAT ? VK_IMAGE_ASPECT_DEPTH_BIT : VK_IMAGE_ASPECT_COLOR_BIT;
    Image img = {.format = fmt, .size = {width, height}, .usage = usage, .range = {aspect, 0, 1, 0, 1}};
    VkImageCreateInfo info = {.sType = VK_STRUCTURE_TYPE_IMAGE_CREATE_INFO, .imageType = VK_IMAGE_TYPE_2D,
        .format = fmt, .extent = {width, height, 1}, .mipLevels = 1, .arrayLayers = 1,
        .samples = VK_SAMPLE_COUNT_1_BIT, .usage = usage};
    VK(vkCreateImage(device, &info, NULL, &img.handle));
    VkMemoryRequirements req;
    vkGetImageMemoryRequirements(device, img.handle, &req);
    img.memory = allocate(req, VK_MEMORY_PROPERTY_DEVICE_LOCAL_BIT);
    VK(vkBindImageMemory(device, img.handle, img.memory, 0));
    if (!(usage & (VK_IMAGE_USAGE_COLOR_ATTACHMENT_BIT | VK_IMAGE_USAGE_DEPTH_STENCIL_ATTACHMENT_BIT |
                   VK_IMAGE_USAGE_SAMPLED_BIT))) return img;
    VkImageViewCreateInfo view = {.sType = VK_STRUCTURE_TYPE_IMAGE_VIEW_CREATE_INFO,
        .image = img.handle, .viewType = VK_IMAGE_VIEW_TYPE_2D, .format = fmt, .subresourceRange = img.range};
    VK(vkCreateImageView(device, &view, NULL, &img.view));
    return img;
}

static void freeImage(Image img) {
    vkDestroyImageView(device, img.view, NULL);
    vkDestroyImage(device, img.handle, NULL);
    vkFreeMemory(device, img.memory, NULL);
}

static VkImageLayout sampledLayout(const Image *img) {
    return img->format == VK_FORMAT_D32_SFLOAT ? VK_IMAGE_LAYOUT_DEPTH_STENCIL_READ_ONLY_OPTIMAL
                                               : VK_IMAGE_LAYOUT_SHADER_READ_ONLY_OPTIMAL;
}

// A repeated attachment layout still needs ordering for LOAD passes.
static void transition(Image *img, VkImageLayout next) {
    VkAccessFlags access = VK_ACCESS_MEMORY_READ_BIT | VK_ACCESS_MEMORY_WRITE_BIT;
    VkImageMemoryBarrier barrier = {.sType = VK_STRUCTURE_TYPE_IMAGE_MEMORY_BARRIER,
        .image = img->handle, .subresourceRange = img->range, .oldLayout = img->layout, .newLayout = next,
        .srcAccessMask = img->layout == VK_IMAGE_LAYOUT_UNDEFINED ? 0 : access, .dstAccessMask = access,
        .srcQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED, .dstQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED};
    vkCmdPipelineBarrier(cmd, VK_PIPELINE_STAGE_ALL_COMMANDS_BIT, VK_PIPELINE_STAGE_ALL_COMMANDS_BIT,
                         0, 0, NULL, 0, NULL, 1, &barrier);
    img->layout = next;
}

static VkShaderModule loadShader(uint32_t id) {
    REQUIRE(id && id <= 64);
    char path[16];
    snprintf(path, sizeof(path), "%u.spv", id);
    FILE *file = fopen(path, "rb");
    REQUIRE(file && fseek(file, 0, SEEK_END) == 0);
    long bytes = ftell(file);
    REQUIRE(bytes > 0 && bytes % 4 == 0);
    rewind(file);
    uint32_t *code = malloc(bytes);
    REQUIRE(code && fread(code, bytes, 1, file) == 1);
    fclose(file);
    VkShaderModuleCreateInfo info = {.sType = VK_STRUCTURE_TYPE_SHADER_MODULE_CREATE_INFO,
        .codeSize = bytes, .pCode = code};
    VkShaderModule shader;
    VK(vkCreateShaderModule(device, &info, NULL, &shader));
    free(code);
    return shader;
}

static Resource *get(uint32_t id, uint32_t kind) {
    uint32_t slot = id & 65535;
    REQUIRE(slot && slot < MAX_SLOTS && resources[slot].id == id && resources[slot].kind == kind);
    return &resources[slot];
}

static VkDescriptorType bindingType(uint32_t kind) {
    switch (kind) {
    case 1: return VK_DESCRIPTOR_TYPE_UNIFORM_BUFFER;
    case 2: case 3: return VK_DESCRIPTOR_TYPE_STORAGE_BUFFER;
    case 4: return VK_DESCRIPTOR_TYPE_SAMPLED_IMAGE;
    case 5: return VK_DESCRIPTOR_TYPE_SAMPLER;
    default: fprintf(stderr, "Unsupported binding kind %u\n", kind); exit(1);
    }
}

// The first bind group gives the pipeline's binding numbers and resource
// types. Kuda validates compatibility for other groups sharing the layout.
static Group makeGroup(Pipeline *p, uint32_t n, const uint32_t *entries) {
    int compute = p->point == VK_PIPELINE_BIND_POINT_COMPUTE;
    REQUIRE(n && n <= MAX_BINDINGS && n == (compute ? p->info->computeBindings : p->info->renderBindings));
    VkDescriptorSetLayoutBinding bindings[MAX_BINDINGS];
    VkDescriptorPoolSize sizes[MAX_BINDINGS];
    uint32_t sizeCount = 0;
    for (uint32_t i = 0; i < n; ++i) {
        const uint32_t *item = entries + 6*i;
        VkDescriptorType type = bindingType(item[1]);
        bindings[i] = (VkDescriptorSetLayoutBinding){.binding = item[0], .descriptorType = type, .descriptorCount = 1,
            .stageFlags = compute ? VK_SHADER_STAGE_COMPUTE_BIT : VK_SHADER_STAGE_VERTEX_BIT | VK_SHADER_STAGE_FRAGMENT_BIT};
        uint32_t j = 0;
        while (j < sizeCount && sizes[j].type != type) ++j;
        if (j == sizeCount) sizes[sizeCount++] = (VkDescriptorPoolSize){.type = type};
        sizes[j].descriptorCount++;
    }
    if (!p->bindings) {
        VkDescriptorSetLayoutCreateInfo info = {.sType = VK_STRUCTURE_TYPE_DESCRIPTOR_SET_LAYOUT_CREATE_INFO,
            .bindingCount = n, .pBindings = bindings};
        VK(vkCreateDescriptorSetLayout(device, &info, NULL, &p->bindings));
        VkPipelineLayoutCreateInfo layout = {.sType = VK_STRUCTURE_TYPE_PIPELINE_LAYOUT_CREATE_INFO,
            .setLayoutCount = 1, .pSetLayouts = &p->bindings};
        VK(vkCreatePipelineLayout(device, &layout, NULL, &p->layout));
    }
    Group group;
    VkDescriptorPoolCreateInfo pool = {.sType = VK_STRUCTURE_TYPE_DESCRIPTOR_POOL_CREATE_INFO,
        .maxSets = 1, .poolSizeCount = sizeCount, .pPoolSizes = sizes};
    VK(vkCreateDescriptorPool(device, &pool, NULL, &group.pool));
    VkDescriptorSetAllocateInfo alloc = {.sType = VK_STRUCTURE_TYPE_DESCRIPTOR_SET_ALLOCATE_INFO,
        .descriptorPool = group.pool, .descriptorSetCount = 1, .pSetLayouts = &p->bindings};
    VK(vkAllocateDescriptorSets(device, &alloc, &group.set));
    for (uint32_t i = 0; i < n; ++i) {
        const uint32_t *item = entries + 6*i;
        uint32_t id = item[2];
        VkDescriptorBufferInfo buffer = {0};
        VkDescriptorImageInfo image = {0};
        if (item[1] < 4) {
            Buffer *b = &get(id, BUFFER)->buffer;
            REQUIRE(item[3] <= b->size && item[4] <= b->size - item[3]);
            if (item[1] == 1) {
                REQUIRE(item[3] % limits.minUniformBufferOffsetAlignment == 0 && item[4] <= limits.maxUniformBufferRange);
            } else {
                REQUIRE(item[3] % limits.minStorageBufferOffsetAlignment == 0 && item[4] <= limits.maxStorageBufferRange);
            }
            buffer = (VkDescriptorBufferInfo){b->handle, item[3], item[4]};
        } else if (item[1] == 4) {
            Image *img = get(id, VIEW)->view;
            image.imageView = img->view;
            image.imageLayout = sampledLayout(img);
        } else {
            image.sampler = get(id, SAMPLER)->sampler;
        }
        VkWriteDescriptorSet write = {.sType = VK_STRUCTURE_TYPE_WRITE_DESCRIPTOR_SET, .dstSet = group.set,
            .dstBinding = item[0], .descriptorType = bindings[i].descriptorType, .descriptorCount = 1,
            .pBufferInfo = &buffer, .pImageInfo = &image};
        vkUpdateDescriptorSets(device, 1, &write, 0, NULL);
    }
    return group;
}

static const uint32_t *bulk(const uint32_t *frame, uint32_t offset, uint32_t bytes) {
    REQUIRE(offset >= frame[10] && offset % 4 == 0 && offset <= frame[2] && bytes <= frame[2] - offset);
    return frame + offset/4;
}

static void createResource(uint32_t op, const uint32_t *w, const uint32_t *frame) {
    uint32_t slot = w[0] & 65535;
    REQUIRE(slot && slot < MAX_SLOTS && !resources[slot].kind);
    Resource *res = &resources[slot];
    res->id = w[0];
    res->kind = op;
    switch (op) {
    case BUFFER:
        res->buffer = makeBuffer(w[1], bufferUsage(w[2]));
        // The graph reserves a 16-word STORAGE | COPY_SRC mailbox.
        // Treat its contents as opaque, just like indirect counts.
        if (w[1] == FEEDBACK_BYTES && w[2] == (128 | 4)) {
            REQUIRE(!feedback);
            feedback = res->buffer.handle;
            feedbackFile = fopen("feedback.bin", "wb");
            REQUIRE(feedbackFile);
            argumentsFile = fopen("arguments.bin", "wb");
            REQUIRE(argumentsFile);
        }
        break;
    case SHADER:
        res->shader = loadShader(w[1]);
        break;
    case PIPELINE: {
        REQUIRE(w[3] && w[3] <= 64 && table[w[3]].id == w[3]);
        const PipelineInfo *info = &table[w[3]];
        REQUIRE(info->flags & (w[1] ? 1 : 2));
        res->pipeline = (Pipeline){.info = info, .shader = get(w[2], SHADER)->shader,
            .point = w[1] ? VK_PIPELINE_BIND_POINT_COMPUTE : VK_PIPELINE_BIND_POINT_GRAPHICS};
        break;
    }
    case GROUP:
        REQUIRE(w[2] == 0 && w[3] <= MAX_BINDINGS);
        res->group = makeGroup(&get(w[1], PIPELINE)->pipeline, w[3], bulk(frame, w[4], 24*w[3]));
        break;
    case VIEW:
        res->view = &get(w[1], TEXTURE)->image;
        REQUIRE(res->view->format == format(w[3]));
        break;
    case TEXTURE: {
        VkFormat fmt = format(w[4]);
        int depth = fmt == VK_FORMAT_D32_SFLOAT;
        VkImageUsageFlags usage = depth ? 0 : VK_IMAGE_USAGE_TRANSFER_DST_BIT;
        if (w[5] & 4) usage |= VK_IMAGE_USAGE_SAMPLED_BIT;
        if (w[5] & 16) usage |= depth ? VK_IMAGE_USAGE_DEPTH_STENCIL_ATTACHMENT_BIT : VK_IMAGE_USAGE_COLOR_ATTACHMENT_BIT;
        res->image = makeImage(w[1], w[2], fmt, usage);
        // The first depth pass supplies its own clear value. Color textures
        // can also be initialized by a partial buffer-to-image copy.
        if (depth) break;
        VkClearColorValue zero = {.float32 = {0}};
        transition(&res->image, VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL);
        vkCmdClearColorImage(cmd, res->image.handle, res->image.layout, &zero, 1, &res->image.range);
        if (w[5] & 4) transition(&res->image, sampledLayout(&res->image));
        break;
    }
    case SAMPLER: {
        const VkSamplerAddressMode modes[] = {VK_SAMPLER_ADDRESS_MODE_CLAMP_TO_EDGE,
            VK_SAMPLER_ADDRESS_MODE_REPEAT, VK_SAMPLER_ADDRESS_MODE_MIRRORED_REPEAT};
        REQUIRE(w[4] < 3 && w[5] < 3 && w[6] < 3 && !w[7] && w[8] <= 1);
        VkSamplerCreateInfo info = {.sType = VK_STRUCTURE_TYPE_SAMPLER_CREATE_INFO,
            .magFilter = w[1] ? VK_FILTER_LINEAR : VK_FILTER_NEAREST,
            .minFilter = w[2] ? VK_FILTER_LINEAR : VK_FILTER_NEAREST,
            .mipmapMode = w[3] ? VK_SAMPLER_MIPMAP_MODE_LINEAR : VK_SAMPLER_MIPMAP_MODE_NEAREST,
            .addressModeU = modes[w[4]], .addressModeV = modes[w[5]], .addressModeW = modes[w[6]]};
        VK(vkCreateSampler(device, &info, NULL, &res->sampler));
        break;
    }
    default: REQUIRE(0);
    }
}

static Pass *beginPass(const uint32_t *frame, const uint32_t *w, Pass *previous) {
    REQUIRE((w[1] || w[3]) && w[1] <= MAX_TARGETS && w[4] == 1);
    Pass *pass = calloc(1, sizeof(*pass));
    REQUIRE(pass);
    pass->next = previous;
    pass->colors = w[1];
    pass->count = pass->colors + (w[3] != 0);
    const uint32_t *colors = pass->colors ? bulk(frame, w[2], 32*pass->colors) : NULL;
    VkImageView views[MAX_ATTACHMENTS];
    VkClearValue clear[MAX_ATTACHMENTS] = {0};
    VkAttachmentDescription attachments[MAX_ATTACHMENTS];
    VkAttachmentReference refs[MAX_ATTACHMENTS];
    // The optional depth attachment follows all color attachments. For a
    // shadow pass it occupies framebuffer slot zero, with no color views.
    for (uint32_t i = 0; i < pass->count; ++i) {
        int depth = i == pass->colors;
        const uint32_t *a = depth ? bulk(frame, w[3], 32) : colors + 8*i;
        Image *img = a[0] == surfaceId ? &surface : get(a[0], VIEW)->view;
        if (!i) pass->size = img->size;
        REQUIRE(pass->size.width == img->size.width && pass->size.height == img->size.height);
        REQUIRE(depth == (img->format == VK_FORMAT_D32_SFLOAT));
        pass->targets[i] = img;
        views[i] = img->view;
        if (depth) {
            REQUIRE(a[1] == 1);
            transition(img, VK_IMAGE_LAYOUT_DEPTH_STENCIL_ATTACHMENT_OPTIMAL);
            memcpy(&clear[i].depthStencil.depth, a + 4, sizeof(float));
        } else {
            transition(img, VK_IMAGE_LAYOUT_COLOR_ATTACHMENT_OPTIMAL);
            memcpy(clear[i].color.float32, a + 4, 16);
        }
        attachments[i] = (VkAttachmentDescription){.format = img->format, .samples = VK_SAMPLE_COUNT_1_BIT,
            .loadOp = a[2] ? VK_ATTACHMENT_LOAD_OP_LOAD : VK_ATTACHMENT_LOAD_OP_CLEAR,
            .storeOp = a[3] ? VK_ATTACHMENT_STORE_OP_DONT_CARE : VK_ATTACHMENT_STORE_OP_STORE,
            .stencilLoadOp = VK_ATTACHMENT_LOAD_OP_DONT_CARE, .stencilStoreOp = VK_ATTACHMENT_STORE_OP_DONT_CARE,
            .initialLayout = img->layout, .finalLayout = img->layout};
        refs[i] = (VkAttachmentReference){i, img->layout};
    }
    VkSubpassDescription subpass = {.pipelineBindPoint = VK_PIPELINE_BIND_POINT_GRAPHICS,
        .colorAttachmentCount = pass->colors, .pColorAttachments = pass->colors ? refs : NULL,
        .pDepthStencilAttachment = w[3] ? &refs[pass->colors] : NULL};
    VkRenderPassCreateInfo info = {.sType = VK_STRUCTURE_TYPE_RENDER_PASS_CREATE_INFO,
        .attachmentCount = pass->count, .pAttachments = attachments, .subpassCount = 1, .pSubpasses = &subpass};
    VK(vkCreateRenderPass(device, &info, NULL, &pass->handle));
    VkFramebufferCreateInfo fb = {.sType = VK_STRUCTURE_TYPE_FRAMEBUFFER_CREATE_INFO,
        .renderPass = pass->handle, .attachmentCount = pass->count, .pAttachments = views,
        .width = pass->size.width, .height = pass->size.height, .layers = 1};
    VK(vkCreateFramebuffer(device, &fb, NULL, &pass->framebuffer));
    VkRect2D area = {.extent = pass->size};
    VkRenderPassBeginInfo begin = {.sType = VK_STRUCTURE_TYPE_RENDER_PASS_BEGIN_INFO,
        .renderPass = pass->handle, .framebuffer = pass->framebuffer, .renderArea = area,
        .clearValueCount = pass->count, .pClearValues = clear};
    vkCmdBeginRenderPass(cmd, &begin, VK_SUBPASS_CONTENTS_INLINE);
    VkViewport viewport = {.width = (float)pass->size.width, .height = (float)pass->size.height, .maxDepth = 1};
    vkCmdSetViewport(cmd, 0, 1, &viewport);
    vkCmdSetScissor(cmd, 0, 1, &area);
    return pass;
}

static void graphics(Pipeline *p, const Pass *pass) {
    VkPipelineShaderStageCreateInfo stages[] = {
        {.sType = VK_STRUCTURE_TYPE_PIPELINE_SHADER_STAGE_CREATE_INFO, .stage = VK_SHADER_STAGE_VERTEX_BIT,
         .module = p->shader, .pName = "vertexMain"},
        {.sType = VK_STRUCTURE_TYPE_PIPELINE_SHADER_STAGE_CREATE_INFO, .stage = VK_SHADER_STAGE_FRAGMENT_BIT,
         .module = p->shader, .pName = "fragmentMain"},
    };
    int mesh = p->info->stride == 32;
    int instancedMesh = (p->info->flags & 4) != 0;
    REQUIRE(!instancedMesh || (mesh && p->info->depth));
    VkVertexInputBindingDescription bindings[] = {
        {.binding = 0, .stride = p->info->stride, .inputRate = mesh ? VK_VERTEX_INPUT_RATE_VERTEX : VK_VERTEX_INPUT_RATE_INSTANCE},
        {.binding = 1, .stride = 16, .inputRate = VK_VERTEX_INPUT_RATE_INSTANCE},
    };
    VkVertexInputAttributeDescription attributes[] = {
        {.location = 0, .format = mesh ? VK_FORMAT_R32G32B32_SFLOAT : VK_FORMAT_R32G32B32A32_SFLOAT},
        {.location = 1, .format = VK_FORMAT_R32G32B32_SFLOAT, .offset = 12},
        {.location = 2, .format = VK_FORMAT_R32G32_SFLOAT, .offset = 24},
        {.location = 3, .binding = 1, .format = VK_FORMAT_R32G32B32A32_SFLOAT},
    };
    VkPipelineVertexInputStateCreateInfo input = {.sType = VK_STRUCTURE_TYPE_PIPELINE_VERTEX_INPUT_STATE_CREATE_INFO,
        .vertexBindingDescriptionCount = instancedMesh ? 2 : p->info->stride != 0, .pVertexBindingDescriptions = bindings,
        .vertexAttributeDescriptionCount = mesh ? 3 + instancedMesh : p->info->stride != 0, .pVertexAttributeDescriptions = attributes};
    VkPipelineInputAssemblyStateCreateInfo assembly = {.sType = VK_STRUCTURE_TYPE_PIPELINE_INPUT_ASSEMBLY_STATE_CREATE_INFO,
        .topology = VK_PRIMITIVE_TOPOLOGY_TRIANGLE_LIST};
    VkDynamicState states[] = {VK_DYNAMIC_STATE_VIEWPORT, VK_DYNAMIC_STATE_SCISSOR};
    VkPipelineDynamicStateCreateInfo dynamic = {.sType = VK_STRUCTURE_TYPE_PIPELINE_DYNAMIC_STATE_CREATE_INFO,
        .dynamicStateCount = 2, .pDynamicStates = states};
    VkPipelineViewportStateCreateInfo viewport = {.sType = VK_STRUCTURE_TYPE_PIPELINE_VIEWPORT_STATE_CREATE_INFO,
        .viewportCount = 1, .scissorCount = 1};
    VkPipelineRasterizationStateCreateInfo raster = {.sType = VK_STRUCTURE_TYPE_PIPELINE_RASTERIZATION_STATE_CREATE_INFO,
        .lineWidth = 1};
    VkPipelineMultisampleStateCreateInfo samples = {.sType = VK_STRUCTURE_TYPE_PIPELINE_MULTISAMPLE_STATE_CREATE_INFO,
        .rasterizationSamples = VK_SAMPLE_COUNT_1_BIT};
    VkPipelineDepthStencilStateCreateInfo depth = {.sType = VK_STRUCTURE_TYPE_PIPELINE_DEPTH_STENCIL_STATE_CREATE_INFO,
        .depthTestEnable = (p->info->depth & 1) != 0, .depthWriteEnable = (p->info->depth & 2) != 0,
        .depthCompareOp = VK_COMPARE_OP_LESS, .maxDepthBounds = 1.0f};
    VkPipelineColorBlendAttachmentState targets[MAX_TARGETS] = {0};
    for (uint32_t i = 0; i < pass->colors; ++i) targets[i].colorWriteMask = 15;
    VkPipelineColorBlendStateCreateInfo blend = {.sType = VK_STRUCTURE_TYPE_PIPELINE_COLOR_BLEND_STATE_CREATE_INFO,
        .attachmentCount = pass->colors, .pAttachments = pass->colors ? targets : NULL};
    VkGraphicsPipelineCreateInfo info = {.sType = VK_STRUCTURE_TYPE_GRAPHICS_PIPELINE_CREATE_INFO,
        .stageCount = 2, .pStages = stages, .pVertexInputState = &input, .pInputAssemblyState = &assembly,
        .pViewportState = &viewport, .pRasterizationState = &raster, .pMultisampleState = &samples,
        .pDepthStencilState = &depth, .pColorBlendState = &blend, .pDynamicState = &dynamic,
        .layout = p->layout, .renderPass = pass->handle};
    VK(vkCreateGraphicsPipelines(device, VK_NULL_HANDLE, 1, &info, NULL, &p->handle));
}

static void bindPipeline(Pipeline *p, const Pass *pass) {
    REQUIRE(p->layout);
    if (pass) {
        REQUIRE(p->point == VK_PIPELINE_BIND_POINT_GRAPHICS && pass->colors == p->info->targets);
        REQUIRE((pass->count > pass->colors) == ((p->info->depth & 1) != 0));
        for (uint32_t i = 0; i < pass->colors; ++i) REQUIRE(pass->targets[i]->format == format(p->info->format));
        if (!p->handle) graphics(p, pass);
    } else {
        REQUIRE(p->point == VK_PIPELINE_BIND_POINT_COMPUTE);
        if (!p->handle) {
            VkComputePipelineCreateInfo info = {.sType = VK_STRUCTURE_TYPE_COMPUTE_PIPELINE_CREATE_INFO,
                .layout = p->layout, .stage = {.sType = VK_STRUCTURE_TYPE_PIPELINE_SHADER_STAGE_CREATE_INFO,
                    .stage = VK_SHADER_STAGE_COMPUTE_BIT, .module = p->shader, .pName = p->info->entry}};
            VK(vkCreateComputePipelines(device, VK_NULL_HANDLE, 1, &info, NULL, &p->handle));
        }
    }
    vkCmdBindPipeline(cmd, p->point, p->handle);
}

static void copyTexture(const uint32_t *w) {
    Buffer *b = &get(w[0], BUFFER)->buffer;
    Image *img = &get(w[1], TEXTURE)->image;
    // Vulkan expresses row length in texels, KGPU in bytes. The final
    // row only consumes the requested width, even with a padded pitch.
    uint32_t bytes;
    switch (img->format) {
    case VK_FORMAT_R8G8B8A8_UNORM: case VK_FORMAT_R8G8B8A8_SRGB: bytes = 4; break;
    case VK_FORMAT_R16G16B16A16_SFLOAT: bytes = 8; break;
    case VK_FORMAT_R32G32B32A32_SFLOAT: bytes = 16; break;
    default: REQUIRE(0); return;
    }
    REQUIRE(w[3] && w[3] <= img->size.width && w[4] && w[4] <= img->size.height);
    REQUIRE(w[2] % 256 == 0 && w[2] >= w[3] * bytes);
    REQUIRE((uint64_t)(w[4] - 1) * w[2] + w[3] * bytes <= b->size);
    transition(img, VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL);
    VkBufferImageCopy copy = {.bufferRowLength = w[4] == 1 ? 0 : w[2] / bytes, .bufferImageHeight = w[4],
        .imageSubresource = {.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT, .layerCount = 1},
        .imageExtent = {w[3], w[4], 1}};
    vkCmdCopyBufferToImage(cmd, b->handle, img->handle, img->layout, 1, &copy);
    if (img->usage & VK_IMAGE_USAGE_SAMPLED_BIT) {
        transition(img, sampledLayout(img));
    } else {
        // A subsequent upload may overwrite the source of this copy.
        vkCmdPipelineBarrier(cmd, VK_PIPELINE_STAGE_TRANSFER_BIT, VK_PIPELINE_STAGE_TRANSFER_BIT,
                             0, 0, NULL, 0, NULL, 0, NULL);
    }
}

static void dispatch(const uint32_t *w) {
    for (unsigned i = 0; i < 3; ++i) REQUIRE(w[i] <= limits.maxComputeWorkGroupCount[i]);
    vkCmdDispatch(cmd, w[0], w[1], w[2]);
    // The next consumer may be another dispatch, an indirect argument,
    // instance vertex fetch, or a transfer into a sampled image.
    VkMemoryBarrier barrier = {.sType = VK_STRUCTURE_TYPE_MEMORY_BARRIER,
        .srcAccessMask = VK_ACCESS_SHADER_WRITE_BIT, .dstAccessMask = VK_ACCESS_MEMORY_READ_BIT | VK_ACCESS_MEMORY_WRITE_BIT};
    vkCmdPipelineBarrier(cmd, VK_PIPELINE_STAGE_COMPUTE_SHADER_BIT, VK_PIPELINE_STAGE_ALL_COMMANDS_BIT,
                         0, 1, &barrier, 0, NULL, 0, NULL);
}

// Snapshot indirect data after each render pass, before another dispatch
// can reuse the argument buffer. Feedback streams also record draw ranges.
typedef struct { VkBuffer buffer; uint32_t offset, bytes; } Indirect;
static Indirect draws[MAX_COMMANDS];

// Use this recording's command bound, so a queue of small frames does
// not need three maximum-size argument buffers. Grow only retired slots.
static void reserveArguments(Submission *slot, uint32_t commandCount) {
    REQUIRE(commandCount <= MAX_COMMANDS);
    uint32_t bytes = commandCount*ARG_BYTES + FEEDBACK_BYTES;
    if (bytes > slot->counts.size) {
        if (slot->counts.handle) freeBuffer(slot->counts);
        slot->counts = makeBuffer(bytes, VK_BUFFER_USAGE_TRANSFER_DST_BIT);
    }
}

static void endRender(Pass *pass, uint32_t first, uint32_t end, Buffer counts) {
    vkCmdEndRenderPass(cmd);
    for (uint32_t i = 0; i < pass->count; ++i) {
        Image *img = pass->targets[i];
        if (img->usage & VK_IMAGE_USAGE_SAMPLED_BIT) transition(img, sampledLayout(img));
    }
    REQUIRE(end <= (counts.size - FEEDBACK_BYTES) / (feedback ? ARG_BYTES : 4));
    for (uint32_t i = first; i < end; ++i) {
        VkBufferCopy copy = feedback
            ? (VkBufferCopy){.srcOffset = draws[i].offset, .dstOffset = i*ARG_BYTES, .size = draws[i].bytes}
            : (VkBufferCopy){.srcOffset = draws[i].offset + 4, .dstOffset = i*4, .size = 4};
        vkCmdCopyBuffer(cmd, draws[i].buffer, counts.handle, 1, &copy);
        // Pad a plain draw here so the next recording can reuse draws[].
        if (feedback && draws[i].bytes < ARG_BYTES)
            vkCmdFillBuffer(cmd, counts.handle, i*ARG_BYTES + draws[i].bytes, 4, 0);
    }
    // Finish reads of vertex, index and indirect data before compute reuses it.
    vkCmdPipelineBarrier(cmd, VK_PIPELINE_STAGE_TRANSFER_BIT | VK_PIPELINE_STAGE_ALL_GRAPHICS_BIT,
                         VK_PIPELINE_STAGE_COMPUTE_SHADER_BIT, 0, 0, NULL, 0, NULL, 0, NULL);
}

static void submit(Submission *slot) {
    Buffer counts = slot->counts;
    if (feedback) {
        VkBufferCopy copy = {.dstOffset = counts.size - FEEDBACK_BYTES, .size = FEEDBACK_BYTES};
        vkCmdCopyBuffer(cmd, feedback, counts.handle, 1, &copy);
    }
    transition(&surface, VK_IMAGE_LAYOUT_TRANSFER_SRC_OPTIMAL);
    VkBufferImageCopy copy = {.imageSubresource = {.aspectMask = VK_IMAGE_ASPECT_COLOR_BIT, .layerCount = 1},
        .imageExtent = {surface.size.width, surface.size.height, 1}};
    vkCmdCopyImageToBuffer(cmd, surface.handle, surface.layout, slot->pixels.handle, 1, &copy);
    VkMemoryBarrier host = {.sType = VK_STRUCTURE_TYPE_MEMORY_BARRIER,
        .srcAccessMask = VK_ACCESS_TRANSFER_WRITE_BIT, .dstAccessMask = VK_ACCESS_HOST_READ_BIT};
    vkCmdPipelineBarrier(cmd, VK_PIPELINE_STAGE_TRANSFER_BIT, VK_PIPELINE_STAGE_HOST_BIT,
                         0, 1, &host, 0, NULL, 0, NULL);
    VK(vkEndCommandBuffer(cmd));
    VkSubmitInfo info = {.sType = VK_STRUCTURE_TYPE_SUBMIT_INFO, .commandBufferCount = 1, .pCommandBuffers = &cmd};
    VK(vkQueueSubmit(queue, 1, &info, slot->done));
}

static void replay(Submission *slot, const uint32_t *frame, int live, int queued) {
    REQUIRE(frame[9] <= frame[2] - 96);
    cmd = slot->command;
    slot->id = frame[4];
    VK(vkResetCommandBuffer(cmd, 0));
    reserveArguments(slot, frame[7]);
    VkCommandBufferBeginInfo begin = {.sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_BEGIN_INFO,
        .flags = VK_COMMAND_BUFFER_USAGE_ONE_TIME_SUBMIT_BIT};
    VK(vkBeginCommandBuffer(cmd, &begin));
    if (queued) {
        // Serialize the shared graph on the device, including feedback and
        // indirect copies that must finish before the next shader writes.
        VkMemoryBarrier prior = {.sType = VK_STRUCTURE_TYPE_MEMORY_BARRIER,
            .srcAccessMask = VK_ACCESS_MEMORY_WRITE_BIT,
            .dstAccessMask = VK_ACCESS_MEMORY_READ_BIT | VK_ACCESS_MEMORY_WRITE_BIT};
        vkCmdPipelineBarrier(cmd, VK_PIPELINE_STAGE_ALL_COMMANDS_BIT, VK_PIPELINE_STAGE_ALL_COMMANDS_BIT,
                             0, 1, &prior, 0, NULL, 0, NULL);
    }
    if (timestampPool) {
        REQUIRE(frame[12] <= (MAX_TIMESTAMPS - 2) / 2);
        vkCmdResetQueryPool(cmd, timestampPool, slot->queryBase, 2 + 2*frame[12]);
        slot->queryCount = 1;
        vkCmdWriteTimestamp(cmd, queued ? VK_PIPELINE_STAGE_BOTTOM_OF_PIPE_BIT : VK_PIPELINE_STAGE_TOP_OF_PIPE_BIT,
                            timestampPool, slot->queryBase);
    }
    Pass *passes = NULL, *active = NULL;
    Pipeline *pipeline = NULL;
    uint32_t first = 0, drawCount = 0;
    int submitted = 0;
    surfaceId = 0;
    uint32_t end = 96 + frame[9];
    for (uint32_t pos = 96; pos < end;) {
        REQUIRE(end - pos >= 8);
        const uint32_t *record = frame + pos/4;
        uint32_t op = record[0], size = record[1];
        REQUIRE(size >= 8 && size % 8 == 0 && size <= end - pos);
        const uint32_t *w = record + 2;
        pos += size;
        switch (op) {
        case BUFFER: case SHADER: case PIPELINE: case GROUP: case VIEW: case TEXTURE: case SAMPLER:
            createResource(op, w, frame);
            break;
        case SURFACE:
            surfaceId = w[0];
            break;
        case 48: {
            Buffer *b = &get(w[0], BUFFER)->buffer;
            upload(b, w[1], bulk(frame, w[2], w[3]), w[3], queued);
            break;
        }
        case 50:
            copyTexture(w);
            break;
        case 38:
            timestamp(slot);
            active = NULL;
            break;
        case 32:
            timestamp(slot);
            active = passes = beginPass(frame, w, passes);
            first = drawCount;
            break;
        case 33:
            pipeline = &get(w[0], PIPELINE)->pipeline;
            bindPipeline(pipeline, active);
            break;
        case 34: {
            Group *group = &get(w[1], GROUP)->group;
            REQUIRE(pipeline && !w[0] && !w[2]);
            vkCmdBindDescriptorSets(cmd, pipeline->point, pipeline->layout, 0, 1, &group->set, 0, NULL);
            break;
        }
        case 35: {
            Buffer *b = &get(w[1], BUFFER)->buffer;
            VkDeviceSize offset = w[2];
            REQUIRE(pipeline && (w[0] == 0 || (w[0] == 1 && (pipeline->info->flags & 4))));
            REQUIRE(offset < b->size && w[3] <= b->size - offset);
            vkCmdBindVertexBuffers(cmd, w[0], 1, &b->handle, &offset);
            break;
        }
        case 36:
            vkCmdDraw(cmd, w[0], w[1], w[2], w[3]);
            break;
        case 41: {
            Buffer *b = &get(w[0], BUFFER)->buffer;
            uint32_t bytes = w[1] ? 4 : 2;
            REQUIRE(w[1] <= 1 && w[2] % bytes == 0 && w[3] % bytes == 0);
            REQUIRE(w[2] < b->size && w[3] <= b->size - w[2]);
            vkCmdBindIndexBuffer(cmd, b->handle, w[2], w[1] ? VK_INDEX_TYPE_UINT32 : VK_INDEX_TYPE_UINT16);
            break;
        }
        case 42: {
            int32_t base;
            memcpy(&base, &w[3], sizeof(base));
            vkCmdDrawIndexed(cmd, w[0], w[1], w[2], base, w[4]);
            break;
        }
        case 43: case 44: {
            Buffer *b = &get(w[0], BUFFER)->buffer;
            uint32_t bytes = op == 43 ? sizeof(VkDrawIndirectCommand) : sizeof(VkDrawIndexedIndirectCommand);
            REQUIRE(drawCount < MAX_COMMANDS && w[1] <= b->size && bytes <= b->size - w[1]);
            if (op == 43) vkCmdDrawIndirect(cmd, b->handle, w[1], 1, bytes);
            else vkCmdDrawIndexedIndirect(cmd, b->handle, w[1], 1, bytes);
            draws[drawCount++] = (Indirect){b->handle, w[1], bytes};
            break;
        }
        case 39:
            dispatch(w);
            break;
        case 37:
            if (active) endRender(active, first, drawCount, slot->counts);
            timestamp(slot);
            active = NULL;
            pipeline = NULL;
            break;
        case 40:
            REQUIRE(pos == end && surfaceId && (!live || feedback));
            timestamp(slot);
            if (timestampPool) REQUIRE(slot->queryCount == 2 + 2*frame[12]);
            slot->drawCount = drawCount;
            slot->passes = passes;
            submit(slot);
            submitted = 1;
            break;
        default:
            fprintf(stderr, "Unsupported KGPU opcode %u\n", op);
            exit(1);
        }
    }
    REQUIRE(submitted);
}

static void writePixels(const char *name, Buffer pixels) {
    FILE *file = fopen(name, "wb");
    REQUIRE(file && fwrite(pixels.mapped, pixels.size, 1, file) == 1 && fclose(file) == 0);
}

// Only wait for the oldest submission, when the ring fills or input ends.
// The fence covers its timestamp range, pass objects and both readbacks.
static uint32_t retire(Submission *slot, FILE *indirect, int live) {
    VkResult state = vkGetFenceStatus(device, slot->done);
    if (state == VK_NOT_READY) VK(vkWaitForFences(device, 1, &slot->done, VK_TRUE, UINT64_MAX));
    else VK(state);
    VK(vkResetFences(device, 1, &slot->done));
    if (timestampPool) readTimestamps(slot);
    Buffer counts = slot->counts;
    uint32_t drawCount = slot->drawCount;
    if (feedback) {
        // arguments.bin uses five little-endian words per draw. A plain
        // draw has four words and a zero tail. The second word is always
        // instanceCount, so compact in place for the original count file.
        uint32_t *words = (uint32_t *)counts.mapped;
        REQUIRE(fwrite(words, ARG_BYTES, drawCount, argumentsFile) == drawCount);
        for (uint32_t i = 0; i < drawCount; ++i) words[i] = words[5*i + 1];
        const uint8_t *reply = counts.mapped + counts.size - FEEDBACK_BYTES;
        REQUIRE(fwrite(reply, 1, FEEDBACK_BYTES, feedbackFile) == FEEDBACK_BYTES);
        if (live) {
            REQUIRE(fwrite(reply, 1, FEEDBACK_BYTES, stdout) == FEEDBACK_BYTES);
            REQUIRE(fflush(stdout) == 0);
        }
    }
    REQUIRE(fwrite(counts.mapped, 4, drawCount, indirect) == drawCount);
    if (slot->id == 1) writePixels("first.rgba", slot->pixels);
    Pass *passes = slot->passes;
    while (passes) {
        Pass *next = passes->next;
        vkDestroyFramebuffer(device, passes->framebuffer, NULL);
        vkDestroyRenderPass(device, passes->handle, NULL);
        free(passes);
        passes = next;
    }
    slot->passes = NULL;
    return state == VK_NOT_READY;
}

static void shutdownPlayer(uint32_t depth) {
    vkDestroyCommandPool(device, commands, NULL);
    for (uint32_t i = 0; i < depth; ++i) {
        vkDestroyFence(device, ring[i].done, NULL);
        freeBuffer(ring[i].counts);
        freeBuffer(ring[i].pixels);
    }
    for (uint32_t i = 1; i < MAX_SLOTS; ++i) {
        Resource *r = &resources[i];
        if (r->kind == GROUP) vkDestroyDescriptorPool(device, r->group.pool, NULL);
    }
    for (uint32_t i = 1; i < MAX_SLOTS; ++i) {
        Resource *r = &resources[i];
        switch (r->kind) {
        case PIPELINE:
            vkDestroyPipeline(device, r->pipeline.handle, NULL);
            vkDestroyPipelineLayout(device, r->pipeline.layout, NULL);
            vkDestroyDescriptorSetLayout(device, r->pipeline.bindings, NULL);
            break;
        case BUFFER: freeBuffer(r->buffer); break;
        case SHADER: vkDestroyShaderModule(device, r->shader, NULL); break;
        case TEXTURE: freeImage(r->image); break;
        case SAMPLER: vkDestroySampler(device, r->sampler, NULL); break;
        }
    }
    freeImage(surface);
    vkDestroyDevice(device, NULL);
    vkDestroyInstance(instance, NULL);
}

// Both transports carry complete Kuda-validated KGPU frames. EOF is
// permitted only between frames. Keep a short header or payload from
// causing a submission or returning a previous frame's feedback.
static uint32_t *readFrame(FILE *input, uint32_t id) {
    uint32_t header[24];
    size_t n = fread(header, 1, sizeof(header), input);
    if (!n && feof(input) && !ferror(input)) return NULL;
    REQUIRE(n == sizeof(header) && id <= 256);
    REQUIRE(header[0] == 0x5550474b && header[1] == 0x00600002 && header[4] == id);
    REQUIRE(header[2] >= n && header[2] <= 67108864 && header[2] % 16 == 0);
    uint32_t *frame = malloc(header[2]);
    REQUIRE(frame);
    memcpy(frame, header, n);
    REQUIRE(fread(frame + 24, 1, header[2] - n, input) == header[2] - n);
    return frame;
}

int main(int argc, char **argv) {
    const uint32_t endian = 1;
    REQUIRE(*(const uint8_t *)&endian);
    int queued = argc > 1 && !strcmp(argv[1], "--live-queue");
    int live = queued || (argc > 1 && !strcmp(argv[1], "--live"));
    uint32_t depth = queued ? QUEUE_DEPTH : 1;
    if (live) {
        ++argv;
        --argc;
    }
    if (argc < 2 || argc > 4) {
        fprintf(stderr, "usage: player [--live|--live-queue] SIDE [DEVICE-INDEX|auto [RAW-TIMESTAMPS]]\n");
        return 2;
    }
    char *end;
    unsigned long side = strtoul(argv[1], &end, 10);
    REQUIRE(!*end && side > 0 && side <= 2048);
    uint32_t requested = UINT32_MAX;
    if (argc >= 3 && strcmp(argv[2], "auto")) {
        unsigned long index = strtoul(argv[2], &end, 10);
        REQUIRE(argv[2][0] >= '0' && argv[2][0] <= '9' && !*end && index < UINT32_MAX);
        requested = (uint32_t)index;
    }
#ifdef _WIN32
    if (live) {
        REQUIRE(_setmode(_fileno(stdin), _O_BINARY) != -1);
        REQUIRE(_setmode(_fileno(stdout), _O_BINARY) != -1);
    }
#endif
    // In live mode the first frame also signals that Kuda has finished
    // writing the pipeline table and translating the submitted shaders.
    FILE *log = live ? stderr : stdout;
    FILE *frames = live ? stdin : fopen("frames.bin", "rb");
    REQUIRE(frames);
    uint32_t *frame = readFrame(frames, 1);
    REQUIRE(frame);
    FILE *specs = fopen("pipelines.bin", "rb");
    REQUIRE(specs);
    size_t n = fread(table + 1, 1, 64*sizeof(PipelineInfo), specs);
    REQUIRE(n && n % sizeof(PipelineInfo) == 0 && fgetc(specs) == EOF && !ferror(specs));
    fclose(specs);
    for (size_t i = 1; i <= n/sizeof(PipelineInfo); ++i) {
        REQUIRE(table[i].id == i && memchr(table[i].entry, 0, sizeof(table[i].entry)));
    }
    init(requested, log);
    if (argc == 4) openTimestamps(argv[3], depth);
    FILE *indirect = fopen("indirect.bin", "wb");
    REQUIRE(indirect);
    surface = makeImage(side, side, format(0), VK_IMAGE_USAGE_COLOR_ATTACHMENT_BIT | VK_IMAGE_USAGE_TRANSFER_SRC_BIT);
    for (uint32_t i = 0; i < depth; ++i) initSlot(&ring[i], i, side);
    uint32_t frameCount = 0, completed = 0, waits = 0;
    while (frame) {
        replay(&ring[frameCount % depth], frame, live, queued);
        free(frame);
        ++frameCount;
        if (frameCount - completed == depth) {
            waits += retire(&ring[completed++ % depth], indirect, live);
        }
        frame = readFrame(frames, frameCount + 1);
    }
    if (queued) fprintf(log, "Vulkan queue peak %u submissions, %u full-ring waits, %u replies at EOF\n",
                        frameCount < depth ? frameCount : depth, waits, frameCount - completed);
    while (completed < frameCount) retire(&ring[completed++ % depth], indirect, live);
    REQUIRE(fclose(indirect) == 0);
    if (feedbackFile) REQUIRE(fclose(feedbackFile) == 0);
    if (argumentsFile) REQUIRE(fclose(argumentsFile) == 0);
    fclose(frames);
    writePixels("last.rgba", ring[(frameCount - 1) % depth].pixels);
    if (timestampPool) vkDestroyQueryPool(device, timestampPool, NULL);
    if (timestamps) REQUIRE(fclose(timestamps) == 0);
    shutdownPlayer(depth);
    fprintf(log, "Vulkan %s %u frames at %lux%lu\n", live ? "streamed" : "replayed", frameCount, side, side);
    return 0;
}
