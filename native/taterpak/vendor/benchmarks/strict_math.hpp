#pragma once

// TaterCrunch. A one-bit change in a probability can desynchronize the range
// decoder. Define the lookup tables by an exact sequence of IEEE operations
// instead of relying on a particular platform's logf and exp implementations.
#include <algorithm>
#include <array>
#include <cfloat>
#include <cfenv>
#include <cstdint>
#include <limits>

#if defined(__FAST_MATH__) || FLT_EVAL_METHOD != 0
#error "TaterCrunch needs strict IEEE arithmetic without excess precision"
#endif

namespace tatercrunch::strict_math {
static_assert(sizeof(float) == 4 && sizeof(double) == 8 &&
              std::numeric_limits<float>::is_iec559 && std::numeric_limits<double>::is_iec559);

inline bool supported() {
    const uint32_t one = 1;
    return *reinterpret_cast<const unsigned char *>(&one) == 1 &&
           std::fegetround() == FE_TONEAREST;
}

// All inputs are finite and positive. Reduce x to [1,2), so |t| <= 1/3.
inline float logarithm(double x) {
    int e = 0;
    while (x >= 2) {
        x *= 0.5;
        ++e;
    }
    while (x < 1) {
        x *= 2;
        --e;
    }
    const double t = (x - 1) / (x + 1);
    double sum = 0;
    for (int k = 31; k >= 1; k -= 2)
        sum = 1.0 / k + (t * t) * sum;
    return float(e * 0x1.62e42fefa39efp-1 + (2 * t) * sum);
}

inline uint32_t probability(int k) {
    // exp(x) for |x| <= 16, with six squarings after range reduction.
    const double y = (8192 - k) / 32768.0;
    double r = 1;
    for (int j = 16; j >= 1; --j)
        r = 1 + y * r / j;
    for (int j = 0; j < 6; ++j)
        r *= r;
    return std::clamp(int(65536.0 / (1 + r) + .5), 1, 65535);
}

// The gain saturates at 10 for lengths above exp(8).
inline std::array<float, 2981> gains;
inline void init_gains() {
    for (unsigned k = 1; k < gains.size(); ++k)
        gains[k] = 2.f + logarithm(k);
}
} // namespace tatercrunch::strict_math
