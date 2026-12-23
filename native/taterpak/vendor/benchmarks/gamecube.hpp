#pragma once

#include "block_codec.hpp"

// GameCube mastering fills unused space in independent 32 KiB regions.
// Public disc layout and generator parameters are documented in Profiles.md.
// GCP1 stores unmodified literal bytes followed by a list of matching ranges.
namespace gamecube {
using namespace blockbench;

constexpr uint32_t region = 32768, header = 0x440, capacity = 1459978240;
constexpr uint32_t zero = 1u << 31, minimum = 64;
constexpr uint32_t magic = 0x31504347; // GCP1, little endian

inline bool eligible(const uint8_t *p) {
    return !memcmp(p + 28, "\xc2\x33\x9f\x3d", 4) && memcmp(p + 0x200, "NKIT", 4);
}

inline uint32_t disc_key(const uint8_t *p) {
    uint32_t key = (uint32_t(p[2]) << 24) | (uint32_t(p[1]) << 16) |
                   (uint32_t(uint8_t(p[2]+p[3])) << 8) | uint8_t(p[0]+p[1]);
    return (key ^ p[6]) * 0x0260bcd5u;
}

inline void generate(uint32_t key, uint32_t index, uint8_t *dst) {
    uint32_t words[521];
    uint32_t state = key ^ (index * 0x1ef29123u);
    for (unsigned j = 0; j < 17; ++j) {
        uint32_t bits = 0;
        for (unsigned i = 0; i < 32; ++i) {
            state = state * 0x5d588b65u + 1;
            bits |= (state >> 31) << i;
        }
        words[j] = bits;
    }
    words[16] ^= (words[16] << 23) ^ (words[0] >> 9);
    for (unsigned i = 17; i < 521; ++i)
        words[i] = words[i-1] ^ (words[i-17] << 23) ^ (words[i-16] >> 9);

    uint32_t written = 0;
    for (unsigned round = 0; written < region; ++round) {
        for (unsigned i = 0; i < 521; ++i)
            words[i] ^= words[i < 32 ? i + 489 : i - 32];
        if (round < 3)
            continue;
        for (auto value : words) {
            // The original disc format uses bit 18 for the second byte.
            dst[written++] = uint8_t(value >> 24);
            dst[written++] = uint8_t(value >> 18);
            dst[written++] = uint8_t(value >> 8);
            dst[written++] = uint8_t(value);
            if (written == region)
                break;
        }
    }
}

struct Range {
    uint32_t start, tagged_length;
    uint32_t length() const { return tagged_length & ~zero; }
};

inline void put(ostream &out, uint32_t value) {
    for (unsigned i = 0; i < 4; ++i)
        out.put(char(value >> (8*i)));
}

inline uint32_t get(istream &in) {
    uint32_t value = 0;
    for (unsigned i = 0; i < 4; ++i) {
        int byte = in.get();
        check(byte != EOF, "Truncated GameCube map");
        value |= uint32_t(byte) << (8*i);
    }
    return value;
}

inline void compact(istream &in, ostream &out) {
    array<uint8_t, region> data, expected;
    vector<Range> ranges;
    uint32_t key = 0, base = 0, crc = 0;
    while (in.read(reinterpret_cast<char *>(data.data()), region) || in.gcount()) {
        const uint32_t n = uint32_t(in.gcount());
        check(n <= capacity-base, "Oversized GameCube disc");
        if (!base) {
            check(n >= header && eligible(data.data()), "Not a raw GameCube image");
            key = disc_key(data.data());
        }
        crc = crc32(crc, data.data(), n);
        uint32_t literal = 0;
        auto emit = [&](uint32_t end) {
            out.write(reinterpret_cast<const char *>(data.data()+literal), end-literal);
        };
        auto omit = [&](uint32_t first, uint32_t end, uint32_t kind) {
            emit(first);
            if (!ranges.empty() && (ranges.back().tagged_length & zero) == kind &&
                ranges.back().start + ranges.back().length() == base + first)
                ranges.back().tagged_length += end - first;
            else
                ranges.push_back({base + first, kind | (end - first)});
            literal = end;
        };
        if (base && n == region && all_of(data.begin(), data.end(), [](uint8_t b){return !b;})) {
            omit(0, n, zero);
        } else {
            generate(key, base/region, expected.data());
            // Never classify by file allocation. Preserve mismatches, even
            // a single modified byte surrounded by otherwise standard fill.
            uint32_t i = base ? 0 : header;
            while (i < n) {
                while (i < n && data[i] != expected[i])
                    ++i;
                const uint32_t start = i;
                while (i < n && data[i] == expected[i])
                    ++i;
                if (i - start >= minimum)
                    omit(start, i, 0);
            }
        }
        emit(n);
        base += n;
    }
    check(in.eof() && base >= header, "Cannot read GameCube image");
    if (!ranges.empty()) {
        for (auto r : ranges) {
            put(out, r.start);
            put(out, r.tagged_length);
        }
        put(out, base);
        put(out, crc);
        put(out, uint32_t(ranges.size()));
        put(out, magic);
    }
    check(bool(out), "Cannot write GameCube image");
}

inline void restore(istream &in, ostream &out) {
    in.seekg(0, ios::end);
    const auto bytes = in.tellg();
    check(bytes >= streamoff(header + 24) && bytes < streamoff(capacity), "Bad GameCube member size");
    in.seekg(-16, ios::end);
    const uint32_t size = get(in), expected_crc = get(in), count = get(in);
    check(get(in) == magic && size <= capacity && size > uint32_t(bytes) && count &&
          count <= size/minimum && count <= (uint32_t(bytes)-16-header)/8, "Bad GameCube footer");
    const uint32_t literals = uint32_t(bytes) - 16 - count*8;
    in.seekg(literals);
    vector<Range> ranges(count);
    uint32_t previous = header, omitted = 0;
    for (auto &r : ranges) {
        r = {get(in), get(in)};
        check(r.start >= previous && r.start <= size && r.length() >= minimum &&
              r.length() <= size-r.start, "Bad GameCube range");
        if (r.tagged_length & zero)
            check(r.start % region == 0 && r.length() % region == 0, "Bad GameCube zero range");
        previous = r.start + r.length();
        omitted += r.length();
    }
    check(size-omitted == literals, "Bad GameCube literal count");
    in.seekg(0);
    array<uint8_t, region> buf{}, generated;
    uint32_t cached = capacity / region + 1;
    uint32_t position = 0, key = 0, crc = 0;
    auto write = [&](const uint8_t *ptr, uint32_t n) {
        out.write(reinterpret_cast<const char *>(ptr), n);
        check(bool(out), "Cannot write restored GameCube image");
        crc = crc32(crc, ptr, n);
        position += n;
    };
    auto copy_to = [&](uint32_t end) {
        while (position < end) {
            uint32_t n = min(region, end-position);
            in.read(reinterpret_cast<char *>(buf.data()), n);
            check(bool(in), "Truncated GameCube literals");
            if (!position) {
                check(eligible(buf.data()), "Bad GameCube header");
                key = disc_key(buf.data());
            }
            write(buf.data(), n);
        }
    };
    for (auto r : ranges) {
        copy_to(r.start);
        uint32_t end = r.start + r.length();
        if (r.tagged_length & zero)
            buf.fill(0);
        while (position < end) {
            const auto i = position % region;
            const bool zeros = r.tagged_length & zero;
            if (!zeros && cached != position/region) {
                cached = position/region;
                generate(key, cached, generated.data());
            }
            write((zeros ? buf : generated).data()+i, min(region-i, end-position));
        }
    }
    copy_to(size);
    check(crc == expected_crc, "GameCube disc checksum mismatch");
}
} // namespace gamecube
