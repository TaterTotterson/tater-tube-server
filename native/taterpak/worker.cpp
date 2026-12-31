// Private, bounded codec process. Keep the TPKX parser and reconstruction
// routines in the same translation unit as their upstream implementation.
// No untrusted host path is sent over the protocol. stdin is an already
// opened regular archive. Range reads can pass the opened archive on fd 3.
#include "vendor/src/archive.cpp"
#include <charconv>
#include <cstdlib>
#include <cstring>
#include <iostream>
#include <iomanip>
#include <sys/stat.h>
#include <unistd.h>

using namespace taterpak;
using namespace taterpak::detail;

namespace {
// Reopening /dev/fd/0 fails for some external macOS volumes. Use positional
// reads on the already opened descriptor supplied by the server instead.
class ArchiveBuffer final : public streambuf {
    int fd;
    array<char, 64 * 1024> bytes{};
    int64_t base = 0, length = 0;
    int64_t current() const { return base + (gptr() - eback()); }

    int_type underflow() override {
        if (gptr() < egptr())
            return traits_type::to_int_type(*gptr());
        base = current();
        ssize_t n;
        do { n = pread(fd, bytes.data(), bytes.size(), base); }
        while (n < 0 && errno == EINTR);
        if (n <= 0)
            return traits_type::eof();
        setg(bytes.data(), bytes.data(), bytes.data() + n);
        return traits_type::to_int_type(*gptr());
    }

    pos_type seekoff(off_type offset, ios_base::seekdir way, ios_base::openmode) override {
        int64_t from = way == ios_base::beg ? 0 : way == ios_base::end ? length : current();
        if (offset < -from || offset > length - from)
            return pos_type(off_type(-1));
        auto target = from + offset;
        if (target >= base && target <= base + (egptr() - eback()))
            setg(bytes.data(), bytes.data() + (target - base), egptr());
        else {
            base = target;
            setg(bytes.data(), bytes.data(), bytes.data());
        }
        return pos_type(target);
    }
    pos_type seekpos(pos_type position, ios_base::openmode mode) override {
        return seekoff(off_type(position), ios_base::beg, mode);
    }

  public:
    explicit ArchiveBuffer(int descriptor) : fd(descriptor) {
        struct stat info{};
        require(fstat(fd, &info) == 0 && S_ISREG(info.st_mode) && info.st_size >= 0,
                "Archive input must be a regular file");
        length = info.st_size;
        setg(bytes.data(), bytes.data(), bytes.data());
    }
};

void info(const Index &ix) {
    const auto &a = ix.info;
    const auto &m = a.metadata;
    cout << "{\"blockSize\":" << a.block_size
         << ",\"metadata\":{\"system\":" << quoted(m.system) << ",\"systemName\":" << quoted(m.system_name)
         << ",\"title\":" << quoted(m.title) << ",\"region\":" << quoted(m.region)
         << ",\"genre\":" << quoted(m.genre) << ",\"year\":" << quoted(m.year)
         << ",\"developer\":" << quoted(m.developer) << ",\"publisher\":" << quoted(m.publisher)
         << ",\"description\":" << quoted(m.description)
         << ",\"nativeIDType\":" << quoted(m.native_id_type) << ",\"nativeID\":" << quoted(m.native_id)
         << ",\"writer\":" << quoted(a.writer)
         << ",\"contentID\":" << quoted(a.content_id) << ",\"sourceBytes\":" << a.source_bytes
         << ",\"packedAt\":" << a.packed_at << "},\"members\":[";
    for (size_t i = 0; i < ix.rows.size(); i++) {
        const auto &m = a.members[i];
        if (i) cout << ",";
        const auto flags = ix.rows[i].flags;
        cout << "{\"name\":" << quoted(m.name) << ",\"size\":" << m.size
             << ",\"originalExtension\":" << quoted(m.original_extension) << ",\"modifiedAt\":" << m.modified_at
             << ",\"sha256\":" << quoted(m.sha256) << ",\"mapped\":"
             << ((flags & reconstruction_flags) ? "true" : "false")
             << ",\"reconstruction\":" << quoted(m.reconstruction) << "}";
    }
    cout << "]}";
}

void append_reference(Bytes &data, const BlockReference &ref) {
    append(data, ref.offset, 8);
    append(data, ref.length);
    data.insert(data.end(), ref.hash.begin(), ref.hash.end());
}

// The archive has a single payload digest. Authenticate the compressed bytes
// once, then retain a SHA-256 per encoded record for later positional reads.
// Do not send even the first reference to the caller until the digest matches.
void plan_switch(istream &in, const Index &ix, const char *member_hash) {
    require(ix.rows.size() == 1 && (ix.rows[0].flags & switch_plain), "Needs Switch reconstruction");
    const auto &row = ix.rows[0];
    uint64_t remaining = row.info.size, pos = 0;
    struct Reference { uint32_t decoded, length; Digest hash; };
    map<uint64_t, Reference> records;
    Bytes result;
    Sha payload;
    require(row.info.sha256 == member_hash, "Changed member digest");
    for (auto off : row.offsets) {
        uint32_t n = uint32_t(min<uint64_t>(remaining, ix.info.block_size));
        auto [it, first] = records.try_emplace(off);
        auto &ref = it->second;
        if (first) {
            require(off == pos, "Nonconsecutive record");
            auto r = record(in, n, ix.info.block_size, &payload);
            Bytes header;
            append(header, n);
            header.push_back(uint8_t(r.tag));
            append(header, r.data.size());
            Sha sum;
            sum.update(header);
            sum.update(r.data);
            ref = {n, uint32_t(stream_size + r.data.size()), sum.finish()};
            pos += ref.length;
        }
        require(ref.decoded == n, "Conflicting block length");
        append_reference(result, {ix.base + off, ref.length, ref.hash});
        remaining -= n;
    }
    auto expected = read(in, 32);
    auto hash = payload.finish();
    require(pos == ix.bytes && !remaining && equal(hash.begin(), hash.end(), expected.begin()) &&
            in.peek() == EOF && !in.bad(), "Payload SHA-256 mismatch");
    result.insert(result.end(), row.switch_sections.begin(), row.switch_sections.end());
    write(cout, result);
}

void plan_direct(istream &in, const Index &ix, const char *member_hash) {
    require(ix.rows.size() == 1, "Expected one seekable member");
    if (member_hash)
        require(ix.rows[0].info.sha256 == member_hash, "Changed member digest");
    auto refs = direct_plan(in, ix, 0, member_hash != nullptr);
    Bytes result;
    for (const auto &ref : refs)
        append_reference(result, ref);
    write(cout, result);
}

void plan_stream(istream &in, const Index &ix) {
    vector<BlockReference> refs;
    validate_payload(in, ix, nullptr, &refs, ix.rows.size());
    Bytes result;
    for (const auto &row : ix.rows)
        append(result, row.offsets.size());
    for (const auto &ref : refs)
        append_reference(result, ref);
    write(cout, result);
}

BlockReference read_reference(istream &in) {
    auto bytes = read(in, 12 + Digest{}.size());
    BlockReference ref{le(bytes.data(), 8), uint32_t(le(bytes.data() + 8)), {}};
    copy_n(bytes.data() + 12, ref.hash.size(), ref.hash.begin());
    return ref;
}

void stream_member(const char *name, const char *hash, uint64_t size) {
    ArchiveBuffer buffer(3);
    istream archive(&buffer);
    const auto ix = parse(archive, Path("/dev/fd/3"));
    const auto row = find_if(ix.rows.begin(), ix.rows.end(), [&](const Entry &e) {
        return e.info.name == name;
    });
    require(row != ix.rows.end() && row->info.sha256 == hash && row->info.size == size,
            "Archive member changed");
    require(!(row->flags & switch_plain), "Use the Switch range reader for this member");
    vector<BlockReference> refs;
    refs.reserve(row->offsets.size());
    for (const auto offset : row->offsets) {
        auto ref = read_reference(cin);
        require(ref.offset == ix.base + offset, "Archive member layout changed");
        refs.push_back(ref);
    }
    require(cin.peek() == EOF && !cin.bad(), "Unexpected stream references");
    stream_verified_member(archive, ix, *row, refs, cout, 2);
}

void read_blocks(uint64_t bytes, uint64_t block_bytes) {
    require(valid_block_size(block_bytes), "Invalid block size");
    auto max_window = block_bytes == block ? 8 * block : block_bytes;
    require(bytes > 0 && bytes <= max_window, "Invalid range size");
    ArchiveBuffer buffer(3);
    istream archive(&buffer);
    init_codec();
    vector<future<Bytes>> jobs;
    while (bytes) {
        auto ref = read_reference(cin);
        auto size = min(bytes, block_bytes);
        auto encoded = checked_block(archive, ref, size);
        jobs.push_back(async(launch::async, decode_checked_block, std::move(encoded), size));
        bytes -= size;
    }
    require(cin.peek() == EOF && !cin.bad(), "Unexpected range references");
    for (auto &job : jobs)
        write(cout, job.get());
}

void run(int argc, char **argv) {
    require(argc >= 2, "Missing task");
    string op = argv[1];
    if (op == "--version" && argc == 2) {
        init_codec();
        cout << "TaterPak " << version << " worker (TPKX revisions 5, 6 and " << revision << ")\n";
        return;
    }
    if (op == "pack" && (argc == 5 || argc == 6 || argc == 14 || argc == 15 || argc == 16 || argc == 17)) {
        Options opts;
        if (argc == 6 || argc == 15 || argc == 17) {
            const auto value = argv[argc - 1];
            const auto end = value + strlen(value);
            auto parsed = from_chars(value, end, opts.block_size);
            require(parsed.ec == errc{} && parsed.ptr == end && valid_block_size(opts.block_size),
                    "Invalid TaterPak block size");
        }
        if (const char *value = getenv("TATERPAK_PACK_THREADS")) {
            auto end = value + strlen(value);
            auto parsed = from_chars(value, end, opts.threads);
            require(parsed.ec == errc{} && parsed.ptr == end && opts.threads > 0,
                    "Invalid TaterPak packing thread count");
        }
        string mode = argv[2];
        opts.fast_load = mode == "fast";
        opts.wide = mode == "64";
        require(opts.fast_load || opts.wide || mode == "32", "Invalid mode");
        if (auto keys = getenv("TATERPAK_SWITCH_KEYS"); keys && *keys)
            opts.switch_keys = fs::u8path(keys);
        if (argc >= 14) {
            auto &m = opts.metadata;
            m.system = argv[5];
            m.system_name = argv[6];
            m.title = argv[7];
            m.region = argv[8];
            m.year = argv[9];
            m.genre = argv[10];
            m.developer = argv[11];
            m.publisher = argv[12];
            m.description = argv[13];
            if (argc >= 16) {
                m.native_id_type = argv[14];
                m.native_id = argv[15];
            }
            if (m.system == "switch") {
                // Preserve all package bytes and use the padding hint for
                // recognized NSPs.
                opts.profile = "switch";
                opts.sector_maps = false;
            }
        }
        // The private input folder contains one game and its parts.
        Paths files;
        for (const auto &item : fs::directory_iterator(argv[3]))
            files.push_back(item.path());
        require(!files.empty() && files.size() <= max_cci_parts, "Invalid input count");
        if (any_of(files.begin(), files.end(), switch_package))
            require(opts.switch_keys.is_absolute(),
                    "Switch packing requires TATERPAK_SWITCH_KEYS to point to a readable prod.keys file");
        PackProgress progress = nullptr;
        if (getenv("TATERPAK_PACK_PROGRESS")) {
            progress = [](string_view phase, uint64_t done, uint64_t total, size_t member, size_t members) {
                cout << "TPAK-PROGRESS " << phase << ' ' << done << ' ' << total << ' ' << member << ' '
                     << members << endl;
            };
        }
        pack_game(files, argv[4], opts, progress);
        return;
    }
    if (op == "read-direct" && (argc == 3 || argc == 4)) {
        read_blocks(stoull(argv[2]), argc == 4 ? stoull(argv[3]) : block);
        return;
    }
    if (op == "stream-member" && argc == 5) {
        stream_member(argv[2], argv[3], stoull(argv[4]));
        return;
    }

    const Path file("/dev/fd/0");
    ArchiveBuffer buffer(STDIN_FILENO);
    istream in(&buffer);
    in.seekg(0);
    auto ix = parse(in, file);
    if (op == "info" && argc == 2) {
        info(ix);
    } else if (op == "plan" && (argc == 2 || argc == 3)) {
        plan_direct(in, ix, argc == 3 ? argv[2] : nullptr);
    } else if (op == "plan-switch" && argc == 3) {
        plan_switch(in, ix, argv[2]);
    } else if (op == "plan-stream" && argc == 2) {
        plan_stream(in, ix);
    } else {
        require(argc >= 3 && ix.info.restored_bytes == stoull(argv[2]), "Changed size");
        if (op == "verify" && argc == 3) {
            restore_parsed(in, std::move(ix), 2);
        } else if (op == "load" && argc == 3) {
            vector<Bytes> buffers;
            auto size = ix.info.restored_bytes;
            restore_parsed(in, std::move(ix), 2, {}, &buffers, size);
            for (const auto &b : buffers) write(cout, b);
        } else if (op == "restore" && argc == 4) {
            Paths outputs;
            for (const auto &m : ix.info.members)
                outputs.push_back(fs::u8path(argv[3]) / fs::u8path(m.name));
            restore_parsed(in, std::move(ix), 2, outputs);
        } else {
            throw invalid_argument("Unknown task");
        }
    }
}
} // namespace

int main(int argc, char **argv) {
    try {
        ios::sync_with_stdio(false);
        run(argc, argv);
        cout.flush();
        return cout ? 0 : 1;
    } catch (const exception &e) {
        cerr << e.what() << "\n";
        return 1;
    }
}
