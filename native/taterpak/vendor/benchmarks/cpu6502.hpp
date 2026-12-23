#pragma once

#include <array>
#include <cstdint>

namespace cpu6502 {

// Each row is the high nibble of a documented NMOS 6502 opcode. We only
// distinguish addressing forms relevant to predicting bytes. This scanner
// never executes instructions or follows a guessed address.
// s implied/accumulator, i immediate, r relative, z zero page, x indexed
// zero page, p indirect through zero page, a absolute, b indexed absolute,
// j direct jump/call, t indirect jump. BRK and undocumented bytes reset it.
// clang-format off
inline constexpr char forms[] =
    ".p...zz.sis..aa."  // 00-0F
    "rp...xx.sb...bb."  // 10-1F
    "jp..zzz.sis.aaa."  // 20-2F
    "rp...xx.sb...bb."  // 30-3F
    "sp...zz.sis.jaa."  // 40-4F
    "rp...xx.sb...bb."  // 50-5F
    "sp...zz.sis.taa."  // 60-6F
    "rp...xx.sb...bb."  // 70-7F
    ".p..zzz.s.s.aaa."  // 80-8F
    "rp..xxx.sbs..b.."  // 90-9F
    "ipi.zzz.sis.aaa."  // A0-AF
    "rp..xxx.sbs.bbb."  // B0-BF
    "ip..zzz.sis.aaa."  // C0-CF
    "rp...xx.sb...bb."  // D0-DF
    "ip..zzz.sis.aaa."  // E0-EF
    "rp...xx.sb...bb."; // F0-FF
// clang-format on
static_assert(sizeof(forms) == 257);

enum Role : uint8_t {
    Opcode,
    Immediate,
    Branch,
    ZeroPage,
    Indirect,
    Low,
    High,
    JumpLow,
    JumpHigh,
    Count
};

constexpr Role operand(char form) {
    switch (form) {
    case 'i':
        return Immediate;
    case 'r':
        return Branch;
    case 'z':
    case 'x':
        return ZeroPage;
    case 'p':
        return Indirect;
    case 'j':
        return JumpLow;
    case 'a':
    case 'b':
    case 't':
        return Low;
    default:
        return Opcode;
    }
}

// Use only past bytes. An incorrect instruction boundary costs bits but
// cannot change the output. Four plausible opcodes enable prediction.
struct History {
    Role next = Opcode;
    uint32_t ops = 0;
    std::array<uint8_t, Count> last{};
    unsigned streak = 0;

    bool active() const {
        return streak >= 4;
    }

    // Both encoder and decoder call this after completing a byte.
    void observe(uint8_t byte) {
        last[next] = byte;
        if (next == Opcode) {
            const char form = forms[byte];
            if (form == '.') {
                streak = 0;
                ops = 0;
                return;
            }
            ops = (ops << 8) | byte;
            ++streak;
            next = operand(form);
        } else if (next == Low) {
            next = High;
        } else if (next == JumpLow) {
            next = JumpHigh;
        } else {
            next = Opcode;
        }
    }

    // Specialize the seven normally spaced histories, leaving byte orders
    // 0..6 and the match predictor intact. No extra model travels on disk.
    std::array<uint32_t, 7> keys(uint8_t prev) const {
        const uint32_t op = ops & 255, prior = (ops >> 8) & 255;
        const uint32_t family = uint8_t(forms[op]);
        const uint32_t tag = uint32_t(next) << 24;
        return {tag,
                tag | op,
                tag | (ops & 65535),
                tag | (ops & 0xffffff),
                tag | (family << 8) | prev,
                tag | (family << 8) | last[next],
                tag | (uint32_t(forms[prior]) << 8) | op};
    }
};
} // namespace cpu6502
