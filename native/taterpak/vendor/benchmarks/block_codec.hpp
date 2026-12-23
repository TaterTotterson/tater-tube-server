#pragma once

#include "archive.hpp"
#include <iomanip>
#include <zstd.h>

namespace blockbench {
using namespace bench;
constexpr size_t block_size = 512 * 1024;
enum Codec : uint8_t { Raw, Zstd3, Zstd19, Neural32, Neural64, Count };
constexpr const char *names[] = {"Raw", "Zstd-3", "Zstd-19", "TaterCrunch-32", "TaterCrunch-64"};

struct Block {
    Codec codec;
    Bytes data;
};

inline void check(bool ok, const char *message) {
    if (!ok) {
#ifdef TATERPAK_LIBRARY
        throw runtime_error(message);
#else
        cerr << message << endl;
        exit(1);
#endif
    }
}

inline double seconds(Clock::time_point start) {
    return chrono::duration<double>(Clock::now() - start).count();
}

template <bool decode> void transform(Bytes &raw, Block &block) {
    auto &data = block.data;
    switch (block.codec) {
    case Raw:
        if constexpr (decode)
            raw = data;
        else
            data = raw;
        break;
    case Zstd3:
    case Zstd19: {
        if constexpr (decode) {
            auto size = ZSTD_decompress(raw.data(), raw.size(), data.data(), data.size());
            check(size == raw.size(), "Zstandard decode failed");
        } else {
            data.resize(ZSTD_compressBound(raw.size()));
            auto size = ZSTD_compress(data.data(), data.size(), raw.data(), raw.size(),
                                      block.codec == Zstd3 ? 3 : 19);
            check(!ZSTD_isError(size), "Zstandard encode failed");
            data.resize(size);
        }
        break;
    }
    case Neural32:
    case Neural64: {
        Model model;
        if (block.codec == Neural32)
            process<decode, 32>(model, raw, data);
        else
            process<decode, 64>(model, raw, data);
        break;
    }
    default:
        check(false, "Unknown block type");
    }
}
} // namespace blockbench
