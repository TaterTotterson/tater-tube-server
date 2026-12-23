#pragma once

#include "bit_counts.hpp"
#include <algorithm>
#include <array>
#include <cstddef>
#include <cstdint>
#include <vector>

namespace tables {

// Scan only bytes already reconstructed in this game's PRG-ROM. Favor distances
// at which the same column repeats or changes by a consistent amount.
struct Stride {
    static constexpr std::array<int, 22> widths{1,  2,  3,  4,  5,  6,  7,  8,  9,  10,  11,
                                                12, 14, 16, 20, 24, 28, 32, 48, 64, 128, 256};
    std::array<unsigned, widths.size()> scores{};
    unsigned best = 0;

    // p points at the byte to predict. available is the number of preceding PRG bytes.
    int update(const uint8_t *p, size_t available) {
        best = 0;
        for (unsigned k = 0; k < widths.size(); ++k) {
            const int d = widths[k];
            if (available <= size_t(2 * d))
                break;
            const uint8_t step = p[-1] - p[-1 - d];
            const uint8_t prior = p[-1 - d] - p[-1 - 2 * d];
            unsigned reward = step == 0 ? 12 : (uint8_t(step + 3) <= 6 ? 4 : 0);
            if (step == prior)
                reward += 8;
            scores[k] = (scores[k] * 31 + 16) / 32 + reward;
            if (scores[k] > scores[best])
                best = k;
        }
        return widths[best];
    }
};

inline uint8_t linear(uint8_t recent, uint8_t previous) {
    return uint8_t(2 * int(recent) - previous);
}

// Assume the current byte is the high byte of a little-endian 16-bit series.
// A competing predictor handles low bytes and independent 8-bit series.
inline uint8_t high_byte(const uint8_t *p) {
    const unsigned recent = (p[-2] << 8) | p[-3];
    const unsigned previous = (p[-4] << 8) | p[-5];
    return uint8_t((2 * recent - previous) >> 8);
}

// Unlike a delta transform on the whole stream, each predictor estimates
// errors relative to its own guess. The range coder still encodes the raw bit.
struct Model {
    static constexpr int features = 8;
    using Weights = std::array<float, features>;
    struct Feature {
        unsigned group;
        uint8_t guess;
    };
    Stride stride;
    std::array<Feature, features> feature{};
    std::array<uint16_t *, features> node{};
    std::array<int, features> guess_bit{};
    std::vector<uint16_t> counts;
    std::array<Weights, 32> by_strength{};
    std::array<Weights, 8> by_bit{};
    std::array<Weights, 32> by_order{};
    Weights inputs{};
    unsigned strength = 0;

    // One 256-node binary prefix tree per feature and context. Tables and
    // mixer weights are local to the game and never written to the archive.
    bool prepare(const uint8_t *p, size_t available) {
        if (available < 5)
            return false;
        if (counts.empty())
            counts.resize(features * 256 * 256);
        const int d = stride.update(p, available);
        const unsigned column = available % d;
        const uint8_t above = p[-d], older = p[-2 * d];
        const uint8_t change = above - older;
        const uint8_t step = p[-1] - p[-2];
        const unsigned bucket = std::min(7u, stride.scores[stride.best] / 48);
        strength = bucket * 4 + (d == 1 ? 0 : d == 2 ? 1 : d <= 8 ? 2 : 3);
        // Column histograms, adjacent record fields and same-column residuals.
        feature[0] = {(stride.best * 53 + column) & 255u, 0};
        feature[1] = {above, 0};
        feature[2] = {unsigned((p[-1] & 0xf0) | (above >> 4)), 0};
        feature[3] = {uint8_t(above ^ older), above};
        feature[4] = {change, linear(above, older)};
        feature[5] = {step, linear(p[-1], p[-2])};
        feature[6] = {uint8_t(p[-2] - p[-4]), high_byte(p)};
        // Extend a change between rows across the current column.
        feature[7] = {uint8_t(p[-1] - p[-1 - d]), uint8_t(above + p[-1] - p[-1 - d])};
        return true;
    }

    float predict(int bit, int prefix, int order, const float *logits) {
        float adjustment = 0;
        for (int j = 0; j < features; ++j) {
            const auto f = feature[j];
            const int residual_prefix = prefix ^ (f.guess >> (bit + 1));
            node[j] = &counts[(j * 256 + f.group) * 256 + residual_prefix];
            guess_bit[j] = (f.guess >> bit) & 1;
            const float value = logits[*node[j]];
            inputs[j] = guess_bit[j] ? -value : value;
            adjustment +=
                inputs[j] * (by_strength[strength][j] + by_bit[bit][j] + by_order[order][j]);
        }
        return adjustment;
    }

    void observe(int bit, int order, int actual, uint32_t probability) {
        const float error = actual - probability * (1.f / 65536.f);
        for (int j = 0; j < features; ++j) {
            const float grad = inputs[j] * error;
            by_strength[strength][j] += .0008f * grad;
            by_bit[bit][j] += .0004f * grad;
            by_order[order][j] += .0008f * grad;
            const int residual = actual ^ guess_bit[j];
            auto &v = *node[j];
            v = tatercrunch::update_counts(v, residual);
        }
    }
};
} // namespace tables
