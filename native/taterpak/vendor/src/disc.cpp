#include "internal.hpp"
#include <lz4.h>
#include <zlib.h>
#include <unordered_map>

namespace taterpak::detail {
bool xbox_volume(const Bytes &b, uint64_t size) {
    constexpr string_view magic = "MICROSOFT*XBOX*MEDIA";
    if (b.size() != 2048 || view(b).substr(0, 20) != magic || view(b).substr(2028) != magic)
        return false;
    auto start = le(b.data() + 20) * 2048, n = le(b.data() + 24);
    return start > 65536 && n && start + n <= size;
}

// Only single-part Stellar v2 Xbox images qualify. Invalid layouts fall
// back to the original container. I/O errors are propagated to the caller.
bool expand_cso(const Path &source, const Path &iso) {
    uint64_t bytes = fs::file_size(source);
    if (bytes < 24)
        return false;
    auto index = input(source);
    auto head = read(index, 24);
    auto size = le(&head[8], 8);
    if (view(head).substr(0, 4) != "CISO" || le(&head[4]) != 24 || le(&head[16]) != 2048 ||
        le(&head[20]) != 0x0202 || size % 2048 || size < 34 * 2048 || size > limit)
        return false;
    auto count = size / 2048;
    if (28 + 12 * count > bytes)
        return false;
    auto off = [](uint64_t entry) { return (entry & 0x7fffffff) * 4; };
    uint64_t last = le(at(index, 24 + count * 4, 4).data());
    if (last >> 31 || off(last) > bytes || bytes - off(last) > 1027)
        return false;
    auto src = input(source);
    uint64_t start = 28 + 4 * count;
    src.seekg(start);
    auto entry = le(at(index, 24, 4).data());
    auto out = output(iso);
    for (uint64_t i = 0; i < count; ++i) {
        auto next = le(read(index, 4).data());
        if (off(entry) != start || off(next) <= start || off(next) > start + 2048 || off(next) > bytes)
            return false;
        Bytes data(2048);
        uint64_t end = start;
        if (entry >> 31) {
            if (bytes - start < 4)
                return false;
            auto n = le(read(src, 4).data());
            if (!n || n > 2044 || start + 4 + n > bytes)
                return false;
            auto compressed = read(src, n);
            if (LZ4_decompress_safe(reinterpret_cast<const char *>(compressed.data()),
                                    reinterpret_cast<char *>(data.data()), int(n), 2048) != 2048)
                return false;
            end += 4 + n;
        } else {
            if (start + 2048 > bytes)
                return false;
            data = read(src, 2048);
            end += 2048;
        }
        bool final = i + 1 == count;
        if (((end + (final ? 0 : 3)) & ~uint64_t(3)) != off(next))
            return false;
        if (i == 32 && !xbox_volume(data, size))
            return false;
        if (!final && end < off(next))
            read(src, off(next) - end);
        write(out, data);
        entry = next;
        start = off(next);
    }
    auto trailing = bytes - uint64_t(src.tellg());
    if (trailing > 1024)
        return false;
    auto pad = read(src, trailing);
    out.close();
    return all_of(pad.begin(), pad.end(), [](auto x) { return !x; });
}

// Xbox CCI v1: https://github.com/Team-Resurgent/libCCI/blob/main/FORMAT.md
bool is_cci(const Path &file) {
    if (suffix(file) != ".cci" || fs::file_size(file) < 4)
        return false;
    auto src = input(file);
    return view(read(src, 4)) == "CCIM";
}

unsigned cci_part(const Path &file) {
    const auto number = file.stem().extension().u8string();
    if (number.size() < 2 || number.find_first_not_of("0123456789", 1) != string::npos)
        return 0;
    unsigned value = 0;
    for (size_t i = 1; i < number.size() && value <= max_cci_parts; ++i)
        value = value * 10 + unsigned(number[i] - '0');
    return value == 0 ? max_cci_parts + 1 : value;
}

Path cci_stem(const Path &file) {
    auto stem = file.stem();
    if (cci_part(file))
        stem.replace_extension();
    return stem;
}

void expand_cci(const Paths &files, const Path &iso) {
    constexpr uint64_t sector_size = 2048;
    constexpr uint64_t header_size = 32;
    constexpr uint64_t max_image_size = 16ULL << 30;
    constexpr auto invalid = "Unsupported or damaged Xbox CCI image";
    auto out = output(iso);
    uint64_t total = 0;
    for (const auto &file : files) {
        const auto bytes = fs::file_size(file);
        require(bytes >= header_size, invalid);
        auto src = input(file);
        const auto header = read(src, header_size);
        const auto size = le(&header[8], 8), index_offset = le(&header[16], 8);
        require(view(header).substr(0, 4) == "CCIM" && le(&header[4]) == header_size &&
                    le(&header[24]) == sector_size && le(&header[28]) == 0x0201 &&
                    size && size % sector_size == 0 && size <= max_image_size - total &&
                    index_offset >= header_size && index_offset <= min<uint64_t>(bytes, 0x7fffffffULL * 4) &&
                    (size / sector_size + 1) * 4 <= bytes - index_offset,
                invalid);
        total += size;
        const auto count = size / sector_size;
        const auto index = at(src, index_offset, size_t((count + 1) * 4));
        auto offset = [&](uint64_t i) { return (le(index.data() + i * 4) & 0x7fffffff) * 4; };
        require(offset(0) == header_size && offset(count) == index_offset, invalid);
        src.seekg(header_size);
        array<char, sector_size> decoded{};
        for (uint64_t i = 0, start = header_size; i < count; ++i) {
            const auto end = offset(i + 1);
            require(end > start && end <= start + sector_size, invalid);
            const auto block_bytes = read(src, size_t(end - start));
            const bool compressed = (index[i * 4 + 3] & 0x80) != 0;
            if (compressed) {
                const auto pad = block_bytes[0];
                require(pad <= 3 && block_bytes.size() > size_t(1 + pad), invalid);
                const auto payload = reinterpret_cast<const char *>(block_bytes.data() + 1);
                const int length = int(block_bytes.size() - 1 - pad);
                require(LZ4_decompress_safe(payload, decoded.data(), length, decoded.size()) == decoded.size(), invalid);
                out.write(decoded.data(), decoded.size());
            } else {
                require(block_bytes.size() == sector_size, invalid);
                write(out, block_bytes);
            }
            start = end;
        }
    }
    out.close();
    auto src = input(iso);
    for (uint64_t base : {0ULL, 0x18300000ULL, 0x0fd90000ULL}) {
        const auto location = base + 32 * sector_size;
        if (total >= location + sector_size && xbox_volume(at(src, location, sector_size), total - base))
            return;
    }
    throw runtime_error("Xbox CCI has no complete Xbox disc filesystem");
}

namespace {
constexpr uint32_t repetition = 1u << 31;
struct Run {
    uint32_t start, count, ref;
};
struct Literal {
    uint64_t offset;
    uint32_t index;
};

array<uint8_t, 3> stamp(unsigned sector) {
    auto bcd = [](unsigned v) { return uint8_t(v / 10 * 16 + v % 10); };
    unsigned frames = sector + 150;
    return {bcd(frames / 4500), bcd(frames / 75 % 60), bcd(frames % 75)};
}
bool mode2(const Bytes &b) {
    return b[0] == 0 && b[11] == 0 && b[15] == 2 &&
           all_of(b.begin() + 1, b.begin() + 11, [](auto c) { return c == 255; });
}
bool standard(const Bytes &b, unsigned index) {
    if (!mode2(b) || index >= 449850)
        return false;
    auto address = stamp(index);
    return equal(address.begin(), address.end(), b.begin() + 12);
}
} // namespace

bool compact_sectors(const Path &source, const Path &dest, Layout &l) {
    const auto &p = l.profile;
    if (!(p == "3do" || p == "xbox" || p == "wii" || p == "ps1" || p == "ps2" || p == "saturn" ||
          (p == "dreamcast" && l.track == UINT64_MAX)))
        return false;
    bool cd = p == "ps1";
    unsigned width = cd ? 2352 : 2048;
    if (l.size < 4096 || l.size % width)
        return false;
    auto in = input(source), previous = input(source);
    auto out = output(dest);
    unordered_map<size_t, Literal> seen;
    vector<Run> runs;
    uint32_t omitted = 0, crc = 0;
    Bytes cached;
    uint64_t cached_at = UINT64_MAX;
    for (uint32_t i = 0; i < l.size / width; ++i) {
        auto row = read(in, width);
        uint64_t pos = uint64_t(i) * width;
        crc = crc32(crc, row.data(), width);
        if (pos >= l.audio || (cd && !standard(row, i))) {
            write(out, row);
            continue;
        }
        // Omit only exact literal matches. For standard Mode 2 sectors the
        // sync and address can be rebuilt from the destination sector index.
        auto body = view(row).substr(cd ? 15 : 0);
        size_t key = hash<string_view>{}(body);
        auto found = seen.find(key);
        if (found != seen.end() && found->second.offset != cached_at) {
            cached_at = found->second.offset;
            cached = at(previous, cached_at, width);
        }
        if (found == seen.end() || body != view(cached).substr(cd ? 15 : 0)) {
            if (seen.size() >= 524288)
                seen.clear();
            seen[key] = {pos, i - omitted};
            write(out, row);
            continue;
        }
        auto ref = found->second.index;
        ++omitted;
        if (!runs.empty() && runs.back().start + runs.back().count == i) {
            auto &r = runs.back();
            if (ref == r.ref + r.count) {
                ++r.count;
                continue;
            }
            if (ref == (r.ref & ~repetition) && (r.count == 1 || r.ref & repetition)) {
                ++r.count;
                r.ref |= repetition;
                continue;
            }
        }
        if (runs.size() >= 1 << 20)
            return false;
        runs.push_back({i, 1, ref});
    }
    uint64_t saved = uint64_t(omitted) * width;
    if (saved <= runs.size() * 12 + 21)
        return false;
    Bytes table;
    for (auto r : runs) {
        append(table, r.start);
        append(table, r.count);
        append(table, r.ref);
    }
    append(table, l.size, 8);
    append(table, crc);
    append(table, runs.size());
    table.push_back(cd ? 1 : 0);
    append(table, "SCT1");
    write(out, table);
    out.close();
    l.size = fs::file_size(dest);
    if (l.audio != UINT64_MAX)
        l.audio -= saved;
    return true;
}

void restore_sectors(const Path &compact, ostream &out, uint64_t size) {
    auto mapfile = input(compact), literals = input(compact), refs = input(compact);
    restore_sectors(mapfile, literals, refs, fs::file_size(compact), out, size);
}

void restore_sectors(istream &mapfile, istream &literals, istream &refs, uint64_t bytes,
                     ostream &out, uint64_t size) {
    require(bytes >= 21 && bytes < size, "Bad sector map length");
    auto footer = at(mapfile, bytes - 21, 21);
    uint64_t count = le(&footer[12]);
    bool cd = footer[16] == 1;
    uint64_t width = cd ? 2352 : 2048;
    require(view(footer).substr(17) == "SCT1" && le(footer.data(), 8) == size && size % width == 0 &&
                footer[16] <= 1 && count && count <= 1 << 20 && count * 12 <= bytes - 21,
            "Bad sector footer");
    uint64_t end = bytes - 21 - count * 12;
    require(end >= width && end % width == 0, "Missing literal sectors");
    mapfile.seekg(end);
    uint64_t pos = 0, used = 0;
    uint32_t crc = 0;
    auto emit = [&](const Bytes &b) {
        crc = crc32(crc, b.data(), unsigned(b.size()));
        write(out, b);
    };
    auto copy_literals = [&](uint64_t stop) {
        require(stop >= pos && stop <= size / width && used + (stop - pos) * width <= end,
                "Invalid sector run");
        uint64_t bytes = (stop - pos) * width;
        used += bytes;
        while (bytes) {
            auto n = min(bytes, block);
            emit(read(literals, n));
            bytes -= n;
        }
        pos = stop;
    };
    for (size_t i = 0; i < count; ++i) {
        auto r = read(mapfile, 12);
        copy_literals(le(r.data()));
        auto length = le(&r[4]), ref = le(&r[8]);
        bool repeat = ref & repetition;
        auto start = (ref & ~repetition) * width;
        require(length && length <= size / width - pos && start + (repeat ? 1 : length) * width <= used,
                "Invalid sector reference");
        refs.seekg(start);
        Bytes row;
        for (uint64_t j = 0; j < length; ++j, ++pos) {
            if (!repeat || !j)
                row = read(refs, width);
            if (cd) {
                require(mode2(row) && pos < 449850, "Invalid Mode 2 reference");
                auto address = stamp(unsigned(pos));
                copy(address.begin(), address.end(), row.begin() + 12);
            }
            emit(row);
        }
    }
    copy_literals(size / width);
    require(used == end && crc == le(&footer[8]), "Sector reconstruction failed");
}
} // namespace taterpak::detail
