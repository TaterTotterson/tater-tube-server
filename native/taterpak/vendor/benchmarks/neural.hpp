#pragma once

#include "cpu6502.hpp"
#include "tables.hpp"
#include <algorithm>
#include <array>
#include <cmath>
#include <cstdint>
#include <vector>
#ifdef TATERPAK_STRICT_MATH
#include "strict_math.hpp"
#endif
#if defined(__aarch64__) && defined(__ARM_NEON) && !defined(TATERCRUNCH_SCALAR)
#include <arm_neon.h>
#endif

namespace tatercrunch {
using namespace std;
using Vec = array<float, 16>;
inline float logit[65536];
inline uint32_t sigmoid[16385];
// Probabilities are rounded to 16 bits for the range coder.
inline void init() {
#ifdef TATERPAK_STRICT_MATH
    for (int k = 0; k < 65536; k++)
        logit[k] = strict_math::logarithm(((k & 255) + .22f) / ((k >> 8) + .22f));
    for (int k = 0; k <= 16384; k++)
        sigmoid[k] = strict_math::probability(k);
    strict_math::init_gains();
#else
    for (int k = 0; k < 65536; k++)
        logit[k] = logf(((k & 255) + .22f) / ((k >> 8) + .22f));
    for (int k = 0; k <= 16384; k++)
        sigmoid[k] = clamp<int>(int(65536.0 / (1.0 + exp((8192 - k) / 512.0)) + .5), 1, 65535);
#endif
}
inline float dot(const Vec &a, const Vec &b) {
#if defined(__aarch64__) && defined(__ARM_NEON) && !defined(TATERCRUNCH_SCALAR)
    // Keep the scalar grouping exactly. Even a differently rounded sum can
    // desynchronize the range decoder. Compile with -ffp-contract=off.
    float32x4_t lanes = vdupq_n_f32(0.f);
    for (int j = 0; j < 16; j += 4) {
        auto product = vmulq_f32(vld1q_f32(&a[j]), vld1q_f32(&b[j]));
        lanes = vaddq_f32(lanes, product);
    }
    return vaddvq_f32(lanes);
#else
    float d[4] = {};
    for (int j = 0; j < 16; j++)
        d[j % 4] += a[j] * b[j];
    return (d[0] + d[1]) + (d[2] + d[3]);
#endif
}
inline void add(Vec &a, const Vec &x, float e) {
#if defined(__aarch64__) && defined(__ARM_NEON) && !defined(TATERCRUNCH_SCALAR)
    for (int j = 0; j < 16; j += 4) {
        auto change = vmulq_n_f32(vld1q_f32(&x[j]), e);
        vst1q_f32(&a[j], vaddq_f32(vld1q_f32(&a[j]), change));
    }
#else
    for (int j = 0; j < 16; j++)
        a[j] += e * x[j];
#endif
}
inline uint32_t mix(uint32_t a) {
    a ^= a >> 16;
    a *= 0x7feb352du;
    a ^= a >> 15;
    a *= 0x846ca68bu;
    return a ^ (a >> 16);
}

// Double the inputs to the eight ReLU units without changing the serialized
// starting weights. Each game learns this entire extension from zero.
struct NeuralExtension {
    Vec hidden[8]{};
    Vec values{};

    // Contexts for the extra inputs, the original inputs, and the readout.
    // Use disjoint weight rows even when two contexts have the same index.
    static constexpr int roles = 1 + cpu6502::Count + 2; // other, CPU, two tile halves
    Vec previous[256]{}, prefix[256]{}, strength[128]{}, group[32]{};
    Vec role_bit[roles][8]{}, by_bit[8]{};
    Vec original_bit[roles][8]{}, original_group[roles][32]{};
    Vec alignment[16][32]{}, byte_prefix[8][256]{}, bit_group[8][32]{}, high_pair[256]{};
    Vec output_bit[roles][8]{}, output_strength[128]{}, output_role[roles]{}, output_group[32]{};
    array<Vec *, 6> original{}, added{};
    array<Vec *, 4> readout{};
    Vec combined{};

    vector<uint32_t> counts = vector<uint32_t>(1 << 20);
    // Each distance and bit has 1,024 prefix contexts and 512 local neighborhoods.
    uint16_t neighborhoods[4][8][1536]{};
    uint32_t keys[8]{}, states[8]{};
    uint32_t *nodes[8]{};
    uint16_t *bits[8]{};
    unsigned role = 0;

    // Called once per byte, using the same padded history as the original model.
    void setup(const uint8_t *p, bool cpu, const cpu6502::History &history, bool tile, int offset) {
        const unsigned a = p[-1], b = p[-2], c = p[-3], d = p[-4];
        role = cpu ? 1 + unsigned(history.next) : tile ? 1 + cpu6502::Count + offset / 8 : 0;
        // Partial byte histories can recur when an entire byte sequence is new.
        keys[0] = (a & 240) + (b >> 4);
        keys[1] = (a & 15) + ((b & 15) << 4);
        keys[2] = (keys[0] << 8) + (c & 240) + (d >> 4);
        keys[3] = a * 16 + (b >> 4);
        if (cpu) {
            const unsigned tag = role << 16, op = history.ops & 255;
            const unsigned last = history.last[history.next];
            keys[4] = tag + op * 256 + a;
            keys[5] = tag + a * 256 + last;
            keys[6] = tag + last * 256 + op;
            keys[7] = tag + op * 256 + c;
        } else if (tile) {
            keys[4] = p[-16] + 256 * p[-2];
            keys[5] = p[-16] + 256 * p[-8];
            keys[6] = p[-8] + 256 * p[-2];
            keys[7] = p[-8] + 256 * p[-4];
        } else {
            keys[4] = b * 256 + c;
            keys[5] = c * 256 + a;
            keys[6] = d * 256 + a;
            keys[7] = d * 256 + c;
        }
        for (unsigned j = 0; j < 8; ++j)
            keys[j] = mix(keys[j] + 0x8dae53bbu * (j + 1));
    }

    void prepare(const uint8_t *p, int bit, unsigned pre, unsigned level, unsigned kind,
                 unsigned position, unsigned region, const tables::Model *data) {
        for (int j = 0; j < 8; ++j) {
            uint32_t key = keys[j] ^ (pre * 0x9e3779b9u);
            auto *node = &counts[key & (counts.size() - 1)];
            nodes[j] = node;
            const auto tag = key & 0xffff0000u;
            states[j] = (*node & 0xffff0000u) == tag ? *node : tag;
            values[j] = logit[uint16_t(states[j])];
        }

        // Inspect the same bit and its neighbors in two previous bytes at each
        // of four spacings. Only the already decoded prefix of this byte is used.
        for (int j = 0; j < 4; ++j) {
            const int distance = 1 << j;
            const auto a = p[-distance], b = p[-2 * distance];
            auto *base = neighborhoods[j][bit];
            const int low = max(0, bit - 1);
            bits[j] = base + pre * 4 + ((a >> bit) & 1) + 2 * ((b >> bit) & 1);
            bits[j + 4] = base + 1024 + (pre & 7) * 64 + ((a >> low) & 7) + 8 * ((b >> low) & 7);
            values[j + 8] = logit[*bits[j]];
            values[j + 12] = logit[*bits[j + 4]];
        }
        const auto prev = p[-1];
        added = {&previous[prev], &prefix[pre],         &strength[level],
                 &group[kind],    &role_bit[role][bit], &by_bit[bit]};
        original = {&original_bit[role][bit],
                    &original_group[role][kind],
                    &alignment[position & 15][(prev >> 4) + 16 * region],
                    &byte_prefix[prev >> 5][pre],
                    &bit_group[bit][kind],
                    &high_pair[(p[-2] & 240) + (prev >> 4)]};
        readout = {&output_bit[role][bit], &output_strength[level], &output_role[role],
                   &output_group[kind]};
        for (int j = 0; j < 8; ++j)
            combined[j + 8] = data ? data->inputs[j] : 0.f;
    }

    float activate(int i, float base) const {
        return base + dot(hidden[i], values);
    }
    void adjust_hidden(int i, float gradient) {
        add(hidden[i], values, gradient);
    }

    // A local correction uses the activations and the eight table predictions.
    // These readout weights learn separately from the original output layer.
    float score(const Vec &x, const float *activations) {
        copy_n(activations, 8, combined.begin());
        float sum = 0;
        for (auto row : original)
            sum += dot(*row, x);
        for (auto row : added)
            sum += dot(*row, values);
        for (auto row : readout)
            sum += dot(*row, combined);
        return sum;
    }

    void learn(const Vec &x, int actual, float error) {
        for (int j = 0; j < 8; ++j) {
            const auto v = states[j];
            *nodes[j] = (v & 0xffff0000u) | update_counts(uint16_t(v), actual);
            *bits[j] = update_counts(*bits[j], actual);
        }
        static constexpr float scale[] = {1.8f, .7f, 1.1f, .7f, .7f, .3f};
        const float step = .0005f * error;
        for (size_t k = 0; k < added.size(); ++k)
            add(*added[k], values, scale[k] * step);
        for (auto row : original)
            add(*row, x, step);
        for (auto row : readout)
            add(*row, combined, step);
    }
};
} // namespace tatercrunch
