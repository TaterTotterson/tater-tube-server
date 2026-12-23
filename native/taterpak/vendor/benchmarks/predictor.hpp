#pragma once

// Local experiment. The range decoder and encoder must use identical math.
#include "graphics.hpp"
#include "wide.hpp"
#include "machine.hpp"
#include <type_traits>
#include <memory>
#include <algorithm>
#include <array>
#include <cassert>
#include <cmath>
#include <cstdint>
#include <cstring>
#include <stdexcept>
#include <vector>

namespace tatercrunch {
using namespace std;
using Bytes = vector<uint8_t>;
// Combine the local predictors with a small ReLU network and contextual linear terms.
struct Model {
    Vec input[8]{}, w[8 + 256 + 256 + 128 + 2]{};
    float out[8]{};
    Model() {
        uint32_t s = 19;
        for (Vec &v : input)
            for (float &x : v) {
                s = s * 1664525 + 1013904223;
                x = (int(s >> 24) - 128) / 1024.f;
            }
    }
    struct Prediction {
        Vec *a, *b, *c, *d, *e;
        float h[8];
        uint32_t prob;
    };
    template <class Extension = NeuralExtension>
    Prediction predict(const Vec &x, int bit, int prev, int prefix, int strength, int region,
                       float adjustment = 0, Extension *extra = nullptr) {
        Prediction p{
            w + bit, w + 8 + prev, w + 264 + prefix, w + 520 + strength, w + 648 + region, {}, 0};
        float y = dot(*p.a, x) + dot(*p.b, x) + dot(*p.c, x) + dot(*p.d, x) + dot(*p.e, x);
        for (int i = 0; i < 8; i++) {
            float activation = dot(input[i], x);
            if (extra)
                activation = extra->activate(i, activation);
            p.h[i] = clamp(activation, 0.f, 6.f);
            y += out[i] * p.h[i];
        }
        y += adjustment;
        if (extra)
            y += extra->score(x, p.h);
        p.prob = sigmoid[int(clamp(y, -16.f, 16.f) * 512) + 8192];
        return p;
    }
    template <class Extension = NeuralExtension>
    void update(const Prediction &p, const Vec &x, int bit, Extension *extra = nullptr) {
        float e = bit - p.prob * (1.f / 65536.f);
        if (extra)
            extra->learn(x, bit, e);
        add(*p.a, x, .00045f * e);
        add(*p.b, x, .002f * e);
        add(*p.c, x, .0008f * e);
        add(*p.d, x, .0015f * e);
        add(*p.e, x, .0003f * e);
        for (int i = 0; i < 8; i++) {
            if (p.h[i] > 0 && p.h[i] < 6) {
                const float gradient = .0005f * e * out[i];
                add(input[i], x, gradient);
                if (extra)
                    extra->adjust_hidden(i, gradient);
            }
            out[i] += .0006f * e * p.h[i];
        }
    }
};
// Counts and matches start empty at each ROM boundary.
struct Context {
    // 0..255 and 256..65791 use exact contexts. Higher orders use tagged hashes.
    vector<uint32_t> counts = vector<uint32_t>((1 << 21) + 65792);
    vector<int> last = vector<int>(1 << 17, -1);
    int match = -1, len = 0;
    uint32_t key[14];
    void setup(const uint8_t *p, int i) {
        uint32_t h = 0;
        for (int j = 1; j <= 12; j++) {
            h = h * 317 + p[-j] + 1;
            if (j <= 4)
                key[j] = h;
            if (j == 6)
                key[5] = h;
            if (j == 12)
                key[6] = h;
        }
        key[7] = p[-2];
        key[8] = p[-8];
        key[9] = p[-16];
        key[10] = (p[-8] << 8) + p[-1];
        key[11] = (p[-16] << 8) + p[-1];
        key[12] = (p[-4] << 8) + p[-2];
        int loc = mix(key[3]) & ((1 << 17) - 1);
        if (!len && i >= 4 && last[loc] >= 4 && !memcmp(p - 4, p - i + last[loc] - 4, 4)) {
            match = last[loc];
            len = 4;
        }
        last[loc] = i;
        key[1] = p[-1];
        key[13] = (p[-24] << 8) + p[-8];
        for (int j = 2; j < 14; j++)
            key[j] = mix(key[j] + 0x9e3779b9u * j);
    }
};
// Both ends learn from every bit in coding order, including bits supplied by the dictionary.
template <bool decode, unsigned inputs = 16>
void process(Model &m, Bytes &raw, Bytes &packed, chr::Mode mode = chr::Mode::Original,
             bool cpu = false, bool structured = false, const Bytes *copied = nullptr,
             Bytes *costs = nullptr, const chr::Layout *page = nullptr, bool words = false,
             Machine machine = General) {
    if (costs)
        costs->resize(raw.size());
    assert(!copied || copied->size() == raw.size());
    uint32_t lo = 0, hi = ~0u, code = 0;
    size_t pos = 0;
    if constexpr (decode)
        for (int k = 0; k < 4; k++)
            code = code * 256 + packed.at(pos++);
    // The stored Model stays compatible with the dictionary and the original streams.
    static_assert(inputs == 16 || inputs == 32 || inputs == 64);
    constexpr bool widened = inputs > 16;
    using Extension = conditional_t<inputs == 64, WideExtension, NeuralExtension>;
    unique_ptr<Extension> extra;
    if constexpr (widened)
        extra = make_unique<Extension>();
    Context ctx;
    chr::Span graphics, program;
    cpu6502::History instructions;
    tables::Model data;
    chr::TileHistory tile;
    // Full direct tables avoid collisions between spatial and byte contexts.
    vector<uint32_t> spatial;
    uint8_t reordered[16]{};
    Bytes padded(raw.size() + 24);
    auto *start = padded.data() + 24;
    for (int i = 0; i < int(raw.size()); i++) {
        auto *p = start + i;
        const size_t before = decode ? pos : packed.size();
        const bool known = copied && (*copied)[i];
        if (i == (page ? 0 : 16) && (cpu || structured || mode != chr::Mode::Original)) {
            const auto layout = page ? *page : chr::layout(start, raw.size());
            if (cpu || structured)
                program = layout.program;
            if (mode != chr::Mode::Original)
                graphics = layout.tiles;
            if (graphics.size())
                spatial.resize(chr::context_count * chr::table_size);
        }
        const bool in_tile = graphics.contains(i);
        const int offset = in_tile ? (size_t(i) - graphics.begin) & 15 : 0;
        uint8_t source = 0;
        if constexpr (!decode) {
            source = raw[i];
            if (in_tile && mode == chr::Mode::Pixels) {
                if (offset == 0) {
                    memcpy(reordered, &raw[i], 16);
                    chr::reorder<false>(reordered);
                }
                source = reordered[offset];
            }
        }
        ctx.setup(p, i);
        if (machine != General)
            machine_context(machine, ctx.key, p, i);
        if (words) {
            // Aligned MIPS words. At lane zero only the preceding opcode is
            // available. Later lanes can condition on the current opcode.
            const int lane = i & 3;
            const unsigned previous = p[-4 - lane] >> 2;
            const unsigned opcode = lane ? p[-lane] >> 2 : previous;
            const unsigned context = (lane << 6) | opcode;
            ctx.key[7] = mix(0x214dd311u + 256 * lane + p[-4]);
            ctx.key[10] = mix(0xd0eaf913u + 256 * context + p[-4]);
            ctx.key[11] = mix(0x437db6d1u + 256 * context + p[-1]);
            ctx.key[12] = mix(0xb674ccafu + 256 * context + previous);
            ctx.key[13] = mix(0x4ec93d5bu + 256 * p[-8] + p[-4]);
        }
        const bool in_program = program.contains(i);
        const bool cpu_active = in_program && cpu && instructions.active();
        const bool use_data =
            structured && in_program && data.prepare(p, size_t(i) - program.begin);
        if (cpu_active) {
            const auto keys = instructions.keys(p[-1]);
            for (unsigned k = 0; k < keys.size(); ++k)
                ctx.key[7 + k] = mix(keys[k] + 0xb5297a4du * (k + 1));
        }
        // A heuristic for graphics data. The low PRG count need not describe the whole file.
        int region = in_tile || (i >= 16 && i >= 16 + start[4] * 16384);
        if constexpr (widened)
            extra->setup(p, cpu_active, instructions, in_tile, offset);
        int pre = 1, mlen = ctx.len;
        int matched = mlen ? start[ctx.match] : 0;
#ifdef TATERPAK_STRICT_MATH
        float gain = unsigned(mlen) < strict_math::gains.size() ? strict_math::gains[mlen] : 10.f;
#else
        float gain = mlen ? min(10.f, 2.f + logf(float(mlen))) : 0;
#endif
        for (int b = 7; b >= 0; b--) {
            uint32_t *addr[14];
            uint32_t states[14];
            Vec x{};
            int order = 0;
            uint32_t keys[chr::context_count];
            if (in_tile)
                tile.prepare(mode, offset, b, keys);
            for (int j = 0; j < 14; j++) {
                // Keep short byte histories and the 2/8/16-byte strides.
                // The other slots share the original mixer's learned weights.
                if (in_tile && (j == 5 || j == 6 || j >= 10)) {
                    const int k = j >= 10 ? j - 8 : j - 5;
                    addr[j] = &spatial[k * chr::table_size + keys[k]];
                    states[j] = *addr[j];
                    x[j] = logit[uint16_t(states[j])];
                    continue;
                }
                uint32_t hash = j > 1 ? ctx.key[j] ^ (pre * 0x9e3779b9u) : 0u;
                uint32_t ix = j == 0   ? pre
                              : j == 1 ? 256 + 256 * ctx.key[1] + pre
                                       : 65792 + (hash & ((1 << 21) - 1));
                addr[j] = ctx.counts.data() + ix;
                uint32_t tag = (hash & 0xffff0000u);
                uint32_t v = *addr[j];
                if ((v & 0xffff0000u) != tag)
                    v = tag;
                states[j] = v;
                x[j] = logit[uint16_t(v)];
                if (j <= 6 && uint16_t(v))
                    order = j;
            }
            x[14] = mlen ? ((matched >> b) & 1 ? gain : -gain) : 0;
            x[15] = 1.f;
            int strength = order + (mlen ? 8 : 0) + (region ? 16 : 0) +
                           32 * ((i & 7) == 0 ? 1 : (p[-1] == 0 ? 2 : (p[-1] == 255 ? 3 : 0)));
            const int group = order + (mlen ? 8 : 0) + (cpu_active ? 16 : 0);
            const float adjustment = use_data ? data.predict(b, pre, group, logit) : 0;
            if constexpr (widened)
                extra->prepare(p, b, pre, strength, group, i, region, use_data ? &data : nullptr);
            auto prediction =
                m.predict(x, b, p[-1], pre, strength, region, adjustment, extra.get());
            uint32_t mid = lo + uint32_t((uint64_t(hi - lo) * prediction.prob) >> 16);
            // References supply bytes in coding order (including pixel reordering).
            // They bypass range coding but still update every predictor in lockstep.
            int y;
            if constexpr (decode)
                y = known ? (raw[i] >> b) & 1 : int(code <= mid);
            else
                y = (source >> b) & 1;
            if (in_tile)
                tile.observe(y);
            if (!known) {
                if (y)
                    hi = mid;
                else
                    lo = mid + 1;
                while ((hi >> 24) == (lo >> 24)) {
                    if constexpr (decode)
                        code = code * 256 + packed.at(pos++);
                    else
                        packed.push_back(uint8_t(lo >> 24));
                    lo <<= 8;
                    hi = (hi << 8) | 255;
                }
            }
            m.update(prediction, x, y, extra.get());
            if (use_data)
                data.observe(b, group, y, prediction.prob);
            for (int j = 0; j < 14; j++) {
                uint32_t v = states[j];
                *addr[j] = (v & 0xffff0000u) | update_counts(uint16_t(v), y);
            }
            if (y != ((matched >> b) & 1))
                mlen = 0;
            pre = pre * 2 + y;
        }
        // Bytes emitted per position approximate the cost of a candidate span.
        // Boundaries can shift when skipping ranges. Actual sizes decide the winner.
        if (costs)
            (*costs)[i] = uint8_t((decode ? pos : packed.size()) - before);
        // History must follow the actual coded sequence, including reordered pixels.
        *p = uint8_t(pre);
        if (in_program && cpu)
            instructions.observe(*p);
        if constexpr (decode)
            raw[i] = *p;
        ctx.len = mlen ? mlen + 1 : 0;
        ctx.match++;
    }
    if constexpr (decode) {
        if (pos != packed.size())
            throw runtime_error("Unexpected bytes after neural stream");
        // Keep history in coding order until decoding is complete.
        if (mode == chr::Mode::Pixels)
            for (size_t i = graphics.begin; i < graphics.end; i += 16)
                chr::reorder<true>(&raw[i]);
    } else
        for (int k = 0; k < 4; k++) {
            packed.push_back(uint8_t(lo >> 24));
            lo <<= 8;
        }
}
} // namespace tatercrunch
