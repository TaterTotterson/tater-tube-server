#pragma once

#include "neural.hpp"

namespace tatercrunch {
// The 64-input network adds two 16-element vectors to the original network
// and its 32-input extension. Their weights and counts start fresh per game.
struct WideExtension : NeuralExtension {
    struct Signals {
        Vec history{}, nearby{};

        float project(const Signals &x) const {
            return dot(history, x.history) + dot(nearby, x.nearby);
        }
        void train(const Signals &x, float step) {
            add(history, x.history, step);
            add(nearby, x.nearby, step);
        }
    };
    Signals features, connections[8];
    Signals by_previous[256], by_prefix[256], by_strength[128], by_group[32];
    Signals by_role_bit[roles][8], by_position[8];
    array<Signals *, 6> rows{};

    // A separate table prevents the new hashes from evicting prior contexts.
    vector<uint32_t> history_counts = vector<uint32_t>(1u << 20);
    uint32_t indexes[16]{}, saved[16]{}, *node[16]{};
    uint16_t spatial[8][8][1024]{};
    uint16_t *local[16]{};

    void setup(const uint8_t *p, bool cpu, const cpu6502::History &history, bool tile, int offset) {
        NeuralExtension::setup(p, cpu, history, tile, offset);
        const unsigned a = p[-1], b = p[-2], c = p[-3], d = p[-4];
        // Preserve partial matches across bytes with different low or high bits.
        indexes[0] = (a & 15) * 4096 + (b & 15) * 256 + (c & 15) * 16 + (d & 15);
        indexes[1] =
            ((a & 192) << 2) + (b & 192) + ((c & 192) >> 2) + ((d & 192) >> 4) + (p[-5] >> 6);
        indexes[2] = (a & 240) + (c >> 4);
        indexes[3] = (b & 240) + (d >> 4);
        // Subtraction wraps at eight bits. XOR captures a different kind of change.
        indexes[4] = uint8_t(a - b) * 256 + uint8_t(b - c);
        indexes[5] = (a ^ b) * 256 + (b ^ c);
        indexes[6] = uint8_t(a - b) * 256 + a;
        indexes[7] = a * 256 + p[-5];
        indexes[8] = a * 256 + p[-6];
        indexes[9] = b * 256 + d;
        indexes[10] = (a >> 4) * 256 + (p[-8] & 240) + (p[-16] >> 4);
        indexes[11] = p[-8] * 256 + p[-16];
        indexes[12] = (a * 16 + (c >> 4)) * 16 + (d >> 4);
        indexes[13] = (a & 240) * 256 + (b & 240) * 16 + (p[-8] & 240) + (p[-9] >> 4);
        indexes[14] = role * 65536 + (a ^ b) * 256 + (b ^ d);
        indexes[15] = role * 256 + uint8_t(a - b);
        for (unsigned j = 0; j < 16; ++j)
            indexes[j] = mix(indexes[j] + 0x63a972bbu * (j + 1));
    }

    void prepare(const uint8_t *p, int bit, unsigned pre, unsigned level, unsigned kind,
                 unsigned position, unsigned region, const tables::Model *data) {
        NeuralExtension::prepare(p, bit, pre, level, kind, position, region, data);
#ifdef __clang__
#pragma clang loop unroll(full)
#endif
        for (unsigned j = 0; j < 16; ++j) {
            const uint32_t key = indexes[j] ^ (pre * 0x9e3779b9u);
            const uint32_t tag = key & 0xffff0000u;
            node[j] = &history_counts[key & (history_counts.size() - 1)];
            const auto value = *node[j];
            saved[j] = (value & 0xffff0000u) == tag ? value : tag;
            features.history[j] = logit[uint16_t(saved[j])];
        }

        // Two non-overlapping 512-entry tables at each spacing and bit.
        // The largest spacing uses exactly the 24 bytes of padded history.
        constexpr int distances[] = {1, 2, 3, 4, 5, 6, 8, 12};
#ifdef __clang__
#pragma clang loop unroll(full)
#endif
        for (int j = 0; j < 8; ++j) {
            const int distance = distances[j];
            const unsigned a = p[-distance], b = p[-2 * distance];
            auto *base = spatial[j][bit];
            if ((distance & (distance - 1)) == 0) {
                // At powers of two the previous model already uses a 3-bit window.
                local[j] = base + (pre & 15) * 32 + ((a >> max(0, bit - 2)) & 31);
            } else {
                const int low = max(0, bit - 1);
                local[j] = base + (pre & 7) * 64 + ((a >> low) & 7) * 8 + ((b >> low) & 7);
            }
            local[j + 8] = base + 512 + (pre & 31) * 16 + ((a >> bit) & 3) * 4 + ((b >> bit) & 3);
            features.nearby[j] = logit[*local[j]];
            features.nearby[j + 8] = logit[*local[j + 8]];
        }
        rows = {&by_previous[p[-1]], &by_prefix[pre],         &by_strength[level],
                &by_group[kind],     &by_role_bit[role][bit], &by_position[bit]};
    }

    float activate(int i, float base) const {
        return NeuralExtension::activate(i, base) + connections[i].project(features);
    }
    void adjust_hidden(int i, float gradient) {
        NeuralExtension::adjust_hidden(i, gradient);
        connections[i].train(features, gradient);
    }

    float score(const Vec &x, const float *activations) {
        float sum = NeuralExtension::score(x, activations);
        for (auto row : rows)
            sum += row->project(features);
        return sum;
    }
    void learn(const Vec &x, int actual, float error) {
        NeuralExtension::learn(x, actual, error);
#ifdef __clang__
#pragma clang loop unroll(full)
#endif
        for (int j = 0; j < 16; ++j) {
            *node[j] = (saved[j] & 0xffff0000u) | update_counts(uint16_t(saved[j]), actual);
            *local[j] = update_counts(*local[j], actual);
        }
        static constexpr float scale[] = {1.8f, .7f, 1.1f, .7f, .7f, .3f};
        for (size_t k = 0; k < rows.size(); ++k)
            rows[k]->train(features, .00025f * scale[k] * error);
    }
};
} // namespace tatercrunch
