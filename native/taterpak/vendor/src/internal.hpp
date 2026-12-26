#pragma once
#include <taterpak/taterpak.hpp>
#include <algorithm>
#include <array>
#include <cstdint>
#include <fstream>
#include <memory>
#include <stdexcept>
#include <string_view>

namespace taterpak::detail {
namespace fs = std::filesystem;
using namespace std;
using Bytes = vector<uint8_t>;
using Digest = array<uint8_t, 32>;
constexpr uint64_t block = default_block_size, limit = 128ULL << 30;
constexpr unsigned sectors = 1, cube = 2, xiso = 4, nsz_input = 16, switch_plain = 32, flac = 8;
constexpr unsigned reconstruction_flags = sectors | cube | switch_plain;
constexpr uint64_t gc_capacity = 1459978240;

inline bool valid_block_size(uint64_t size) {
    return size >= block && size <= max_block_size && (size & (size - 1)) == 0;
}
inline bool fast_codec(unsigned tag) {
    return tag == 0 || tag == 1 || tag == 2 || tag == flac || tag == 16;
}

inline void require(bool ok, const string &message) {
    if (!ok)
        throw runtime_error(message);
}
inline uint64_t le(const uint8_t *p, int n = 4) {
    uint64_t v = 0;
    while (n)
        v = v * 256 + p[--n];
    return v;
}
inline void append(Bytes &b, uint64_t x, int n = 4) {
    for (int i = 0; i < n; ++i, x >>= 8)
        b.push_back(uint8_t(x));
}
inline void append(Bytes &b, const string &s) { b.insert(b.end(), s.begin(), s.end()); }
inline string lower(string s) {
    for (char &c : s)
        if (c >= 'A' && c <= 'Z')
            c += 'a' - 'A';
    return s;
}
inline string suffix(const Path &p) { return lower(p.extension().u8string()); }
inline string name(const Path &p) { return p.filename().u8string(); }
inline string_view view(const Bytes &b) {
    return b.empty() ? string_view{} : string_view(reinterpret_cast<const char *>(b.data()), b.size());
}

class Sha {
    struct State;
    unique_ptr<State> state;

  public:
    Sha();
    ~Sha();
    void update(const void *data, size_t bytes);
    void update(const Bytes &b) { update(b.data(), b.size()); }
    Digest finish();
};
Digest digest(const Bytes &);
Digest file_digest(const Path &);
string hex_digest(const Digest &);
ifstream input(const Path &);
ofstream output(const Path &);
Bytes read(istream &, size_t n);
Bytes at(istream &, uint64_t pos, size_t n);
void write(ostream &, const Bytes &);
void validate_name(const string &);
bool linked_path(const Path &);
unsigned auto_workers();
void publish(const Path &staged, const Path &destination);
void prepare_folder(const Path &folder, const Paths &sources, const Paths &targets);
bool valid_utf8(const string &);
Paths select(const Paths &, bool packing, bool allow_folder = true);
struct MemoryLimit : runtime_error {
    using runtime_error::runtime_error;
};
struct NeedsReconstruction : runtime_error {
    using runtime_error::runtime_error;
};
using PackProgress = void (*)(string_view phase, uint64_t done, uint64_t total, size_t member, size_t members);
Archive pack_game(const Paths &, const Path &, const Options &, PackProgress progress = nullptr);
Archive unpack_game(const Path &, const Path &, unsigned threads);

struct Scratch {
    Path path;
    explicit Scratch(const Path &parent = fs::temp_directory_path());
    ~Scratch();
    Scratch(const Scratch &) = delete;
    Scratch &operator=(const Scratch &) = delete;
};

struct Layout {
    string profile = "generic";
    uint64_t size = 0, audio = UINT64_MAX, track = UINT64_MAX;
    uint64_t prg = 0, cut = 0, end = 0;
    unsigned swap = 0;
    bool native_neo = false, nkit = false;
};
Layout identify(const Path &, const string &requested, const Path &cue = {});
bool valid_profile(const string &);
bool xbox_volume(const Bytes &, uint64_t size);
bool expand_cso(const Path &source, const Path &iso);
constexpr unsigned max_cci_parts = 16;
bool is_cci(const Path &file);
unsigned cci_part(const Path &file);
Path cci_stem(const Path &file);
void expand_cci(const Paths &files, const Path &iso);
bool compact_sectors(const Path &source, const Path &dest, Layout &layout);
void restore_sectors(const Path &compact, ostream &out, uint64_t size);
void restore_sectors(istream &mapfile, istream &literals, istream &refs, uint64_t bytes,
                     ostream &out, uint64_t size);
bool compact_cube(const Path &source, const Path &dest);
void restore_cube(const Path &compact, ostream &out);
void restore_cube(istream &compact, ostream &out);
inline bool switch_package(const Path &file) {
    auto ext = suffix(file);
    return ext == ".nsp" || ext == ".xci" || ext == ".nsz" || ext == ".xcz";
}
Path switch_packing_keys(const Path &configured);
Path expand_switch(const Path &source, const Path &dest_dir, const Path &keys);
Bytes decrypt_switch(const Path &source, const Path &dest, const Path &keys);
void restore_plain_switch(const Path &plain, const Bytes &sections, ostream &out);
void init_codec();
Bytes encode_block(Bytes data, const Layout &, uint64_t offset, const Options &);
Bytes decode_block(unsigned tag, Bytes data, size_t n);
} // namespace taterpak::detail
