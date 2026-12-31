#pragma once

#include <cstddef>
#include <cstdint>
#include <filesystem>
#include <memory>
#include <string>
#include <vector>

// All public operations report failures via exceptions. No call deletes
// sources or overwrites an existing output. Switch archives use
// Python and PyCryptodome for reversible section encryption.
namespace taterpak {
using Path = std::filesystem::path;
using Paths = std::vector<Path>;
inline constexpr char version[] = "1.1.3";
inline constexpr unsigned revision = 7;
inline constexpr std::uint32_t default_block_size = 512u << 10;
inline constexpr std::uint32_t max_block_size = 64u << 20;

struct Metadata {
    std::string system, system_name, title, region, year, genre, developer, publisher, description;
    std::string native_id_type, native_id;
};

struct Options {
    std::string profile = "auto";
    bool wide = false;
    bool quick = false;
    bool sector_maps = true;
    unsigned threads = 0;   // 0 selects an automatic limit, 1 runs serially.
    bool fast_load = false; // Use only raw, fill, Zstandard and FLAC blocks.
    Path switch_keys;       // User-provided keys path for packing.
    Metadata metadata;
    // Powers of two from 512 KiB through 64 MiB. Larger blocks require fast_load.
    std::uint32_t block_size = default_block_size;
};

struct Member {
    std::string name, profile, sha256, reconstruction;
    std::uint64_t size = 0, stored_size = 0;
    std::uint32_t blocks = 0;
    bool expanded_cso = false; // Legacy flag for an expanded Xbox CSO or CCI.
    bool expanded_nsz = false;
    bool expanded_xcz = false;
    std::string original_extension;
    std::int64_t modified_at = 0; // Unix seconds, 0 for unknown.
};

struct Archive {
    Path path;
    unsigned width = 0;
    std::uint64_t archive_bytes = 0, restored_bytes = 0, source_bytes = 0;
    std::vector<Member> members;
    Paths outputs;
    bool verified = false;
    unsigned format_revision = 0;
    Metadata metadata;
    std::string content_id, writer;
    std::uint64_t packed_at = 0; // Unix seconds.
    std::uint32_t block_size = default_block_size;
};

std::vector<std::string> profiles();
std::string detect(const Path &file);
Archive inspect(const Path &archive); // Reads the index only.
// A positional reader for one member that needs no reconstruction.
// Keep the input file unchanged and serialize calls on the same reader.
class RangeReader {
    struct State;
    std::unique_ptr<State> state;

  public:
    explicit RangeReader(const Path &archive, std::size_t member = 0);
    ~RangeReader();
    std::uint64_t size() const noexcept;
    // A read at or past EOF returns zero. A read across EOF is short.
    std::size_t read_at(std::uint64_t offset, void *destination, std::size_t length);
};
Archive verify(const Path &archive, unsigned threads = 0);
std::vector<Archive> verify_all(const Paths &archives, unsigned threads = 0);

// Load verified bytes for an emulator, in the same order as archive.members.
// The limit covers the combined restored payload, excluding codec workspace.
struct LoadedGame {
    Archive archive;
    std::vector<std::vector<std::uint8_t>> data;
};
LoadedGame load(const Path &archive, std::uint64_t max_bytes = 64ULL << 20, unsigned threads = 0);

// Pass files or one directory. A matching BIN/CUE is one game. Existing
// names are checked for the whole batch before the first output is created.
std::vector<Archive> pack(const Paths &inputs, const Path &folder, const Options &options = {});
std::vector<Archive> unpack(const Paths &archives, const Path &folder, unsigned threads = 0);
} // namespace taterpak
