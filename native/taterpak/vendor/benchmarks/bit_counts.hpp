#pragma once
#include <algorithm>
#include <cstdint>

namespace tatercrunch {
// The low and high bytes count ones and zeros. Discount the opposite
// count on a change so that old runs do not dominate the next prediction.
inline uint16_t next_counts(uint16_t counts, int bit) {
    int ones = counts & 255, zeros = counts >> 8;
    if (bit) {
        ones = std::min(255, ones + 1);
        if (zeros > 5)
            zeros = 3 + (zeros >> 1);
    } else {
        zeros = std::min(255, zeros + 1);
        if (ones > 5)
            ones = 3 + (ones >> 1);
    }
    return uint16_t((zeros << 8) | ones);
}

// Precompute the two possible transitions for every pair of byte counts.
// This read-only table is shared by all threads, independent of the data.
#ifndef TATERCRUNCH_SCALAR
struct Transitions {
    uint16_t next[2][65536];
    Transitions() {
        for (unsigned i = 0; i < 65536; ++i) {
            next[0][i] = next_counts(uint16_t(i), 0);
            next[1][i] = next_counts(uint16_t(i), 1);
        }
    }
};
inline const Transitions transitions;
#endif

inline uint16_t update_counts(uint16_t counts, int bit) {
#ifdef TATERCRUNCH_SCALAR
    return next_counts(counts, bit);
#else
    return transitions.next[bit][counts];
#endif
}
} // namespace tatercrunch
