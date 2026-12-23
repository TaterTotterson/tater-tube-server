#pragma once

#include <algorithm>
#include <array>
#include <cstdint>
#include <vector>

namespace cd {
constexpr unsigned sector = 2352;
constexpr unsigned header = 24;
using Bytes = std::vector<uint8_t>;

// Predictions for the trailing check bytes of CD-ROM XA Mode 2 sectors.
// XOR the prediction, retaining any unusual or intentionally incorrect bytes.
struct Tables {
    uint32_t edc[256]{};
    uint8_t twice[256]{}, third[256]{};
    Tables() {
        for (unsigned i = 0; i < 256; ++i) {
            uint32_t v = i;
            for (int k = 0; k < 8; ++k)
                v = (v >> 1) ^ ((v & 1) ? 0xd8018001u : 0);
            edc[i] = v;
            twice[i] = uint8_t((i << 1) ^ ((i & 128) ? 0x11d : 0));
            third[i ^ twice[i]] = uint8_t(i);
        }
    }
};
inline const Tables tables;

inline void parity(uint8_t *p, int rows, int columns, int stride, int step) {
    auto dest = p + rows * columns;
    for (int row = 0; row < rows; ++row) {
        int i = (row / 2) * stride + (row & 1);
        uint8_t a = 0, b = 0;
        for (int k = 0; k < columns; ++k) {
            // Mode 2 omits the four address bytes from the parity calculation.
            const uint8_t v = i < 4 ? 0 : p[i];
            b ^= v;
            a = tables.twice[a ^ v];
            i += step;
            if (i >= rows * columns)
                i -= rows * columns;
        }
        a = tables.third[tables.twice[a] ^ b];
        dest[row] ^= a;
        dest[row + rows] ^= a ^ b;
    }
}

inline unsigned body(const uint8_t *p) {
    return p[15] != 2 ? sector - header : (p[18] & 32) ? 2324 : 2048;
}

inline void residual(uint8_t *p, bool inverse) {
    if (p[15] != 2)
        return;
    const unsigned n = body(p);
    // Q uses P and both use EDC. Remove them in reverse dependency order.
    if (n == 2048 && !inverse) {
        parity(p + 12, 52, 43, 86, 88);
        parity(p + 12, 86, 24, 2, 86);
    }
    uint32_t state = 0;
    for (unsigned i = 16; i < header + n; ++i)
        state = (state >> 8) ^ tables.edc[(state ^ p[i]) & 255];
    for (int i = 0; i < 4; ++i)
        p[header + n + i] ^= uint8_t(state >> (8 * i));
    if (n == 2048 && inverse) {
        parity(p + 12, 86, 24, 2, 86);
        parity(p + 12, 52, 43, 86, 88);
    }
}

// Compact successive headers and check bytes into separate runs. Leave both
// ends of a partially aligned block alone, including incomplete sectors.
inline void filter(Bytes &data, unsigned skip, bool inverse) {
    if (skip >= data.size() || data.size() - skip < sector)
        return;
    const size_t count = (data.size() - skip) / sector;
    Bytes scratch = data;
    uint8_t *plain = (inverse ? data : scratch).data() + skip;
    uint8_t *split = (inverse ? scratch : data).data() + skip;
    size_t content = count * header, checks = count * sector;
    for (size_t i = 0; i < count; ++i, plain += sector) {
        auto transfer = [inverse](uint8_t *p, uint8_t *q, size_t n) {
            if (inverse)
                std::copy_n(q, n, p);
            else
                std::copy_n(p, n, q);
        };
        if (!inverse)
            residual(plain, false);
        transfer(plain, split + i * header, header);
        auto n = body(plain);
        transfer(plain + header, split + content, n);
        content += n;
        checks -= sector - header - n;
        transfer(plain + header + n, split + checks, sector - header - n);
        if (inverse)
            residual(plain, true);
    }
}
// A 2,336-byte Mode 2 CDI sector starts at the XA subheader. Supply
// the absent sync/address prefix locally for the existing residual filter.
constexpr unsigned cdi_sector = sector - 16;
inline void cdi_filter(Bytes &data, unsigned skip, bool inverse) {
    if (skip >= data.size() || data.size() - skip < cdi_sector)
        return;
    const size_t count = (data.size() - skip) / cdi_sector;
    Bytes scratch = data;
    auto *plain = (inverse ? data : scratch).data() + skip;
    auto *split = (inverse ? scratch : data).data() + skip;
    size_t content = count * 8, checks = count * cdi_sector;
    std::array<uint8_t, sector> tmp{};
    tmp[15] = 2;
    for (size_t i = 0; i < count; ++i, plain += cdi_sector) {
        if (inverse)
            std::copy_n(split + 8*i, 8, tmp.data()+16);
        else {
            std::copy_n(plain, cdi_sector, tmp.data()+16);
            residual(tmp.data(), false);
            std::copy_n(tmp.data()+16, 8, split + 8*i);
        }
        const size_t n = body(tmp.data()), trailing = sector - header - n;
        checks -= trailing;
        if (inverse) {
            std::copy_n(split+content, n, tmp.data()+header);
            std::copy_n(split+checks, trailing, tmp.data()+header+n);
            residual(tmp.data(), true);
            std::copy_n(tmp.data()+16, cdi_sector, plain);
        } else {
            std::copy_n(tmp.data()+header, n, split+content);
            std::copy_n(tmp.data()+header+n, trailing, split+checks);
        }
        content += n;
    }
}
} // namespace cd
