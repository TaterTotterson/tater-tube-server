#pragma once
#include "neural.hpp"

namespace tatercrunch {
// Each model uses only past bytes. The caller provides 24 zero bytes of
// history at the start of a block. IDs are also the temporary pack tags.
enum Machine : uint8_t { General = 0, GameBoy = 9, Snes, Arm, V810, PowerPC, Xbox = 17,
                         M68k, Sega8, Mos6502, SH2, MipsLE, Neo68k, SH4 };

inline void machine_context(Machine machine, uint32_t *key, const uint8_t *p, int i) {
    unsigned lane = i & 3;
    switch (machine) {
    case Sega8:
    case Mos6502: {
        // Four planar bytes per Sega tile row. Atari and HuC6280 code
        // also uses the instruction history in process().
        const unsigned stride = machine == Sega8 ? 4 : 8;
        const unsigned col = i % stride;
        key[7]  = mix(0x214dd311u + 256 * col + p[-int(stride)]);
        key[10] = mix(0xd0eaf913u + 256 * p[-4] + p[-1]);
        key[11] = mix(0x437db6d1u + 256 * p[-8] + p[-4]);
        key[12] = mix(0xb674ccafu + 256 * p[-16] + p[-8]);
        key[13] = mix(0x4ec93d5bu + 256 * (i & 31) + (i >= 32 ? p[-32] : p[-16]));
        break;
    }
    case M68k:
    case Neo68k:
    case SH2:
    case SH4: {
        // 16-bit instructions. On swapped Neo Geo program dumps and
        // SH-4, the high byte of the current word is still unknown.
        const bool little = machine == Neo68k || machine == SH4;
        const int half = i & 1;
        const unsigned last = p[-2 - half + int(little)];
        const unsigned top = !little && half ? p[-1] : last;
        const unsigned op = ((top >> 4) << 1) | half;
        const unsigned reg = (machine == SH2 || machine == SH4) ? top & 15 : (top >> 1) & 7;
        key[7]  = mix(0x214dd311u + 256 * half + p[-2]);
        key[10] = mix(0xd0eaf913u + 256 * op + p[-2]);
        key[11] = mix(0x437db6d1u + 256 * op + p[-1]);
        key[12] = mix(0xb674ccafu + 4096 * op + 256 * reg + p[-4]);
        key[13] = mix(0x4ec93d5bu + 256 * p[-4] + p[-2]);
        break;
    }
    case MipsLE: {
        // PSP and PS2 store the opcode in the last byte of a word.
        const unsigned prev = p[-1-int(lane)] >> 2;
        const unsigned op = (lane << 6) | prev;
        key[7]  = mix(0x214dd311u + 256 * lane + p[-4]);
        key[10] = mix(0xd0eaf913u + 256 * op + p[-4]);
        key[11] = mix(0x437db6d1u + 256 * op + p[-1]);
        key[12] = mix(0xb674ccafu + 256 * p[-8] + p[-4]);
        key[13] = mix(0x4ec93d5bu + 256 * p[-4] + p[-1]);
        break;
    }
    case GameBoy:
    case Snes: {
        // The two bitplanes of a row alternate, with a second plane
        // pair 16 bytes later in 4bpp SNES tiles.
        unsigned row = i & 15;
        key[7]  = mix(0x214dd311u + 256 * (i & 1) + p[-2]);
        key[10] = mix(0xd0eaf913u + 256 * p[-2] + p[-1]);
        key[11] = mix(0x437db6d1u + 256 * p[-16] + p[-2]);
        key[12] = mix(0xb674ccafu + 256 * p[-4] + p[-2]);
        key[13] = mix(0x4ec93d5bu + 256 * row +
                      (machine == Snes && i >= 32 ? p[-32] : p[-16]));
        break;
    }
    case Arm:
    case V810: {
        // Little-endian halfwords. Combine the previous instruction's
        // high bits with bytes in the same lane and adjacent bytes.
        unsigned hi = p[-1 - (i & 1)] >> (machine == Arm ? 3 : 2);
        unsigned op = (hi << 1) | (i & 1);
        key[7]  = mix(0x214dd311u + 256 * lane + p[-2]);
        key[10] = mix(0xd0eaf913u + 256 * op + p[-2]);
        key[11] = mix(0x437db6d1u + 256 * op + p[-1]);
        key[12] = mix(0xb674ccafu + 256 * lane + p[-4]);
        key[13] = mix(0x4ec93d5bu + 256 * p[-8] + p[-4]);
        break;
    }
    case Xbox: {
        // Xbox images mix little-endian records, pixel data and x86 code.
        // Track same-lane bytes and the position within a possible rel32
        // operand after a near call or jump. Never read an upcoming byte.
        unsigned operand = 0;
        for (int d = 1; d <= 4; ++d) {
            if (p[-d] == 0xe8 || p[-d] == 0xe9) {
                operand = d + 4 * (p[-d] & 1);
                break;
            }
        }
        key[7]  = mix(0x214dd311u + 256 * lane + p[-4]);
        key[10] = mix(0xd0eaf913u + 256 * p[-4] + p[-1]);
        key[11] = mix(0x437db6d1u + 256 * p[-8] + p[-4]);
        key[12] = mix(0xb674ccafu + 256 * (operand ? 4 + operand : lane) + p[-1]);
        key[13] = mix(0x4ec93d5bu + 256 * p[-16] + p[-4]);
        break;
    }
    case PowerPC: {
        // Big-endian instructions. Include the top six opcode bits
        // and a register field once the first two bytes are available.
        unsigned prev = p[-4 - int(lane)] >> 2;
        unsigned op = lane ? p[-int(lane)] >> 2 : prev;
        unsigned reg = lane >= 2 ? p[1-int(lane)] >> 5 : 0;
        unsigned context = (lane << 6) | op;
        key[7]  = mix(0x214dd311u + 256 * lane + p[-4]);
        key[10] = mix(0xd0eaf913u + 256 * context + p[-4]);
        key[11] = mix(0x437db6d1u + 256 * context + p[-1]);
        key[12] = mix(0xb674ccafu + 512 * context + 8 * prev + reg);
        key[13] = mix(0x4ec93d5bu + 256 * p[-8] + p[-4]);
        break;
    }
    default: break;
    }
}
} // namespace tatercrunch
