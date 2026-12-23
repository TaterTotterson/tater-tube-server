#pragma once

#include "block_codec.hpp"
#include "cd_sector.hpp"

namespace profiles {
using namespace blockbench;

// The winning block carries its decoding parameters. A generic win needs
// no additional metadata, even inside a recognized ROM.
constexpr uint8_t nes = Count, n64 = Count + 1, ps1 = Count + 2;
constexpr uint32_t nes_page = 1u << 31;
constexpr uint32_t word_order = 1u << 30;

inline void lanes(Bytes &b, bool inverse) {
    Bytes tmp = b;
    const auto words = b.size() / 4;
    for (size_t i = 0; i < words; ++i)
        for (int j = 0; j < 4; ++j) {
            auto src = 4 * i + j, dst = j * words + i;
            if (inverse)
                b[src] = tmp[dst];
            else
                b[dst] = tmp[src];
        }
}

inline void normalize(Bytes &b, unsigned swap) {
    check((swap == 0 || swap == 1 || swap == 3) && b.size() % 4 == 0, "Bad word layout");
    if (swap)
        for (size_t i = 0; i < b.size(); i += 4) {
            std::swap(b[i], b[i + swap]);
            std::swap(b[i + (swap ^ 2)], b[i + 2]);
        }
}

inline chr::Layout page_layout(size_t n, uint32_t hint) {
    const size_t begin = (hint >> 20) & 1023, end = hint & 0xfffff;
    check(begin <= end && end <= n && (n - end) % 16 == 0, "Bad NES page");
    return {{begin, end}, {end, n}};
}

template<bool decode, unsigned inputs>
void nes_stream(Bytes &raw, Bytes &coded, uint8_t mode, const chr::Layout *page) {
    Model model;
    process<decode, inputs>(model, raw, coded, chr::Mode(mode), true, true,
                            nullptr, nullptr, page);
}

template<bool decode, unsigned inputs>
void word_stream(Bytes &raw, Bytes &coded) {
    Model model;
    const chr::Layout layout{{0, raw.size()}, {}};
    process<decode, inputs>(model, raw, coded, chr::Mode::Original, false, true,
                            nullptr, nullptr, &layout, true);
}

inline void consider(Block &best, uint8_t tag, Bytes prefix, const Bytes &payload) {
    if (prefix.size() + payload.size() < best.data.size()) {
        prefix.insert(prefix.end(), payload.begin(), payload.end());
        best = {Codec(tag), std::move(prefix)};
    }
}

// 8 belongs to FLAC in the Python driver. 9 through 13 and 17 are Machine values.
constexpr uint8_t watch = PowerPC + 1, index_delta = watch + 1, padding = index_delta + 1;
static_assert(Xbox == padding + 1);
constexpr uint32_t machine_hint = 0x10000;
constexpr uint32_t cdi_hint = 0x20000;
constexpr uint8_t cdi = SH4 + 1;

template<bool decode, unsigned inputs>
void machine_stream(Bytes &raw, Bytes &coded, Machine machine) {
    Model model;
    const chr::Layout layout{{0, raw.size()}, {}};
    process<decode, inputs>(model, raw, coded, chr::Mode::Original, machine == Mos6502, true,
                            nullptr, nullptr, &layout, false, machine);
}

// Difference successive little-endian offsets before separating byte
// lanes. The last incomplete word, if present, passes through unchanged.
inline void offsets(Bytes &data, bool inverse) {
    if (inverse)
        lanes(data, true);
    uint32_t previous = 0;
    for (size_t i = 0; i + 4 <= data.size(); i += 4) {
        uint32_t value = 0;
        for (int j = 0; j < 4; ++j)
            value |= uint32_t(data[i+j]) << (8*j);
        const uint32_t out = inverse ? value + previous : value - previous;
        previous = inverse ? out : value;
        for (int j = 0; j < 4; ++j)
            data[i+j] = uint8_t(out >> (8*j));
    }
    if (!inverse)
        lanes(data, false);
}

inline void system_encode(Bytes &raw, uint8_t tag, bool wide, Block &best, Block &extra) {
    // Store a repeated final byte once. The original size comes from the
    // block header, so even a full block of padding needs just one byte.
    size_t end = raw.size();
    while (end && raw[end-1] == raw.back())
        --end;
    if (end + 1 < raw.size())
        consider(best, padding, {raw.back()}, Bytes(raw.begin(), raw.begin()+end));
    if (tag == padding || !end)
        return;
    if (tag == index_delta) {
        Bytes delta = raw;
        offsets(delta, false);
        Block stream{Zstd19, {}};
        transform<false>(delta, stream);
        consider(best, tag, {}, stream.data);
        return;
    }
    if (tag == watch) {
        check(raw.size() % 64 == 0, "Bad page alignment");
        Bytes pages;
        for (size_t i = 0; i < raw.size(); i += 64) {
            check(raw[i + 63] == 0x80, "Bad page marker");
            pages.insert(pages.end(), raw.begin()+i, raw.begin()+i+63);
        }
        for (Codec codec : {Raw, Zstd19, Neural32, Neural64}) {
            if (!wide && codec == Neural64)
                break;
            Block inner{codec, {}};
            transform<false>(pages, inner);
            consider(codec == Neural64 ? extra : best, tag, {uint8_t(codec)}, inner.data);
        }
        return;
    }
    // Disc and package blocks frequently contain pre-compressed data.
    // This fast check affects only the extra candidate.
    if (tag == PowerPC || tag == Arm || tag == Xbox || tag == MipsLE || tag == SH2 || tag == SH4) {
        Block probe{Zstd3, {}};
        transform<false>(raw, probe);
        if (probe.data.size() >= raw.size())
            return;
    }
    Bytes coded;
    machine_stream<false, 32>(raw, coded, Machine(tag));
    consider(best, tag, {32}, coded);
    if (wide) {
        coded.clear();
        machine_stream<false, 64>(raw, coded, Machine(tag));
        consider(extra, tag, {64}, coded);
    }
}

inline void system_decode(Bytes &raw, Block &block) {
    const auto &data = block.data;
    if (block.codec == cdi) {
        check(data.size() > 4, "Short CDI stream");
        const unsigned skip = data[1] + 256u*data[2] + 65536u*data[3];
        check(skip + cd::cdi_sector <= raw.size() &&
              (data[0] == Zstd19 || data[0] == Neural32 || data[0] == Neural64), "Invalid CDI stream");
        Block inner{Codec(data[0]), Bytes(data.begin()+4, data.end())};
        transform<true>(raw, inner);
        cd::cdi_filter(raw, skip, true);
        return;
    }
    if (block.codec == padding) {
        check(!data.empty() && data.size() <= raw.size(), "Bad fill length");
        fill(copy(data.begin()+1, data.end(), raw.begin()), raw.end(), data[0]);
        return;
    }
    if (block.codec == index_delta) {
        Block inner{Zstd19, std::move(block.data)};
        transform<true>(raw, inner);
        offsets(raw, true);
        return;
    }
    check(data.size() > 1, "Short machine stream");
    Bytes payload(data.begin()+1, data.end());
    if (block.codec == watch) {
        check(raw.size() % 64 == 0 && data[0] < Count, "Invalid watch stream");
        Bytes pages(raw.size() / 64 * 63);
        Block inner{Codec(data[0]), std::move(payload)};
        transform<true>(pages, inner);
        check(pages.size() == raw.size()/64*63, "Bad page count");
        for (size_t i = 0; i < raw.size()/64; ++i) {
            copy_n(pages.begin()+63*i, 63, raw.begin()+64*i);
            raw[64*i+63] = 0x80;
        }
        return;
    }
    check(((block.codec >= uint8_t(GameBoy) && block.codec <= uint8_t(PowerPC)) ||
           (block.codec >= uint8_t(Xbox) && block.codec <= uint8_t(SH4))) &&
          (data[0] == 32 || data[0] == 64), "Invalid machine stream");
    if (data[0] == 32)
        machine_stream<true, 32>(raw, payload, Machine(block.codec));
    else
        machine_stream<true, 64>(raw, payload, Machine(block.codec));
}

// Hint 1 selects iNES. Higher bits describe large NES pages or N64 word
// ordering. Values 3..2354 give distance to the next complete CD sector.
inline void encode(Bytes &raw, uint32_t hint, bool wide, Block &best, Block &extra) {
    best = {Raw, raw};
    if (wide)
        extra = best;
    if (hint >= cdi_hint && hint < cdi_hint + block_size) {
        system_encode(raw, SH4, wide, best, extra);
        const unsigned skip = hint - cdi_hint;
        if (skip + cd::cdi_sector > raw.size() || best.data.size() == 1)
            return;
        cd::cdi_filter(raw, skip, false);
        for (Codec codec : {Zstd19, Neural32, Neural64}) {
            if (!wide && codec == Neural64)
                break;
            Block stream{codec, {}};
            transform<false>(raw, stream);
            consider(codec == Neural64 ? extra : best, cdi,
                     {uint8_t(codec), uint8_t(skip), uint8_t(skip >> 8), uint8_t(skip >> 16)},
                     stream.data);
        }
        return;
    }
    if (hint >= machine_hint + GameBoy && hint <= machine_hint + SH4)
        return system_encode(raw, uint8_t(hint - machine_hint), wide, best, extra);
    if (hint == 1 || (hint & nes_page)) {
        bool paged = hint & nes_page;
        auto layout = paged ? page_layout(raw.size(), hint) : chr::layout(raw.data(), raw.size());
        const auto *page = paged ? &layout : nullptr;
        for (uint8_t mode = 0; mode <= (layout.tiles.size() ? 2 : 0); ++mode) {
            Bytes payload, prefix{uint8_t(mode | (paged ? 8 : 0))};
            if (paged)
                for (int shift = 0; shift < 32; shift += 8)
                    prefix.push_back(uint8_t(hint >> shift));
            nes_stream<false, 32>(raw, payload, mode, page);
            consider(best, nes, prefix, payload);
            if (wide) {
                payload.clear();
                prefix[0] |= 4;
                nes_stream<false, 64>(raw, payload, mode, page);
                consider(extra, nes, prefix, payload);
            }
        }
        return;
    }
    const bool cart = hint & word_order;
    if (cart) {
        uint8_t swap = hint & 3;
        normalize(raw, swap);
        Bytes coded;
        word_stream<false, 32>(raw, coded);
        consider(best, n64, {uint8_t(0x80 | swap)}, coded);
        if (wide) {
            coded.clear();
            word_stream<false, 64>(raw, coded);
            consider(extra, n64, {uint8_t(0x84 | swap)}, coded);
        }
        normalize(raw, swap);
        lanes(raw, false);
    } else {
        check(hint >= 3 && hint < 3 + cd::sector, "Invalid sector offset");
        cd::filter(raw, hint - 3, false);
    }
    for (Codec codec : {Zstd19, Neural32, Neural64}) {
        if (codec == Neural64 && !wide)
            break;
        Block candidate{codec, {}};
        transform<false>(raw, candidate);
        Bytes prefix{uint8_t(codec)};
        if (!cart) {
            prefix.push_back(uint8_t(hint - 3));
            prefix.push_back(uint8_t((hint - 3) >> 8));
        }
        consider(codec == Neural64 ? extra : best, cart ? n64 : ps1, prefix, candidate.data);
    }
}

inline void decode(Bytes &raw, Block &block) {
    if (block.codec >= uint8_t(GameBoy))
        return system_decode(raw, block);
    if (block.codec < Count) {
        transform<true>(raw, block);
        return;
    }
    const auto &data = block.data;
    const uint8_t param = data.at(0);
    size_t offset = block.codec == ps1 ? 3 : (block.codec == nes && (param & 8)) ? 5 : 1;
    check(data.size() > offset, "Short profile stream");
    Bytes payload(data.begin() + offset, data.end());
    if (block.codec == nes) {
        check((param & ~12) <= 2, "Invalid NES mode");
        chr::Layout layout;
        if (param & 8) {
            uint32_t hint = 0;
            for (int i = 0; i < 4; ++i)
                hint |= uint32_t(data[1+i]) << (i * 8);
            layout = page_layout(raw.size(), hint);
        }
        const auto *page = param & 8 ? &layout : nullptr;
        if (param & 4)
            nes_stream<true, 64>(raw, payload, param & 3, page);
        else
            nes_stream<true, 32>(raw, payload, param & 3, page);
        return;
    }
    if (block.codec == n64 && (param & 128)) {
        if (param & 4)
            word_stream<true, 64>(raw, payload);
        else
            word_stream<true, 32>(raw, payload);
        normalize(raw, param & 3);
        return;
    }
    check(param == Zstd19 || param == Neural32 || param == Neural64, "Invalid inner codec");
    Block inner{Codec(param), std::move(payload)};
    transform<true>(raw, inner);
    if (block.codec == n64)
        lanes(raw, true);
    else {
        unsigned skip = data[1] + 256u * data[2];
        check(skip < cd::sector, "Bad sector alignment");
        cd::filter(raw, skip, true);
    }
}
} // namespace profiles
