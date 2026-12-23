#include "internal.hpp"
#include "graphics.hpp"
#include <iomanip>
#include <numeric>
#include <sstream>

namespace taterpak {
std::vector<std::string> profiles() {
    return {"auto",    "generic",   "nes",    "n64",    "ps1",     "gb",        "gbc",   "snes",
            "gba",     "nds",       "3ds",    "3do",    "vb",      "gamecube",  "wii",   "xbox",
            "xbox360", "gamewatch", "cso",    "switch", "switch2", "megadrive", "sms",   "gg",
            "saturn",  "dreamcast", "ps2",    "psp",    "pce",     "neogeo",    "a2600", "a5200",
            "a7800",   "lynx",      "jaguar", "64dd",   "msu1"};
}
std::string detect(const Path &path) { return detail::identify(path, "auto").profile; }
namespace detail {
bool valid_profile(const string &s) {
    static const auto list = profiles();
    return find(list.begin(), list.end(), s) != list.end();
}

template <size_t N> bool has(const Bytes &b, size_t pos, const char (&s)[N]) {
    return pos <= b.size() && b.size() - pos >= N - 1 &&
           view(b).substr(pos, N - 1) == string_view(s, N - 1);
}
static uint32_t big(const uint8_t *p) {
    return uint32_t(p[0]) << 24 | uint32_t(p[1]) << 16 | uint32_t(p[2]) << 8 | p[3];
}
static bool snes(const Bytes &h) {
    static constexpr unsigned modes[] = {32, 33, 34, 35, 37, 48, 49, 50, 51, 53, 58};
    return find(begin(modes), end(modes), h[21]) != end(modes) && h[61] >= 128 && h[23] >= 5 &&
           h[23] <= 15 && (le(&h[28], 2) ^ le(&h[30], 2)) == 65535;
}

static bool ps2(istream &src, const Bytes &head, uint64_t size) {
    constexpr unsigned base = 32768;
    if (size % 2048 || !has(head, base + 128, "\0\x08\x08\0") || head[base + 156] < 34)
        return false;
    auto extent = [&](const uint8_t *rec, uint64_t max_size) -> Bytes {
        auto sector = le(rec + 2), n = le(rec + 10);
        if (sector < 17 || n == 0 || n > max_size || sector * 2048 + n > size ||
            sector != big(rec + 6) || n != big(rec + 14))
            return {};
        return at(src, sector * 2048, n);
    };
    auto dir = extent(&head[base + 156], 1 << 20);
    for (size_t pos = 0; pos < dir.size();) {
        auto n = dir[pos];
        if (!n) {
            pos = (pos / 2048 + 1) * 2048;
            continue;
        }
        if (n < 34 || pos + n > dir.size() || dir[pos + 32] + 33 > n)
            return false;
        auto filename = lower(string(view(dir).substr(pos + 33, dir[pos + 32])));
        if (!(dir[pos + 25] & 2) && (filename == "system.cnf" || filename == "system.cnf;1")) {
            auto cfg = extent(&dir[pos], 65536);
            istringstream text(lower(string(view(cfg))));
            string line;
            while (getline(text, line)) {
                line.erase(
                    remove_if(line.begin(), line.end(), [](char c) { return c == ' ' || c == '\t'; }),
                    line.end());
                for (auto prefix : {"boot2=cdrom0:", "boot2=cdrom:"}) {
                    auto len = string_view(prefix).size();
                    if (line.size() > len && line.compare(0, len, prefix) == 0 &&
                        (line[len] == '\\' || line[len] == '/'))
                        return true;
                }
            }
        }
        pos += n;
    }
    return false;
}

// Never open a path from a cue. It can only identify audio in the supplied BIN.
static uint64_t audio_start(const Path &bin, const Path &cue, uint64_t size) {
    if (cue.empty() || fs::file_size(cue) > 1 << 20)
        return UINT64_MAX;
    auto in = input(cue);
    string line, word, type;
    unsigned files = 0, tracks = 0, indexed = 0;
    uint64_t previous = 0, audio = UINT64_MAX;
    while (getline(in, line)) {
        if (line.substr(0, 3) == "\xef\xbb\xbf")
            line.erase(0, 3);
        istringstream row(lower(line));
        if (!(row >> word))
            continue;
        if (word == "file") {
            string filename;
            if (++files != 1 || !(row >> quoted(filename) >> type) || filename != lower(name(bin)) ||
                type != "binary")
                return UINT64_MAX;
        } else if (word == "track") {
            unsigned track;
            if (!(row >> track >> type) || track != ++tracks ||
                type != (track == 1 ? "mode2/2352" : "audio"))
                return UINT64_MAX;
        } else if (word == "index") {
            unsigned idx, m, s, f;
            char a, b;
            if (!tracks || !(row >> idx >> m >> a >> s >> b >> f) || idx > 1 || a != ':' || b != ':' ||
                s >= 60 || f >= 75 || tracks > indexed + 1)
                return UINT64_MAX;
            uint64_t offset = ((uint64_t(m) * 60 + s) * 75 + f) * 2352;
            if (offset >= size || offset < previous || (!indexed && offset))
                return UINT64_MAX;
            if (tracks == 2 && indexed != 2)
                audio = offset;
            indexed = tracks;
            previous = offset;
        }
    }
    return files == 1 && tracks == indexed ? audio : UINT64_MAX;
}

static string detect_header(const Path &path, Layout &layout) {
    auto src = input(path);
    const auto n = layout.size;
    const auto data = read(src, min<uint64_t>(n, 17 * 2352));
    auto ext = suffix(path);
    auto u32 = [&](size_t p) { return le(data.data() + p); };
    auto alnum = [](unsigned c) {
        return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z');
    };
    if (ext == ".xci" || (n > 0xf000 && has(data, 256, "HEAD") && le(&data[304], 8) == 0xf000))
        return "generic";
    if (n >= 16 && has(data, 0, "NES\x1a")) {
        const auto h = (data[7] & 12) == 8 ? data[9] : 0;
        layout.prg = (data[6] & 4) ? 528 : 16;
        size_t program, graphics;
        if (layout.prg <= n && chr::byte_count(data[4], h & 15, 16384, n - layout.prg, program) &&
            chr::byte_count(data[5], h >> 4, 8192, n - layout.prg - program, graphics) &&
            (program || graphics)) {
            layout.cut = layout.prg + program;
            layout.end = layout.cut + graphics;
            return "nes";
        }
    }
    if (n >= 4096 && n % 4 == 0) {
        if (u32(0) == 0x40123780)
            return "n64";
        if (u32(0) == 0x12408037) {
            layout.swap = 1;
            return "n64";
        }
        if (u32(0) == 0x80371240) {
            layout.swap = 3;
            return "n64";
        }
    }
    constexpr auto pvd = 16 * 2352;
    auto sync = [&](size_t i) { return has(data, i, "\0\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\0"); };
    if (n >= 17 * 2352 && n % 2352 == 0 && sync(0) && data[15] == 2 && sync(pvd) &&
        has(data, pvd + 24, "\1CD001\1") && has(data, pvd + 32, "PLAYSTATION") &&
        view(data).substr(pvd + 43, 21).find_first_not_of(" \t\n\r") == string_view::npos)
        return "ps1";
    if (n == 1856 || n == 4096) {
        array<bool, 256> seen{};
        bool pages = true;
        for (size_t i = 0; i < n; ++i) {
            seen[data[i]] = true;
            if (i % 64 == 63 && data[i] != 128)
                pages = false;
        }
        if (pages && count(seen.begin(), seen.end(), true) > 32)
            return "gamewatch";
    }
    if (n >= 12 && n % 4 == 0 && has(data, 0, "MSU1"))
        return "msu1";
    if (n >= 512 && n % 2 == 0 && has(data, 256, "SEGA") && big(&data[4]) && big(&data[4]) < n &&
        (has(data, 260, " MEGA DRIVE") || has(data, 260, " GENESIS") || has(data, 260, " EVERDRIVE") ||
         has(data, 260, " MEGADRIVE")))
        return "megadrive";
    for (unsigned pos : {0x7ff0, 0x3ff0, 0x1ff0}) {
        if (n < pos + 16 || !has(data, pos, "TMR SEGA"))
            continue;
        unsigned region = data[pos + 15] >> 4;
        if (region >= 5 && region <= 7)
            return "gg";
        if (region == 3 || region == 4)
            return ext == ".gg" ? "gg" : "sms";
    }
    if (n >= 8192 && n % 2 == 0) {
        layout.native_neo = has(data, 256, "NEO-GEO");
        if (layout.native_neo || (has(data, 256, "EN-OEG") && data[263] == 'O'))
            return "neogeo";
    }
    if (ext == ".pce" && n >= 8192 && (n % 8192 == 0 || n % 8192 == 512)) {
        unsigned count = 0;
        for (unsigned i = 0; i < 5; ++i) {
            unsigned addr = le(&data[n % 8192 + 0x1ff6 + 2 * i], 2);
            if (addr >= 0xe000 && addr < 0xfff6) {
                ++count;
                if (i == 4 && count >= 3)
                    return "pce";
            }
        }
    }
    if (n >= 2048 && n <= 65536 && !(n & (n - 1)) && (ext == ".a26" || ext == ".a52")) {
        auto tail = at(src, n - 4, 4);
        auto v = le(tail.data(), 2) & 8191;
        if (ext == ".a26" && v >= 4096 && v < 0x1ffa)
            return "a2600";
        v = le(tail.data() + 2, 2);
        if (ext == ".a52" && v >= 0x4000 && v < 0xbffd)
            return "a5200";
    }
    if (n > 128 && has(data, 1, "ATARI7800") && big(&data[49]) == n - 128)
        return "a7800";
    if (n > 64 && has(data, 0, "LYNX") && has(data, 8, "\1\0") &&
        (u32(4) % 65536 == 256 || u32(4) % 65536 == 512 || u32(4) % 65536 == 1024))
        return "lynx";
    if ((ext == ".j64" || ext == ".rom") && (n == 2 << 20 || n == 4 << 20 || n == 6 << 20) &&
        u32(1024) == 0x04040404 && big(&data[1028]) >= 0x800000 && big(&data[1028]) < 0x800000 + n)
        return "jaguar";
    if (n >= 44 && has(data, 0, "\0PBP") && u32(8) == 40 && has(data, 40, "\0PSF") && u32(12) >= 44 &&
        u32(32) < u32(36) && u32(36) <= n) {
        bool ordered = true;
        for (unsigned p = 12; p <= 36; p += 4)
            ordered &= u32(p - 4) <= u32(p);
        if (ordered)
            return "psp";
    }
    if (n >= 17 * 2048 && has(data, 32768, "\1CD001\1")) {
        if (n % 2048 == 0 && has(data, 0, "SEGA SEGASATURN "))
            return "saturn";
        if (n % 2048 == 0 && has(data, 0, "SEGA SEGAKATANA SEGA ENTERPRISES"))
            return "dreamcast";
        if (ps2(src, data, n))
            return "ps2";
    }
    if (ext == ".cdi" && n >= 17 * 2336) {
        auto footer = at(src, n - 8, 8);
        auto size = le(&footer[4]);
        if (le(footer.data()) == 0x80000006 && size >= 8 && size < n) {
            auto first = at(src, 0, min<uint64_t>(n, 4 << 20));
            auto pos = view(first).find("SEGA SEGAKATANA SEGA ENTERPRISES");
            if (pos != string_view::npos && pos >= 8 && has(first, pos + 16 * 2336, "\1CD001\1")) {
                layout.track = pos - 8;
                return "dreamcast";
            }
        }
    }
    if (n < 4096)
        return "generic";
    if (n >= 32768 && has(data, 260, "\xce\xed\x66\x66\xcc\x0d\0\x0b") &&
        (accumulate(data.begin() + 0x134, data.begin() + 0x14e, 25) & 255) == 0)
        return data[0x143] == 128 || data[0x143] == 192 ? "gbc" : "gb";
    if (has(data, 4, "\x24\xff\xae\x51\x69\x9a\xa2\x21") && data[178] == 150 &&
        (accumulate(data.begin() + 160, data.begin() + 190, 25) & 255) == 0)
        return "gba";
    if (has(data, 192, "\x24\xff\xae\x51\x69\x9a\xa2\x21") && has(data, 348, "\x56\xcf") &&
        (data[18] == 0 || data[18] == 2 || data[18] == 3) && u32(32) >= 512 && u32(32) < n &&
        u32(44) > 0 && u32(44) <= n - u32(32))
        return "nds";
    if (n == 64931840 && has(data, 0, "\xe8\x48\xd3\x16\x10") &&
        has(data, 8, "\x0c\x18\x24\x30\x3c\x48\x54\x60"))
        return "64dd";
    auto filename = lower(name(path));
    layout.nkit = has(data, 512, "NKIT") ||
                  (filename.size() >= 9 && filename.substr(filename.size() - 9) == ".nkit.iso");
    if (all_of(data.begin(), data.begin() + 6, alnum)) {
        if (u32(28) == 0x3d9f33c2)
            return "gamecube";
        if (n >= 0x50000 && n % 2048 == 0 && le(&data[24], 8) == 0xa39e1c5d && !layout.nkit &&
            has(at(src, 0x4fffc, 4), 0, "\xc3\xf8\x1a\x8e"))
            return "wii";
    }
    if (has(data, 0, "\1ZZZZZ\1") && big(&data[76]) == 2048 && n % 2048 == 0)
        return "3do";
    if (has(data, 256, "NCSD") && u32(288) == 32 && u32(260) > 32 && n > 16384)
        return "3ds";
    if (has(data, 0, "WBFS") && data[8] == 9 && data[9] >= 15 && data[9] <= 26 && u32(536) == 0xa39e1c5d)
        return "wii";
    if (has(data, 0, "LIVE") && n >= 0xad0e && has(data, 832, "\0\0\xad\x0e\0\x0d\0\0"))
        return "xbox360";
    if (has(data, 0, "CISO") && u32(4) == 24 && u32(16) == 2048 && (data[20] == 1 || data[20] == 2))
        return "cso";
    if (ext == ".nsp" && has(data, 0, "PFS0") && !u32(12) && u32(4) && u32(8) &&
        16 + 24 * u32(4) + u32(8) < n)
        return "switch";
    if (has(data, 0, "NUP\1\x80\0\1\0\x80\0\0\0"))
        return "switch2";
    if (n >= 34 * 2048 && n % 2048 == 0 && xbox_volume(at(src, 65536, 2048), n))
        return "xbox";
    auto extra = n % 32768;
    if (extra == 0 || extra == 512) {
        for (unsigned pos : {0x7fc0, 0xffc0, 0x40ffc0})
            if (n >= pos + extra + 64 && snes(at(src, pos + extra, 64)))
                return "snes";
    }
    if (n >= 65536 && n <= 16 << 20 && !(n & (n - 1))) {
        auto tail = at(src, n - 544, 32);
        if (has(tail, 20, "\0\0\0\0\0") && tail[27] == 'V' &&
            all_of(tail.begin() + 25, tail.begin() + 31,
                   [&](uint8_t c) { return alnum(c) && c <= 'Z'; }))
            return "vb";
    }
    return "generic";
}

Layout identify(const Path &path, const string &requested, const Path &cue) {
    Layout layout;
    layout.size = fs::file_size(path);
    require(layout.size <= limit, "Member exceeds 128 GiB");
    if (requested == "generic")
        return layout;
    auto system = detect_header(path, layout);
    if (requested == "auto" || requested == system)
        layout.profile = system;
    if (layout.profile == "ps1")
        layout.audio = audio_start(path, cue, layout.size);
    return layout;
}
} // namespace detail
} // namespace taterpak
