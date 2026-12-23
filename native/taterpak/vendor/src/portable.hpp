#pragma once
#include "internal.hpp"

#include <ctime>
#include <map>
#include <sys/stat.h>
#ifdef _WIN32
#include <sys/utime.h>
#else
#include <utime.h>
#endif

namespace taterpak::detail {
namespace {
constexpr size_t max_metadata = 32 * 1024;

void validate_system(const string &id) {
    require(id.size() <= 64 && id.find_first_not_of("abcdefghijklmnopqrstuvwxyz0123456789_-") == string::npos,
            "Invalid system ID");
}

void validate_text(const string &value) {
    require(value.size() <= 4096 && valid_utf8(value) &&
                none_of(value.begin(), value.end(), [](unsigned char c) { return c < 32 || c == 127; }),
            "Invalid archive metadata text");
}

// Only infer unambiguous extensions or a recognized codec profile. In
// particular a generic .bin, .iso or .zip is not evidence of a console.
void identify_metadata(Metadata &m, const Path &file, const string &profile) {
    static const map<string, string> extensions = {
        {".nes","nes"}, {".fds","nes"}, {".sfc","snes"}, {".smc","snes"}, {".n64","n64"},
        {".z64","n64"}, {".v64","n64"}, {".gb","gb"}, {".gbc","gbc"}, {".gba","gba"},
        {".nds","nds"}, {".3ds","3ds"}, {".sms","sms"}, {".gg","gamegear"}, {".vb","virtualboy"},
        {".pce","pce"}, {".a26","atari2600"}, {".a52","atari5200"}, {".a78","atari7800"}
    };
    static const map<string, string> aliases = {
        {"ps1","psx"}, {"megadrive","genesis"}, {"gg","gamegear"}, {"vb","virtualboy"},
        {"a2600","atari2600"}, {"a5200","atari5200"}, {"a7800","atari7800"},
        {"msu1","snesmsu1"}, {"64dd","n64"}
    };
    static const map<string, string> names = {
        {"nes","Nintendo Entertainment System"}, {"snes","Super Nintendo Entertainment System"},
        {"n64","Nintendo 64"}, {"psx","PlayStation"}, {"ps2","PlayStation 2"}, {"psp","PlayStation Portable"},
        {"gb","Game Boy"}, {"gbc","Game Boy Color"}, {"gba","Game Boy Advance"}, {"nds","Nintendo DS"},
        {"3ds","Nintendo 3DS"}, {"3do","3DO"}, {"virtualboy","Virtual Boy"}, {"gamecube","GameCube"},
        {"wii","Wii"}, {"xbox","Xbox"}, {"xbox360","Xbox 360"}, {"gamewatch","Game & Watch"},
        {"switch","Nintendo Switch"}, {"switch2","Nintendo Switch 2"}, {"genesis","Genesis"},
        {"sms","Master System"}, {"gamegear","Game Gear"}, {"saturn","Saturn"}, {"dreamcast","Dreamcast"},
        {"pce","PC Engine"}, {"neogeo","Neo Geo"}, {"atari2600","Atari 2600"}, {"atari5200","Atari 5200"},
        {"atari7800","Atari 7800"}, {"lynx","Atari Lynx"}, {"jaguar","Atari Jaguar"}, {"snesmsu1","SNES MSU-1"}
    };
    if (m.system.empty()) {
        if (aliases.count(profile))
            m.system = aliases.at(profile);
        else if (names.count(profile))
            m.system = profile;
        else if (extensions.count(suffix(file)))
            m.system = extensions.at(suffix(file));
    }
    validate_system(m.system);
    if (m.system_name.empty())
        m.system_name = names.count(m.system) ? names.at(m.system) : m.system;

    auto stem = file.stem().u8string();
    if (m.region.empty()) {
        for (const auto &region : {"USA","Japan","Europe","World","Australia","Canada","France","Germany",
                                   "Spain","Italy","Brazil","China","Korea","UK","Asia","USA, Europe"}) {
            if (stem.find(string("(") + region + ")") != string::npos) {
                m.region = region;
                break;
            }
        }
    }
    if (m.title.empty()) {
        auto stop = min(stem.find(" ("), stem.find(" ["));
        m.title = stop == 0 ? stem : stem.substr(0, stop);
    }
}

int64_t modified_time(const Path &file) {
#ifdef _WIN32
    struct _stat64 s{};
    return _wstat64(file.c_str(), &s) == 0 ? s.st_mtime : 0;
#else
    struct stat s{};
    return stat(file.c_str(), &s) == 0 ? s.st_mtime : 0;
#endif
}

// Apply dates only to private staging files. A filesystem with a narrower
// timestamp range can still receive the verified game.
void restore_date(const Path &file, int64_t modified) {
    if (!modified)
        return;
#ifdef _WIN32
    struct __utimbuf64 times{_time64(nullptr), modified};
    _wutime64(file.c_str(), &times);
#else
    if (int64_t(time_t(modified)) != modified)
        return;
    struct utimbuf times{time(nullptr), time_t(modified)};
    utime(file.c_str(), &times);
#endif
}

void put_text(Bytes &out, const string &text) {
    validate_text(text);
    append(out, text.size(), 2);
    append(out, text);
}

Bytes portable_index(const Metadata &m, const Paths &inputs, uint64_t source, uint64_t packed) {
    Bytes data;
    append(data, source, 8);
    append(data, packed, 8);
    put_text(data, version);
    for (const auto *s : {&m.system, &m.system_name, &m.title, &m.region, &m.year, &m.genre, &m.developer,
                          &m.publisher, &m.description})
        put_text(data, *s);
    for (const auto &p : inputs) {
        put_text(data, p.extension().u8string());
        append(data, uint64_t(modified_time(p)), 8);
    }
    require(data.size() <= max_metadata, "Too much metadata");
    return data;
}

void parse_portable(Archive &a, const Bytes &data, size_t pos) {
    require(pos <= data.size() && data.size() - pos <= max_metadata, "Metadata too large");
    auto number = [&](unsigned n) {
        require(n <= data.size() - pos, "Truncated metadata");
        auto value = le(data.data() + pos, n);
        pos += n;
        return value;
    };
    auto text = [&] {
        auto size = number(2);
        require(size <= 4096 && size <= data.size() - pos, "Bad metadata length");
        string value(view(data).substr(pos, size));
        pos += size;
        validate_text(value);
        return value;
    };
    a.source_bytes = number(8);
    a.packed_at = number(8);
    a.writer = text();
    require(!a.writer.empty() && a.packed_at > 0 && a.packed_at <= INT64_MAX &&
                a.source_bytes <= limit * a.members.size(), "Invalid source metadata");
    if (a.members.front().expanded_cso || a.members.front().expanded_nsz ||
        a.members.front().expanded_xcz)
        require(a.members.size() == 1 && a.source_bytes > 0, "Invalid converted source size");
    else
        require(a.source_bytes == a.restored_bytes, "Source size mismatch");
    auto &m = a.metadata;
    for (auto *s : {&m.system, &m.system_name, &m.title, &m.region, &m.year, &m.genre, &m.developer,
                    &m.publisher, &m.description})
        *s = text();
    validate_system(m.system);
    for (auto &member : a.members) {
        member.original_extension = text();
        const auto &ext = member.original_extension;
        require(ext.size() <= 255 && (ext.empty() || ext[0] == '.') && ext.find_first_of("/\\:") == string::npos,
                "Invalid original extension");
        member.modified_at = int64_t(number(8));
        if (member.expanded_nsz)
            require(lower(ext) == ".nsz", "NSZ source extension mismatch");
        else if (member.expanded_xcz)
            require(lower(ext) == ".xcz", "XCZ source extension mismatch");
        else if (!member.expanded_cso)
            require(ext == fs::u8path(member.name).extension().u8string(), "Source extension mismatch");
    }
    require(pos == data.size(), "Unexpected trailing index data");
}
} // namespace
} // namespace taterpak::detail
