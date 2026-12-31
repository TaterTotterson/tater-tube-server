#pragma once
#include "internal.hpp"

#include <ctime>
#include <fstream>
#include <iomanip>
#include <map>
#include <set>
#include <sstream>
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

void validate_native_id(const Metadata &m) {
    require(m.native_id.empty() == m.native_id_type.empty(), "Native ID needs both type and value");
    if (m.native_id.empty()) return;
    auto hex = [](char c) { return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'F'); };
    auto code = [](char c) { return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z'); };
    bool valid = (m.native_id_type == "title_id" && (m.native_id.size() == 8 || m.native_id.size() == 16) &&
                  all_of(m.native_id.begin(), m.native_id.end(), hex)) ||
                 (m.native_id_type == "game_code" && m.native_id.size() == 4 &&
                  all_of(m.native_id.begin(), m.native_id.end(), code)) ||
                 (m.native_id_type == "disc_id" && m.native_id.size() == 6 &&
                  all_of(m.native_id.begin(), m.native_id.end(), code));
    require(valid, "Invalid native ID or type");
}

uint16_t crc16(const unsigned char *data, size_t size) {
    uint16_t crc = 0xffff;
    for (size_t i = 0; i < size; ++i) {
        crc ^= data[i];
        for (int bit = 0; bit < 8; ++bit)
            crc = (crc >> 1) ^ (crc & 1 ? 0xa001 : 0);
    }
    return crc;
}

uint32_t xbox_xiso_title_id(const Path &file) {
    std::error_code error;
    auto length = fs::file_size(file, error);
    if (error || length > (16ULL << 30)) return 0;
    ifstream in(file, ios::binary);
    if (!in) return 0;
    auto read_at = [&](uint64_t offset, unsigned char *out, size_t count) {
        if (offset > length || count > length - offset) return false;
        in.clear();
        in.seekg(offset);
        return bool(in.read(reinterpret_cast<char *>(out), count));
    };
    constexpr string_view magic = "MICROSOFT*XBOX*MEDIA";
    for (uint64_t base : {uint64_t(0), uint64_t(0x18300000), uint64_t(0x0fd90000)}) {
        array<unsigned char, 2048> volume{};
        if (!read_at(base + 32 * 2048, volume.data(), volume.size()) ||
            string_view(reinterpret_cast<const char *>(volume.data()), 20) != magic ||
            string_view(reinterpret_cast<const char *>(volume.data() + 2028), 20) != magic)
            continue;
        auto sector = le(volume.data() + 20), size = le(volume.data() + 24);
        uint64_t start = base + sector * 2048;
        if (sector <= 32 || size < 14 || size > (1 << 20) || start > length || size > length - start)
            continue;
        Bytes directory(size);
        if (!read_at(start, directory.data(), directory.size())) continue;
        vector<size_t> pending{0};
        set<size_t> seen;
        while (!pending.empty() && seen.size() < 4096) {
            size_t off = pending.back();
            pending.pop_back();
            if (off + 14 > directory.size() || !seen.insert(off).second) continue;
            const auto *p = directory.data() + off;
            if (all_of(p, p + 14, [](unsigned char c) { return c == 0xff; })) continue;
            auto n = p[13];
            if (!n || n > 42 || n > directory.size() - off - 14) continue;
            string filename(reinterpret_cast<const char *>(p + 14), n);
            if (!(p[12] & 0x10) && lower(filename) == "default.xbe") {
                auto image_sector = le(p + 4), image_size = le(p + 8);
                uint64_t image_start = base + image_sector * 2048;
                array<unsigned char, 0x11c> xbe{};
                if (image_sector <= 32 || image_size < xbe.size() ||
                    image_start > length || image_size > length - image_start ||
                    !read_at(image_start, xbe.data(), xbe.size()) ||
                    string_view(reinterpret_cast<const char *>(xbe.data()), 4) != "XBEH")
                    return 0;
                auto image_base = le(xbe.data() + 0x104), certificate = le(xbe.data() + 0x118);
                if (certificate < image_base) return 0;
                uint64_t title_offset = uint64_t(certificate - image_base) + 8;
                array<unsigned char, 4> title{};
                if (title_offset > (1 << 20) || title_offset + title.size() > image_size ||
                    !read_at(image_start + title_offset, title.data(), title.size()))
                    return 0;
                return uint32_t(le(title.data()));
            }
            for (auto child : {le(p, 2), le(p + 2, 2)})
                if (child && child != 0xffff && uint64_t(child) * 4 < directory.size())
                    pending.push_back(size_t(child) * 4);
        }
    }
    return 0;
}

void identify_native_id(Metadata &m, const Path &file) {
    if (!m.native_id.empty() || !m.native_id_type.empty()) {
        validate_native_id(m);
        return;
    }
    ifstream in(file, ios::binary);
    if (!in) return;
    array<unsigned char, 0x200> header{};
    in.read(reinterpret_cast<char *>(header.data()), header.size());
    auto size = size_t(in.gcount());
    auto code = [](const unsigned char *p, size_t n) {
        return all_of(p, p + n, [](unsigned char c) { return (c >= 'A' && c <= 'Z') ||
                   (c >= '0' && c <= '9'); });
    };
    if (m.system == "xbox") {
        auto id = xbox_xiso_title_id(file);
        if (id) {
            ostringstream text;
            text << uppercase << hex << setw(8) << setfill('0') << id;
            m.native_id_type = "title_id";
            m.native_id = text.str();
        }
    } else if (m.system == "xbox360") {
        Path god_header = file;
        auto filename = name(file);
        if (file.parent_path().extension() == ".data" && filename.size() == 8 &&
            filename.substr(0, 4) == "Data" &&
            all_of(filename.begin() + 4, filename.end(), [](unsigned char c) { return c >= '0' && c <= '9'; })) {
            god_header = file.parent_path();
            god_header.replace_extension();
        }
        if (god_header.parent_path().filename() == "00007000") {
            ifstream god(god_header, ios::binary);
            array<unsigned char, 0x364> data{};
            if (god && god.read(reinterpret_cast<char *>(data.data()), data.size()).gcount() == data.size() &&
                equal(data.begin(), data.begin() + 4, "LIVE") &&
                data[0x340] == 0 && data[0x341] == 0 && data[0x342] == 0xad && data[0x343] == 0x0e &&
                data[0x344] == 0 && data[0x345] == 0 && data[0x346] == 0x70 && data[0x347] == 0) {
                uint32_t id = (uint32_t(data[0x360]) << 24) | (uint32_t(data[0x361]) << 16) |
                              (uint32_t(data[0x362]) << 8) | data[0x363];
                if (id) {
                    ostringstream text;
                    text << uppercase << hex << setw(8) << setfill('0') << id;
                    m.native_id_type = "title_id";
                    m.native_id = text.str();
                }
            }
        }
    } else if (m.system == "switch") {
        auto stem = file.stem().u8string();
        for (size_t start = stem.find('['); start != string::npos; start = stem.find('[', start + 1)) {
            if (start + 17 >= stem.size() || stem[start + 17] != ']') continue;
            auto id = stem.substr(start + 1, 16);
            if (all_of(id.begin(), id.end(), [](unsigned char c) {
                    return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'F') || (c >= 'a' && c <= 'f');
                }) && id != "0000000000000000") {
                transform(id.begin(), id.end(), id.begin(), [](unsigned char c) { return char(toupper(c)); });
                m.native_id_type = "title_id";
                m.native_id = id;
                break;
            }
        }
    } else if (m.system == "3ds" && suffix(file) == ".cia" && size >= 0x20 &&
        le(header.data(), 4) == 0x2020) {
        auto cert = le(header.data() + 8, 4);
        auto ticket = le(header.data() + 12, 4);
        auto tmd = le(header.data() + 16, 4);
        auto align = [](uint64_t n) { return (n + 0x3f) & ~uint64_t(0x3f); };
        uint64_t start = align(align(align(0x2020) + cert) + ticket);
        std::error_code error;
        uint64_t file_size = fs::file_size(file, error);
        if (!error && tmd >= 0x204 && start <= file_size && tmd <= file_size - start) {
            array<unsigned char, 4> signature{};
            in.seekg(start);
            in.read(reinterpret_cast<char *>(signature.data()), signature.size());
            if (in.gcount() == 4) {
                uint32_t kind = (uint32_t(signature[0]) << 24) | (uint32_t(signature[1]) << 16) |
                                (uint32_t(signature[2]) << 8) | signature[3];
                uint64_t signed_size = kind == 0x10003 || kind == 0x10000 ? 0x240 :
                                       kind == 0x10004 || kind == 0x10001 ? 0x140 : 0;
                if (signed_size && signed_size + 0xc4 <= tmd) {
                    array<unsigned char, 8> id{};
                    in.seekg(start + signed_size + 0x4c);
                    in.read(reinterpret_cast<char *>(id.data()), id.size());
                    if (in.gcount() == 8 && any_of(id.begin(), id.end(), [](unsigned char b) { return b != 0; })) {
                        ostringstream text;
                        for (auto byte : id)
                            text << uppercase << hex << setw(2) << setfill('0') << unsigned(byte);
                        m.native_id_type = "title_id";
                        m.native_id = text.str();
                    }
                }
            }
        }
    } else if (m.system == "3ds" && size >= 0x120 &&
        equal(header.begin() + 0x100, header.begin() + 0x104, "NCSD")) {
        auto id = le(header.data() + 0x108, 8);
        if (id) {
            ostringstream text;
            text << uppercase << hex << setw(16) << setfill('0') << id;
            m.native_id_type = "title_id";
            m.native_id = text.str();
        }
    } else if (m.system == "3ds" && size >= 0x120 &&
               equal(header.begin() + 0x100, header.begin() + 0x104, "NCCH")) {
        auto id = le(header.data() + 0x118, 8);
        if (id) {
            ostringstream text;
            text << uppercase << hex << setw(16) << setfill('0') << id;
            m.native_id_type = "title_id";
            m.native_id = text.str();
        }
    } else if (m.system == "nds" && size >= 0x160 && code(header.data() + 0x0c, 4) &&
               crc16(header.data() + 0xc0, 0x9c) == le(header.data() + 0x15c, 2) &&
               crc16(header.data(), 0x15e) == le(header.data() + 0x15e, 2)) {
        m.native_id_type = "game_code";
        m.native_id.assign(reinterpret_cast<const char *>(header.data() + 0x0c), 4);
    } else if (m.system == "gba" && size >= 0xc0 && header[0xb2] == 0x96 &&
               code(header.data() + 0xac, 4)) {
        unsigned check = 0;
        for (size_t i = 0xa0; i <= 0xbc; ++i) check -= header[i];
        if (uint8_t(check - 0x19) == header[0xbd]) {
            m.native_id_type = "game_code";
            m.native_id.assign(reinterpret_cast<const char *>(header.data() + 0xac), 4);
        }
    } else if ((m.system == "gamecube" || m.system == "wii") && size >= 0x20 &&
               code(header.data(), 6) &&
               ((m.system == "gamecube" && header[0x1c] == 0xc2 && header[0x1d] == 0x33 &&
                 header[0x1e] == 0x9f && header[0x1f] == 0x3d) ||
                (m.system == "wii" && header[0x18] == 0x5d && header[0x19] == 0x1c &&
                 header[0x1a] == 0x9e && header[0x1b] == 0xa3))) {
        m.native_id_type = "disc_id";
        m.native_id.assign(reinterpret_cast<const char *>(header.data()), 6);
    }
    validate_native_id(m);
}

// Only infer unambiguous extensions or a recognized codec profile. In
// particular a generic .bin, .iso or .zip is not evidence of a console.
void identify_metadata(Metadata &m, const Path &file, const string &profile) {
    static const map<string, string> extensions = {
        {".nes","nes"}, {".fds","nes"}, {".sfc","snes"}, {".smc","snes"}, {".n64","n64"},
        {".z64","n64"}, {".v64","n64"}, {".gb","gb"}, {".gbc","gbc"}, {".gba","gba"},
        {".nds","nds"}, {".3ds","3ds"}, {".cia","3ds"}, {".cxi","3ds"}, {".sms","sms"}, {".gg","gamegear"}, {".vb","virtualboy"},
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
    identify_native_id(m, file);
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
    if (!m.native_id.empty()) {
        validate_native_id(m);
        put_text(data, m.native_id_type);
        put_text(data, m.native_id);
    }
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
    if (a.format_revision >= 7) {
        m.native_id_type = text();
        m.native_id = text();
        validate_native_id(m);
        require(!m.native_id.empty(), "Revision 7 requires a native ID");
    }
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
