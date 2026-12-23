#pragma once

#include "predictor.hpp"
#include <atomic>
#include <chrono>
#include <filesystem>
#include <fstream>
#include <iostream>
#include <numeric>
#include <random>
#include <string>
#include <thread>
#include <zlib.h>

namespace bench {
using namespace std;
using namespace tatercrunch;
namespace fs = std::filesystem;
using Clock = chrono::steady_clock;

struct Entry {
    string name;
    uint64_t offset;
    uint32_t packed, raw, crc;
    chr::Mode mode = chr::Mode::Original;
    bool cpu = false;
    bool structured = false;
    bool dictionary = false;
    bool delta = false;
    bool neural = false;
    bool wide = false;

    // Graphics order in bits 0 and 1. Bits 2 to 7 enable the optional coding stages.
    uint8_t flags() const {
        return static_cast<uint8_t>(mode) | (cpu ? 4 : 0) | (structured ? 8 : 0) |
               (dictionary ? 16 : 0) | (delta ? 32 : 0) | (neural ? 64 : 0) | (wide ? 128 : 0);
    }
    void set_flags(uint8_t value, [[maybe_unused]] unsigned limit) {
        assert(value < limit && (value & 3) <= 2);
        mode = static_cast<chr::Mode>(value & 3);
        cpu = (value & 4) != 0;
        structured = (value & 8) != 0;
        dictionary = (value & 16) != 0;
        delta = (value & 32) != 0;
        neural = (value & 64) != 0;
        wide = (value & 128) != 0;
    }
};
inline auto checksum(const Bytes &b) {
    return uint32_t(crc32(0, b.data(), b.size()));
}
template <class T> void writeval(ostream &f, T v) {
    f.write((char *)&v, sizeof(v));
}
template <class T> T readval(istream &f) {
    T v;
    f.read((char *)&v, sizeof(v));
    assert(f);
    return v;
}
template <class F> void parallel(int n, F fn) {
    vector<thread> pool;
    atomic<int> index{0};
    for (int k = 0; k < 14; k++)
        pool.emplace_back([&] {
            for (int i; (i = index.fetch_add(1)) < n;)
                fn(i);
        });
    for (auto &t : pool)
        t.join();
}
inline Bytes get(const fs::path &p) {
    ifstream f(p, ios::binary);
    Bytes x(fs::file_size(p));
    f.read((char *)x.data(), x.size());
    assert(f);
    return x;
}
inline void write_archive(const fs::path &path, const string &format, const Model &shared,
                          vector<Entry> &index, const vector<Bytes> &payload,
                          const Bytes &section = {}) {
    ofstream out(path, ios::binary);
    out.write(format.data(), 4);
    writeval(out, int(index.size()));
    writeval(out, uint64_t(0));
    writeval(out, shared);
    if (!section.empty())
        out.write((const char *)section.data(), section.size());
    for (size_t i = 0; i < index.size(); i++) {
        index[i].offset = out.tellp();
        assert(payload[i].size() == index[i].packed);
        out.write((const char *)payload[i].data(), payload[i].size());
    }
    uint64_t idxpos = out.tellp();
    for (auto &e : index) {
        writeval(out, uint16_t(e.name.size()));
        out.write(e.name.data(), e.name.size());
        writeval(out, e.offset);
        writeval(out, e.packed);
        writeval(out, e.raw);
        writeval(out, e.crc);
        if (format != "TEST")
            writeval(out, e.flags());
    }
    out.seekp(8);
    writeval(out, idxpos);
    out.close();
    assert(out);
}
inline vector<Entry> read_index(istream &input, int n, uint64_t idxpos, unsigned flag_limit) {
    vector<Entry> index;
    input.seekg(idxpos);
    for (int i = 0; i < n; i++) {
        string name(readval<uint16_t>(input), ' ');
        input.read(name.data(), name.size());
        index.push_back({name, readval<uint64_t>(input), readval<uint32_t>(input),
                         readval<uint32_t>(input), readval<uint32_t>(input)});
        if (flag_limit)
            index.back().set_flags(readval<uint8_t>(input), flag_limit);
    }
    return index;
}
} // namespace bench
