#pragma once

#include <array>
#include <cstddef>
#include <cstdint>
#include <cstring>
#include <limits>

namespace chr {
enum class Mode : uint8_t { Original, Planar, Pixels };
inline constexpr int context_count = 6;
inline constexpr int table_size = 1 << 14; // 7 two-bit values at most per key

struct Span {
    size_t begin = 0, end = 0;
    size_t size() const {
        return end - begin;
    }
    bool contains(size_t i) const {
        return begin <= i && i < end;
    }
};

// NES 2.0 uses either a count in banks or 2^E * (2*M + 1) bytes.
// Reject sizes that cannot fit in the file, including overflowing exponents.
inline bool byte_count(unsigned low, unsigned high, size_t unit, size_t limit, size_t &size) {
    if (high != 15) {
        size = ((high << 8) | low) * unit;
    } else {
        unsigned exponent = low >> 2;
        size_t factor = 2 * (low & 3) + 1;
        if (exponent >= std::numeric_limits<size_t>::digits || factor > (limit >> exponent))
            return false;
        size = factor << exponent;
    }
    return size <= limit;
}

struct Layout {
    Span program, tiles;
};

// The decoder can compute the span as soon as the 16-byte header is available.
inline Layout layout(const uint8_t *h, size_t file_size) {
    if (file_size < 16 || std::memcmp(h, "NES\x1a", 4) != 0)
        return {};
    const unsigned high = (h[7] & 12) == 8 ? h[9] : 0;
    const size_t start = 16 + ((h[6] & 4) ? 512 : 0);
    size_t prg, graphics;
    if (start > file_size || !byte_count(h[4], high & 15, 16384, file_size - start, prg) ||
        !byte_count(h[5], high >> 4, 8192, file_size - start - prg, graphics))
        return {};
    const size_t boundary = start + prg;
    const Span tiles =
        graphics && graphics % 16 == 0 ? Span{boundary, boundary + graphics} : Span{};
    return {{start, boundary}, tiles};
}

inline Span locate(const uint8_t *h, size_t file_size) {
    return layout(h, file_size).tiles;
}

// Rearrange two 8-byte planes into pixel pairs in raster order. The first
// transmitted bit of each pixel is its original low bit. No color is remapped.
template <bool inverse> inline void reorder(uint8_t *tile) {
    uint8_t converted[16]{};
    for (int y = 0; y < 8; ++y)
        for (int x = 0; x < 8; ++x)
            for (int plane = 0; plane < 2; ++plane) {
                const int src = y + 8 * plane, src_bit = 7 - x;
                const int dst = 2 * y + x / 4, dst_bit = 7 - 2 * (x % 4) - plane;
                if constexpr (inverse)
                    converted[src] |= ((tile[dst] >> dst_bit) & 1) << src_bit;
                else
                    converted[dst] |= ((tile[src] >> src_bit) & 1) << dst_bit;
            }
    std::memcpy(tile, converted, 16);
}

// Keep only pixels already observed in the current tile, padded on the sides
// and above. In planar mode the second pass can see the entire first plane.
struct TileHistory {
    static constexpr int stride = 12;
    std::array<uint8_t, 11 * stride> colors{};
    uint8_t *current = nullptr;
    int plane = 0;

    // Replace six general byte contexts with causal, pixel-level contexts.
    // They do not depend on byte alignment or the entire current byte prefix.
    void prepare(Mode mode, int byte, int bit, uint32_t *keys) {
        const bool packed = mode == Mode::Pixels;
        const int x = packed ? 4 * (byte & 1) + (7 - bit) / 2 : 7 - bit;
        const int y = packed ? byte / 2 : byte % 8;
        plane = packed ? (7 - bit) % 2 : byte / 8;
        if (byte == 0 && bit == 7)
            colors.fill(0);
        current = &colors[(y + 3) * stride + x + 3];
        auto *p = current;
        const uint32_t here = (plane << 1) | *p;
        const uint32_t left = p[-1], up = p[-stride], ul = p[-stride - 1], ur = p[1 - stride];
        const uint32_t local = (here << 4) | (left << 2) | up;
        const uint32_t square = (local << 4) | (ul << 2) | ur;
        keys[0] = local;
        keys[1] = square;
        keys[2] = (square << 4) | (p[-2] << 2) | p[-2 * stride];
        keys[3] = (local << 6) | (p[-2] << 4) | (p[-3] << 2) | ul;
        keys[4] = (local << 6) | (p[-2 * stride] << 4) | (p[-3 * stride] << 2) | ur;
        // Which neighbors agree, regardless of the numeric palette indices?
        const unsigned agree = (left == up) | ((left == ul) << 1) | ((up == ur) << 2);
        const unsigned edges = (x == 0) | ((y == 0) << 1) | ((x == 7) << 2);
        keys[5] = (local << 6) | (agree << 3) | edges;
    }

    void observe(int bit) {
        *current |= bit << plane;
    }
};
} // namespace chr
