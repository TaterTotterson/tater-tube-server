#include <set>
#include "internal.hpp"
#include "portable.hpp"

#include <atomic>
#include <chrono>
#include <cstring>
#include <deque>
#include <functional>
#include <future>
#include <limits>
#include <map>
#include <thread>

namespace taterpak {
namespace detail {
unsigned auto_workers() {
    return clamp(thread::hardware_concurrency(), 1u, unsigned(TATERPAK_AUTO_THREADS));
}

namespace {
constexpr unsigned fixed_block_revision = 5, header_size = 12, block_size_field = 4;
constexpr unsigned entry_size = 52, stream_size = 9;
constexpr uint64_t index_limit = 2 * (entry_size + 255 + 32 + 8 * (limit / block)) + max_metadata + 4 * 1024 * 1024;
struct Entry {
    Member info;
    unsigned flags = 0;
    Digest sha{};
    vector<uint64_t> offsets;
    Bytes switch_sections;
};
struct Index {
    Archive info;
    vector<Entry> rows;
    uint64_t base = 0, bytes = 0;
};

unsigned parallelism(unsigned requested) {
    require(requested <= 32, "Use 1 to 32 threads, or 0 for automatic selection");
    return requested ? requested : auto_workers();
}

unsigned block_workers(unsigned workers, uint64_t size) {
    // Bound the decoded bytes queued at once as block sizes grow.
    return min(workers, unsigned((256ULL << 20) / size));
}

// Run small independent games concurrently. A large game owns the whole
// budget for its block queue. Never multiply file workers by block workers.
template <class Handler>
vector<Archive> schedule(const vector<uint64_t> &sizes, unsigned requested, Handler run) {
    unsigned budget = parallelism(requested);
    auto batch_budget = requested ? budget : min(4u, budget);
    vector<Archive> rows(sizes.size());
    for (size_t begin = 0; begin < sizes.size();) {
        if (sizes[begin] > block || budget == 1) {
            rows[begin] = run(begin, budget);
            ++begin;
            continue;
        }
        size_t end = begin + 1;
        while (end < sizes.size() && sizes[end] <= block)
            ++end;
        atomic<size_t> next{begin};
        auto worker = [&] {
            try {
                for (;;) {
                    size_t i = next.fetch_add(1);
                    if (i >= end)
                        break;
                    rows[i] = run(i, 1);
                }
            } catch (...) {
                next.store(end);
                throw;
            }
        };
        vector<future<void>> pool;
        for (size_t i = 1; i < min<size_t>(batch_budget, end - begin); ++i)
            pool.push_back(async(launch::async, worker));
        worker();
        for (auto &job : pool)
            job.get();
        begin = end;
    }
    return rows;
}

bool paired(const string &first, const string &second) {
    auto a = fs::u8path(first), b = fs::u8path(second);
    return a.stem() == b.stem() && ((suffix(a) == ".bin" && suffix(b) == ".cue") ||
                                    (suffix(a) == ".cue" && suffix(b) == ".bin"));
}

Index parse(istream &src, const Path &path) {
    auto head = read(src, header_size);
    require(view(head).substr(0, 4) == "TPKX", "Expected an experimental TPKX archive");
    if (head[4] != fixed_block_revision && head[4] != 6 && head[4] != revision)
        throw runtime_error("Unsupported TPKX revision " + to_string(head[4]) +
                            " (expected 5, 6 or " + to_string(revision) + ")");
    auto count = le(&head[6], 2), length = le(&head[8]);
    require((head[5] == 32 || head[5] == 64) && (count == 1 || count == 2) && length <= index_limit,
            "Bad TPKX header");
    Index ix;
    if (head[4] >= 6) {
        auto geometry = read(src, block_size_field);
        auto size = le(geometry.data());
        require((head[4] == 6 ? (head[5] == 32 && size > block) :
                (size == block || head[5] == 32)) && valid_block_size(size),
                "Invalid TPKX block size or width");
        ix.info.block_size = uint32_t(size);
        head.insert(head.end(), geometry.begin(), geometry.end());
    }
    auto data = read(src, length);
    Sha sha;
    sha.update(head);
    sha.update(data);
    auto checksum = sha.finish();
    auto expected = read(src, 32);
    require(equal(checksum.begin(), checksum.end(), expected.begin()), "Index SHA-256 mismatch");
    ix.info.path = path;
    ix.info.format_revision = head[4];
    ix.info.width = head[5];
    const auto start = src.tellg();
    src.seekg(0, ios::end);
    const auto end = src.tellg();
    require(start >= 0 && end >= start, "Cannot determine archive size");
    src.seekg(start);
    ix.info.archive_bytes = uint64_t(end);
    ix.base = head.size() + length + 32;
    require(ix.info.archive_bytes >= ix.base + 32, "Missing payload digest");
    ix.bytes = ix.info.archive_bytes - ix.base - 32;
    size_t pos = 0;
    for (unsigned j = 0; j < count; ++j) {
        require(length - pos >= entry_size, "Truncated entry");
        auto p = data.data() + pos;
        auto n = le(p, 2), m = uint64_t(p[2]);
        Entry e;
        auto &info = e.info;
        e.flags = p[3];
        info.size = le(p + 4, 8);
        info.stored_size = le(p + 12, 8);
        copy_n(p + 20, 32, e.sha.begin());
        info.sha256 = hex_digest(e.sha);
        pos += entry_size;
        require(n && n <= 255 && m && m <= 32 && info.size <= limit && info.stored_size <= info.size,
                "Bad index lengths");
        info.blocks = uint32_t((info.stored_size + ix.info.block_size - 1) / ix.info.block_size);
        require(n + m + 8ULL * info.blocks <= length - pos, "Truncated offsets");
        info.name = string(view(data).substr(pos, n));
        validate_name(info.name);
        info.profile = string(view(data).substr(pos + n, m));
        require(valid_profile(info.profile) && info.profile != "auto", "Unknown profile");
        info.expanded_cso = e.flags & xiso;
        info.expanded_nsz = (e.flags & nsz_input) && suffix(fs::u8path(info.name)) == ".nsp";
        info.expanded_xcz = (e.flags & nsz_input) && suffix(fs::u8path(info.name)) == ".xci";
        info.reconstruction = e.flags & switch_plain ? "switch" :
                              e.flags & cube ? "gamecube" : e.flags & sectors ? "sectors" : "none";
        require((e.flags == 0 || e.flags == sectors || e.flags == cube || e.flags == xiso ||
                 e.flags == (xiso | sectors) || e.flags == nsz_input || e.flags == switch_plain ||
                 e.flags == (switch_plain | nsz_input)) &&
                    (!(e.flags & cube) || info.size <= gc_capacity) &&
                    (!(e.flags & nsz_input) || (count == 1 && (info.expanded_nsz || info.expanded_xcz))) &&
                    (!(e.flags & switch_plain) || (count == 1 &&
                        info.profile == "switch" &&
                        (suffix(fs::u8path(info.name)) == ".nsp" || suffix(fs::u8path(info.name)) == ".xci"))) &&
                    (!info.expanded_cso || suffix(fs::u8path(info.name)) == ".iso") &&
                    ((e.flags & (sectors | cube)) ? (info.stored_size && info.stored_size < info.size)
                                   : info.stored_size == info.size),
                "Invalid member flags");
        pos += n + m;
        e.offsets.reserve(info.blocks);
        for (unsigned k = 0; k < info.blocks; ++k, pos += 8) {
            auto offset = le(data.data() + pos, 8);
            require(offset < ix.bytes && ix.bytes - offset > stream_size, "Invalid block offset");
            e.offsets.push_back(offset);
        }
        if (e.flags & switch_plain) {
            require(length - pos >= 8 && view(data).substr(pos, 4) == "SWP1", "Invalid Switch map header");
            auto count = le(data.data() + pos + 4);
            require(count && count <= 65535 && uint64_t(count) * 64 + 8 <= length - pos &&
                    uint64_t(count) * 64 + 8 <= 4 * 1024 * 1024, "Invalid Switch map length");
            auto bytes = size_t(count) * 64 + 8;
            uint64_t end = 0;
            for (size_t k = 0; k < count; ++k) {
                auto p = data.data() + pos + 8 + k * 64;
                auto offset = le(p, 8), span = le(p + 8, 8), relative = le(p + 16, 8);
                auto cipher = le(p + 24, 8);
                require(span && offset >= end && offset <= info.stored_size &&
                        span <= info.stored_size - offset && relative <= UINT64_MAX - span &&
                        (cipher == 3 || cipher == 4), "Invalid Switch section");
                end = offset + span;
            }
            e.switch_sections.assign(data.begin() + pos, data.begin() + pos + bytes);
            pos += bytes;
        }
        ix.info.restored_bytes += info.size;
        ix.info.members.push_back(info);
        ix.rows.push_back(std::move(e));
    }
    require(count == 1 || paired(ix.rows[0].info.name, ix.rows[1].info.name), "Invalid game index");
    parse_portable(ix.info, data, pos);
    ix.info.content_id = ix.info.members.front().sha256;
    if (count == 2) {
        // Always hash BIN then CUE, independently of the index or filenames.
        auto bin = suffix(fs::u8path(ix.info.members[0].name)) == ".bin" ? 0 : 1;
        Sha game;
        for (auto i : {bin, 1-bin})
            game.update(ix.rows[i].sha.data(), ix.rows[i].sha.size());
        ix.info.content_id = hex_digest(game.finish());
    }
    return ix;
}

struct Record {
    unsigned tag = 0;
    Bytes data;
};
struct BlockReference {
    uint64_t offset;
    uint32_t length;
    Digest hash;
};

Record record(istream &src, uint64_t expected, uint64_t block_bytes, Sha *sha = nullptr,
              Digest *fingerprint = nullptr) {
    auto h = read(src, stream_size);
    auto n = le(h.data()), length = le(&h[5]);
    auto tag = h[4];
    require(n == expected && n && n <= block_bytes &&
                (block_bytes == block ? tag <= 25 : fast_codec(tag)) && length && length <= n &&
                (tag || length == n),
            "Invalid compressed block header");
    auto data = read(src, length);
    if (sha) {
        sha->update(h);
        sha->update(data);
    }
    if (fingerprint) {
        Sha sum;
        sum.update(h);
        sum.update(data);
        *fingerprint = sum.finish();
    }
    return {tag, std::move(data)};
}

// For a single unmapped file, copy consecutive raw blocks straight to the
// private sink while hashing the payload. Codecs and publication still wait
// for the full payload digest. Return the number of blocks already written.
size_t validate_payload(istream &src, const Index &ix, ostream *raw = nullptr,
                        vector<BlockReference> *references = nullptr, size_t member = 0) {
    struct SeenBlock { uint32_t decoded, reference; };
    map<uint64_t, SeenBlock> seen;
    vector<BlockReference> unique;
    size_t copied = 0;
    Sha sha;
    uint64_t pos = 0;
    for (size_t i = 0; i < ix.rows.size(); ++i) {
        const auto &e = ix.rows[i];
        uint64_t remaining = e.info.stored_size;
        for (auto offset : e.offsets) {
            auto n = min<uint64_t>(ix.info.block_size, remaining);
            auto [it, first] = seen.emplace(offset, SeenBlock{uint32_t(n), uint32_t(unique.size())});
            if (first) {
                require(offset == pos, "Invalid block order");
                Digest hash;
                auto r = record(src, n, ix.info.block_size, &sha, references ? &hash : nullptr);
                auto bytes = stream_size + r.data.size();
                if (references)
                    unique.push_back({ix.base + offset, uint32_t(bytes), hash});
                pos += bytes;
                if (r.tag != 0)
                    raw = nullptr;
                if (raw) {
                    write(*raw, r.data);
                    ++copied;
                }
            } else {
                raw = nullptr;
                require(it->second.decoded == n, "Conflicting reference size");
            }
            if (references && (i == member || member == ix.rows.size()))
                references->push_back(unique[it->second.reference]);
            remaining -= n;
        }
    }
    auto d = sha.finish();
    auto tail = read(src, 32);
    require(pos == ix.bytes && equal(d.begin(), d.end(), tail.begin()) && src.peek() == EOF &&
                !src.bad(),
            "Payload SHA-256 mismatch");
    return copied;
}

// Validate the full payload before invoking a codec. Cache only offsets
// referenced more than once.
void decode(istream &src, const Index &ix, const Entry &e, ostream &out, unsigned workers,
            size_t skip = 0, const vector<BlockReference> *verified = nullptr) {
    if (skip == e.offsets.size())
        return;
    using Job = shared_future<Bytes>;
    deque<Job> jobs;
    map<uint64_t, unsigned> remaining;
    map<uint64_t, Job> cache;
    for (size_t i = skip; i < e.offsets.size(); ++i)
        ++remaining[e.offsets[i]];
    auto drain = [&] {
        write(out, jobs.front().get());
        jobs.pop_front();
    };
    const uint64_t block_bytes = ix.info.block_size;
    workers = block_workers(workers, block_bytes);
    const auto cache_blocks = block_workers(8, block_bytes);
    uint64_t position = skip * block_bytes, next = UINT64_MAX;
    for (size_t i = skip; i < e.offsets.size(); ++i) {
        auto offset = e.offsets[i];
        const auto n = min(block_bytes, e.info.stored_size - position);
        auto cached = cache.find(offset);
        if (cached != cache.end()) {
            jobs.push_back(cached->second);
        } else {
            if (offset != next)
                src.seekg(ix.base + offset);
            Digest actual;
            auto r = record(src, n, block_bytes, nullptr, verified ? &actual : nullptr);
            if (verified)
                require(actual == verified->at(i).hash, "Compressed block changed after validation");
            next = offset + stream_size + r.data.size();
            bool threaded = workers > 1 && r.tag != 0 && r.tag != 16 && e.offsets.size() > 1;
            if (!threaded && jobs.empty() && remaining.at(offset) == 1) {
                write(out, decode_block(r.tag, std::move(r.data), n));
                position += n;
                continue;
            }
            jobs.push_back(async(threaded ? launch::async : launch::deferred, decode_block, r.tag,
                                 std::move(r.data), n)
                               .share());
            if (remaining.at(offset) > 1 && cache.size() < cache_blocks)
                cache.emplace(offset, jobs.back());
        }
        if (!--remaining.at(offset))
            cache.erase(offset);
        if (jobs.size() >= workers)
            drain();
        position += n;
    }
    while (!jobs.empty())
        drain();
}

// A verification sink receives the final bytes, including reconstructed
// sectors. It retains no output unless a frontend explicitly requests it.
class VerifiedBytes final : public streambuf {
    Sha sha;
    uint64_t remaining;
    Bytes *dest;
    streamsize xsputn(const char *data, streamsize count) override {
        require(count >= 0 && uint64_t(count) <= remaining, "Oversized decoded member");
        sha.update(data, size_t(count));
        if (dest)
            dest->insert(dest->end(), data, data + count);
        remaining -= count;
        return count;
    }

  public:
    VerifiedBytes(uint64_t size, Bytes *data) : remaining(size), dest(data) {
        if (dest) {
            require(size <= dest->max_size(), "Member exceeds address space");
            dest->reserve(size_t(size));
        }
    }
    bool matches(const Digest &expected) { return !remaining && sha.finish() == expected; }
};

vector<BlockReference> direct_plan(istream &src, const Index &ix, size_t member,
                                   bool verify_member = false) {
    if (member >= ix.rows.size())
        throw invalid_argument("Archive member index is out of range");
    const auto &row = ix.rows[member];
    if (row.flags & reconstruction_flags)
        throw NeedsReconstruction("Needs reconstruction");
    vector<BlockReference> refs;
    refs.reserve(row.offsets.size());
    if (!verify_member) {
        validate_payload(src, ix, nullptr, &refs, member);
        return refs;
    }
    VerifiedBytes sink(row.info.size, nullptr);
    ostream out(&sink);
    out.exceptions(ios::badbit | ios::failbit);
    const auto copied = validate_payload(src, ix, ix.rows.size() == 1 ? &out : nullptr, &refs, member);
    src.clear();
    init_codec();
    decode(src, ix, row, out, 2, copied);
    require(sink.matches(row.sha), "Restored member SHA-256 mismatch");
    return refs;
}

Bytes checked_block(istream &src, const BlockReference &ref, size_t decoded_size) {
    require(ref.offset <= uint64_t(numeric_limits<streamoff>::max()) &&
                ref.length > stream_size && ref.length <= decoded_size + stream_size,
            "Invalid block reference");
    auto bytes = at(src, ref.offset, ref.length);
    require(digest(bytes) == ref.hash, "Compressed block changed after range open");
    return bytes;
}

Bytes decode_checked_block(Bytes encoded, size_t size) {
    auto length = encoded.size() - stream_size;
    require(le(encoded.data()) == size && le(encoded.data() + 5) == length &&
                encoded[4] <= 25 && (encoded[4] || length == size),
            "Invalid compressed block header");
    auto tag = encoded[4];
    if (tag == 0) {
        encoded.erase(encoded.begin(), encoded.begin() + stream_size);
        return encoded;
    }
    return decode_block(tag, Bytes(encoded.begin() + stream_size, encoded.end()), size);
}

// Reconstruction reads compact literals and a footer in different parts of
// the member. Decode only the needed blocks and share them between cursors.
class CompactBlocks {
    using Block = pair<uint64_t, Bytes>;
    istream &source;
    const vector<BlockReference> &refs;
    vector<Block> recent;
    future<Bytes> ahead;
    uint64_t ahead_offset = 0;

    auto cached(uint64_t offset) {
        return find_if(recent.begin(), recent.end(), [offset](const Block &item) {
            return item.first == offset;
        });
    }

    void remember(uint64_t offset, Bytes data) {
        if (recent.size() == (64ULL << 20) / block_bytes)
            recent.erase(recent.begin());
        recent.emplace_back(offset, std::move(data));
    }

    void prefetch(uint64_t index) {
        if (ahead.valid() || index >= refs.size())
            return;
        const auto &ref = refs[index];
        if (cached(ref.offset) != recent.end())
            return;
        const auto length = min(block_bytes, size - index * block_bytes);
        auto encoded = checked_block(source, ref, length);
        ahead_offset = ref.offset;
        ahead = async(launch::async, decode_checked_block, std::move(encoded), length);
    }

  public:
    const uint64_t size, block_bytes;
    CompactBlocks(istream &source, const vector<BlockReference> &refs, uint64_t size,
                  uint64_t block_bytes)
        : source(source), refs(refs), size(size), block_bytes(block_bytes) {}

    const Bytes &get(uint64_t position, bool read_ahead) {
        const auto index = position / block_bytes;
        const auto &ref = refs.at(index);
        const auto length = min(block_bytes, size - index * block_bytes);
        auto existing = cached(ref.offset);
        if (existing != recent.end()) {
            require(existing->second.size() == length, "Conflicting reference size");
            rotate(existing, existing + 1, recent.end());
        } else {
            if (ahead.valid() && ahead_offset != ref.offset &&
                ahead.wait_for(chrono::seconds(0)) == future_status::ready)
                remember(ahead_offset, ahead.get());
            if (ahead.valid() && ahead_offset == ref.offset) {
                auto current = std::move(ahead);
                if (read_ahead && index + 1 < refs.size() && ref.offset != refs[index + 1].offset)
                    prefetch(index + 1);
                auto data = current.get();
                require(data.size() == length, "Conflicting reference size");
                remember(ref.offset, std::move(data));
            } else {
                if (read_ahead && index + 1 < refs.size() && ref.offset != refs[index + 1].offset)
                    prefetch(index + 1);
                remember(ref.offset, decode_checked_block(checked_block(source, ref, length), length));
            }
        }
        return recent.back().second;
    }
};

class CompactCursor final : public streambuf {
    CompactBlocks &blocks;
    bool read_ahead;
    int64_t position = 0;

    int_type underflow() override {
        if (uint64_t(position) == blocks.size)
            return traits_type::eof();
        return traits_type::to_int_type(blocks.get(position, read_ahead)[position % blocks.block_bytes]);
    }
    int_type uflow() override {
        const auto value = underflow();
        if (!traits_type::eq_int_type(value, traits_type::eof()))
            ++position;
        return value;
    }
    streamsize xsgetn(char *dest, streamsize count) override {
        streamsize done = 0;
        while (done < count && uint64_t(position) < blocks.size) {
            const auto &data = blocks.get(position, read_ahead);
            const auto offset = position % blocks.block_bytes;
            const auto n = min<uint64_t>(count - done, data.size() - offset);
            memcpy(dest + done, data.data() + offset, n);
            position += n;
            done += n;
        }
        return done;
    }
    pos_type seekoff(off_type offset, ios_base::seekdir way, ios_base::openmode) override {
        const int64_t length = blocks.size;
        const auto from = way == ios_base::beg ? 0 : way == ios_base::end ? length : position;
        if (offset < -from || offset > length - from)
            return pos_type(off_type(-1));
        position = from + offset;
        return pos_type(position);
    }
    pos_type seekpos(pos_type position, ios_base::openmode mode) override {
        return seekoff(off_type(position), ios_base::beg, mode);
    }

  public:
    CompactCursor(CompactBlocks &blocks, bool read_ahead) : blocks(blocks), read_ahead(read_ahead) {}
};

void stream_verified_member(istream &source, const Index &ix, const Entry &row,
                            const vector<BlockReference> &refs, ostream &out, unsigned workers) {
    init_codec();
    if (!(row.flags & reconstruction_flags)) {
        decode(source, ix, row, out, workers, 0, &refs);
        return;
    }
    require(!(row.flags & switch_plain), "Use the Switch range reader for this member");
    CompactBlocks blocks(source, refs, row.info.stored_size, ix.info.block_size);
    CompactCursor first(blocks, workers > 1 && !(row.flags & sectors));
    istream data(&first);
    if (row.flags & sectors) {
        CompactCursor second(blocks, workers > 1), third(blocks, false);
        istream literals(&second), referenced(&third);
        restore_sectors(data, literals, referenced, blocks.size, out, row.info.size);
    } else {
        restore_cube(data, out);
    }
}

void materialize(istream &src, const Index &ix, size_t member, ostream &dest, unsigned workers) {
    // Always validate once, before decoding the first member.
    const auto &row = ix.rows[member];
    size_t copied = 0;
    if (member == 0) {
        bool direct = ix.rows.size() == 1 && !(row.flags & reconstruction_flags);
        copied = validate_payload(src, ix, direct ? &dest : nullptr);
    }
    if (!(row.flags & reconstruction_flags)) {
        decode(src, ix, row, dest, workers, copied);
        return;
    }
    // Disc reconstruction needs seekable literals, but never a second
    // full-sized ISO for verification. Release the map before the next row.
    Scratch temp;
    auto compact = temp.path / (row.flags & switch_plain ? "plain" : "map");
    auto out = output(compact);
    decode(src, ix, row, out, workers);
    out.close();
    require(fs::file_size(compact) == row.info.stored_size, "Decoded member length mismatch");
    if (row.flags & switch_plain)
        restore_plain_switch(compact, row.switch_sections, dest);
    else if (row.flags & sectors)
        restore_sectors(compact, dest, row.info.size);
    else
        restore_cube(compact, dest);
}

Archive restore_parsed(istream &src, Index ix, unsigned workers, const Paths &destinations = {},
                       vector<Bytes> *buffers = nullptr, uint64_t max_bytes = 0) {
    if (buffers) {
        if (ix.info.restored_bytes > max_bytes)
            throw MemoryLimit("Game exceeds the requested memory limit");
        buffers->resize(ix.rows.size());
    }
    unique_ptr<Scratch> stage;
    if (!destinations.empty()) {
        require(ix.rows.size() == destinations.size(), "Archive changed after preflight");
        for (size_t i = 0; i < ix.rows.size(); ++i)
            require(name(destinations[i]) == ix.rows[i].info.name,
                    "Archive name changed after preflight");
        stage = make_unique<Scratch>(destinations.front().parent_path());
    }
    init_codec();
    Paths staged;
    for (size_t i = 0; i < ix.rows.size(); ++i) {
        const auto &row = ix.rows[i];
        bool valid = false;
        if (stage) {
            auto result = stage->path / ("restored-" + to_string(i));
            auto out = output(result);
            materialize(src, ix, i, out, workers);
            out.close();
            // Check the file actually written to the destination volume.
            valid = fs::file_size(result) == row.info.size && file_digest(result) == row.sha;
            restore_date(result, ix.info.members[i].modified_at);
            staged.push_back(result);
        } else {
            VerifiedBytes sink(row.info.size, buffers ? &buffers->at(i) : nullptr);
            ostream stream(&sink);
            stream.exceptions(ios::badbit | ios::failbit);
            materialize(src, ix, i, stream, workers);
            valid = sink.matches(row.sha);
        }
        require(valid, "Restored size or SHA-256 mismatch for " + row.info.name);
    }
    for (size_t i = 0; i < destinations.size(); ++i)
        publish(staged[i], destinations[i]);
    ix.info.outputs = destinations;
    ix.info.verified = true;
    return ix.info;
}

Archive restore(const Path &path, unsigned workers, const Paths &destinations = {},
                vector<Bytes> *buffers = nullptr, uint64_t max_bytes = 0) {
    auto src = input(path);
    return restore_parsed(src, parse(src, path), workers, destinations, buffers, max_bytes);
}

struct Candidate {
    Path payload;
    vector<uint64_t> offsets;
    uint64_t bytes = 0;
    uint64_t cost() const { return bytes + offsets.size() * 8; }
};

// Keep one bounded window of blocks in memory. A hit is checked against
// the earlier input bytes before sharing the stream.
Candidate encode(const Path &path, const Path &dest, const Layout &layout, const Options &options,
                 size_t prefix, Digest *original_sha, const function<void(uint64_t, uint64_t)> &progress) {
    auto in = input(path);
    ifstream earlier;
    Sha original, payload;
    auto out = output(dest);
    // For a single member the final index length is known up front.
    // Stream into the staged archive, then fill the reserved prefix.
    if (prefix)
        out.seekp(prefix);
    struct Ref {
        uint64_t pos, index;
    };
    map<Digest, Ref> unique;
    Candidate candidate{dest, {}, 0};
    vector<size_t> refs;
    deque<future<Bytes>> jobs;
    uint64_t done = 0;
    auto next_update = chrono::steady_clock::now() + chrono::milliseconds(250);
    if (progress)
        progress(0, layout.size);
    auto advance = [&](uint64_t size) {
        if (!progress)
            return;
        done += size;
        auto now = chrono::steady_clock::now();
        if (done == layout.size || now >= next_update) {
            progress(done, layout.size);
            next_update = now + chrono::milliseconds(250);
        }
    };
    auto drain = [&] {
        auto data = jobs.front().get();
        jobs.pop_front();
        candidate.offsets.push_back(candidate.bytes);
        write(out, data);
        if (prefix)
            payload.update(data);
        candidate.bytes += data.size();
        advance(le(data.data()));
    };
    const uint64_t block_bytes = options.block_size;
    auto workers = layout.size <= block_bytes ? 1 : block_workers(parallelism(options.threads), block_bytes);
    for (uint64_t pos = 0; pos < layout.size; pos += block_bytes) {
        auto data = read(in, min(block_bytes, layout.size - pos));
        if (original_sha)
            original.update(data);
        auto [it, added] =
            unique.emplace(layout.size <= block_bytes ? Digest{} : digest(data), Ref{pos, unique.size()});
        refs.push_back(it->second.index);
        if (!added) {
            if (!earlier.is_open())
                earlier = input(path);
            require(at(earlier, it->second.pos, data.size()) == data, "Repeated block mismatch");
            advance(data.size());
            continue;
        }
        jobs.push_back(async(workers == 1 ? launch::deferred : launch::async, encode_block,
                             std::move(data), cref(layout), pos, cref(options)));
        if (jobs.size() >= workers)
            drain();
    }
    while (!jobs.empty())
        drain();
    require(in.peek() == EOF && !in.bad(), "Input changed while packing");
    if (original_sha)
        *original_sha = original.finish();
    if (prefix) {
        auto hash = payload.finish();
        write(out, Bytes(hash.begin(), hash.end()));
    }
    out.close();
    auto distinct = std::move(candidate.offsets);
    candidate.offsets.clear();
    for (auto i : refs)
        candidate.offsets.push_back(distinct.at(i));
    return candidate;
}

void write_archive(const Path &path, const Bytes &index, const Paths &payloads, const Options &opts,
                   bool extended_metadata) {
    Bytes header;
    append(header, "TPKX");
    header.push_back(!extended_metadata ? (opts.block_size == block ? fixed_block_revision : 6) : revision);
    header.push_back(opts.wide ? 64 : 32);
    append(header, payloads.size(), 2);
    append(header, index.size());
    if (opts.block_size != block || extended_metadata)
        append(header, opts.block_size, block_size_field);
    header.insert(header.end(), index.begin(), index.end());
    auto d = digest(header);
    header.insert(header.end(), d.begin(), d.end());
    if (payloads.size() == 1) {
        fstream staged(path, ios::binary | ios::in | ios::out);
        staged.exceptions(ios::badbit | ios::failbit);
        write(staged, header);
        staged.close();
        return;
    }
    auto out = output(path);
    write(out, header);
    Sha sha;
    for (const auto &file : payloads) {
        auto src = input(file);
        for (uint64_t remaining = fs::file_size(file); remaining;) {
            auto n = min(remaining, block);
            auto data = read(src, n);
            sha.update(data);
            write(out, data);
            remaining -= n;
        }
    }
    d = sha.finish();
    write(out, Bytes(d.begin(), d.end()));
    out.close();
}

Archive pack_one(const Paths &inputs, const Path &target, const Options &opts, PackProgress progress) {
    auto scratch = make_unique<Scratch>();
    Scratch stage(target.parent_path());
    const bool cci = (opts.profile == "auto" || opts.profile == "xbox") && is_cci(inputs.front());
    const Paths cci_member = cci ? Paths{inputs.front()} : Paths{};
    const Paths &members = cci ? cci_member : inputs;
    const bool single = members.size() == 1;
    Bytes index;
    Paths payloads;
    uint64_t base = 0, source_bytes = 0;
    Bytes extra;
    bool extended_metadata = false;
    Path cue;
    auto notify = [&](string_view phase, uint64_t done = 0, uint64_t total = 0) {
        if (progress)
            progress(phase, done, total, min(payloads.size() + 1, members.size()), members.size());
    };
    for (const auto &file : inputs) {
        source_bytes += fs::file_size(file);
        if (suffix(file) == ".cue")
            cue = file;
    }
    for (const auto &file : members) {
        notify("preparing");
        auto dir = scratch->path / to_string(payloads.size());
        fs::create_directory(dir);
        unsigned flags = 0;
        auto original = file;
        const auto ext = suffix(file);
        const bool switch_file = switch_package(file);
        if (ext == ".nsz" || ext == ".xcz") {
            original = expand_switch(file, dir, opts.switch_keys);
            flags |= nsz_input;
        }
        if (cci) {
            original = dir / "expanded.iso";
            expand_cci(inputs, original);
            flags |= xiso;
        }
        auto layout = identify(original, switch_file ? "auto" : opts.profile, cue);
        if (cci)
            layout.profile = "xbox";
        if (switch_file) {
            // XCI normally uses the generic detector layout. Store the Switch
            // profile when the Switch helper is responsible for reconstruction.
            if (suffix(original) == ".xci")
                layout.profile = "switch";
            require(layout.profile == "switch", "Expected a recognizable Switch package");
        } else if (!cci && (opts.profile == "xbox" || opts.profile == "auto")) {
            auto iso = dir / "expanded.iso";
            if (expand_cso(file, iso)) {
                original = iso;
                flags |= xiso;
                layout = identify(iso, opts.profile);
            }
        }
        require(switch_file || layout.profile != "switch", "Use an NSP, XCI, NSZ or XCZ filename for Switch packing");
        auto filename = cci ? cci_stem(file).u8string() + ".iso" :
                        flags & xiso ? name(file.filename().replace_extension(".iso")) :
                        flags & nsz_input ? name(file.filename().replace_extension(
                            suffix(file) == ".xcz" ? ".xci" : ".nsp")) : name(file);
        validate_name(filename);
        if (extra.empty()) {
            auto metadata = opts.metadata;
            identify_metadata(metadata, cci ? fs::u8path(filename) : file, layout.profile);
            if (metadata.native_id.empty() && original != file)
                identify_native_id(metadata, original);
            extended_metadata = !metadata.native_id.empty();
            extra = portable_index(metadata, members, source_bytes, uint64_t(time(nullptr)));
        }
        auto size = layout.size;
        Digest sha{};
        auto stored = original;
        Bytes switch_sections;
        if (switch_file) {
            auto transformed = dir / "plain";
            switch_sections = decrypt_switch(original, transformed, opts.switch_keys);
            sha = file_digest(original);
            flags |= switch_plain;
            stored = transformed;
        }
        if (layout.profile == "gamecube" && !layout.nkit && size <= gc_capacity &&
            compact_cube(original, dir / "padding")) {
            sha = file_digest(original);
            flags |= cube;
            stored = dir / "padding";
            layout.size = fs::file_size(stored);
        }
        auto prefix = [&](const Layout &l) -> size_t {
            if (!single)
                return 0;
            auto header_bytes = header_size + (opts.block_size == block && !extended_metadata ? 0 : block_size_field);
            return header_bytes + entry_size + filename.size() + l.profile.size() + 32 + extra.size() +
                   8 * ((l.size + opts.block_size - 1) / opts.block_size) + switch_sections.size();
        };
        auto candidate_dir = single ? stage.path : dir;
        auto encode_candidate = [&](const Path &input, const Path &output, const Layout &l,
                                    Digest *digest, string_view phase) {
            function<void(uint64_t, uint64_t)> update;
            if (progress)
                update = [&](uint64_t done, uint64_t total) { notify(phase, done, total); };
            return encode(input, output, l, opts, prefix(l), digest, update);
        };
        auto best = encode_candidate(stored, candidate_dir / "blocks", layout,
                                     flags & (cube | switch_plain) ? nullptr : &sha, "encoding");
        auto alt = layout;
        if (!(flags & (nsz_input | switch_plain)) && opts.sector_maps && compact_sectors(stored, dir / "sectors", alt)) {
            auto mapped = encode_candidate(dir / "sectors", candidate_dir / "alt", alt, nullptr, "optimizing");
            if (mapped.cost() < best.cost()) {
                fs::remove(best.payload);
                best = std::move(mapped);
                layout = alt;
                flags |= sectors;
            } else
                fs::remove(mapped.payload);
        }
        append(index, filename.size(), 2);
        index.push_back(uint8_t(layout.profile.size()));
        index.push_back(uint8_t(flags));
        append(index, size, 8);
        append(index, layout.size, 8);
        index.insert(index.end(), sha.begin(), sha.end());
        append(index, filename);
        append(index, layout.profile);
        for (auto offset : best.offsets)
            append(index, base + offset, 8);
        index.insert(index.end(), switch_sections.begin(), switch_sections.end());
        base += best.bytes;
        payloads.push_back(best.payload);
    }
    notify("verifying");
    auto pending = single ? payloads.front() : stage.path / "archive";
    index.insert(index.end(), extra.begin(), extra.end());
    write_archive(pending, index, payloads, opts, extended_metadata);
    scratch.reset(); // Release transformation files before independent verification.
    auto info = restore(pending, parallelism(opts.threads));
    info.path = target;
    publish(pending, target);
    return info;
}
} // namespace
} // namespace detail

using namespace detail;
Archive inspect(const Path &archive) {
    require(fs::is_regular_file(archive) && !linked_path(archive), "Expected a regular archive");
    auto src = input(archive);
    return parse(src, archive).info;
}

struct RangeReader::State {
    ifstream stream;
    uint64_t size = 0, block_bytes = 0;
    vector<BlockReference> references;
    uint64_t cached_index = UINT64_MAX;
    Bytes cached;

    State(const Path &path, size_t member) : stream(input(path)) {
        auto ix = parse(stream, path);
        references = direct_plan(stream, ix, member);
        size = ix.rows[member].info.size;
        block_bytes = ix.info.block_size;
        stream.clear();
        init_codec();
    }
};

RangeReader::RangeReader(const Path &archive, size_t member) {
    require(fs::is_regular_file(archive) && !linked_path(archive), "Expected a regular archive");
    state = make_unique<State>(archive, member);
}

RangeReader::~RangeReader() = default;

uint64_t RangeReader::size() const noexcept { return state->size; }

size_t RangeReader::read_at(uint64_t offset, void *destination, size_t length) {
    if (length && !destination)
        throw invalid_argument("A destination buffer is required");
    if (offset >= state->size)
        return 0;
    auto count = size_t(min<uint64_t>(length, state->size - offset));
    auto *out = static_cast<uint8_t *>(destination);
    for (size_t done = 0; done < count;) {
        auto index = offset / state->block_bytes;
        auto within = size_t(offset % state->block_bytes);
        if (index != state->cached_index) {
            auto size = size_t(min(state->block_bytes, state->size - index * state->block_bytes));
            state->cached = decode_checked_block(checked_block(state->stream, state->references[index], size), size);
            state->cached_index = index;
        }
        auto take = min(count - done, state->cached.size() - within);
        memcpy(out + done, state->cached.data() + within, take);
        offset += take;
        done += take;
    }
    return count;
}

Archive verify(const Path &archive, unsigned threads) {
    require(fs::is_regular_file(archive) && !linked_path(archive), "Expected a regular archive");
    return restore(archive, parallelism(threads));
}
vector<Archive> verify_all(const Paths &archives, unsigned threads) {
    auto files = select(archives, false);
    vector<uint64_t> sizes;
    for (const auto &file : files)
        sizes.push_back(inspect(file).restored_bytes);
    return schedule(sizes, threads,
                    [&](size_t i, unsigned workers) { return restore(files[i], workers); });
}
LoadedGame load(const Path &archive, uint64_t max_bytes, unsigned threads) {
    require(fs::is_regular_file(archive) && !linked_path(archive), "Expected a regular archive");
    LoadedGame result;
    result.archive = restore(archive, parallelism(threads), {}, &result.data, max_bytes);
    return result;
}
static vector<Archive> pack_impl(const Paths &inputs, const Path &folder, const Options &opts,
                                 bool single, PackProgress progress = nullptr) {
    require(valid_profile(opts.profile), "Unknown profile " + opts.profile);
    require(!(opts.wide && opts.fast_load), "--64 and --fast-load cannot be combined");
    if (!valid_block_size(opts.block_size) || (opts.block_size != block && !opts.fast_load))
        throw invalid_argument("Use a power-of-two block size from 512 KiB through 64 MiB. Larger blocks require Fast load");
    parallelism(opts.threads);
    auto files = select(inputs, true, !single);
    if (opts.profile == "xbox360" || opts.metadata.system == "xbox360")
        require(none_of(files.begin(), files.end(), [](const Path &file) {
                    return suffix(file) == ".iso" || suffix(file) == ".xiso";
                }), "Xbox 360 packing expects Games on Demand files");
    const bool cci_enabled = opts.profile == "xbox" || opts.profile == "auto";
    auto cci_key = [](const Path &file) {
        return file.parent_path() / fs::u8path(lower(cci_stem(file).u8string()));
    };
    set<Path> cci_discs, selected(files.begin(), files.end());
    Paths additional;
    for (const auto &file : files) {
        if (!cci_enabled || !is_cci(file) || !cci_part(file) || !cci_discs.insert(cci_key(file)).second)
            continue;
        for (const auto &entry : fs::directory_iterator(file.parent_path())) {
            const auto part = entry.path();
            if (suffix(part) != ".cci" || !cci_part(part) || cci_key(part) != cci_key(file))
                continue;
            require(entry.is_regular_file() && !linked_path(part), "Expected a regular CCI part");
            require(is_cci(part), "Unsupported or damaged Xbox CCI part");
            if (selected.insert(part).second)
                additional.push_back(part);
        }
    }
    if (!additional.empty()) {
        auto extra = select(additional, true, false);
        files.insert(files.end(), extra.begin(), extra.end());
    }
    vector<Paths> jobs;
    map<Path, size_t> pairs, cci_jobs;
    Paths targets;
    for (const auto &file : files) {
        if (cci_enabled && is_cci(file)) {
            if (cci_part(file)) {
                auto [it, first] = cci_jobs.emplace(cci_key(file), jobs.size());
                if (!first) {
                    jobs[it->second].push_back(file);
                    continue;
                }
            }
            jobs.push_back({file});
            targets.push_back(fs::absolute(folder) / fs::u8path(cci_stem(file).u8string() + ".tpak"));
            continue;
        }
        if (suffix(file) == ".bin" || suffix(file) == ".cue") {
            auto [it, first] = pairs.emplace(file.parent_path() / file.stem(), jobs.size());
            if (!first) {
                auto &job = jobs[it->second];
                require(job.size() == 1 && paired(name(job[0]), name(file)), "Ambiguous BIN/CUE pair");
                job.push_back(file);
                sort(job.begin(), job.end());
                continue;
            }
        }
        jobs.push_back({file});
        targets.push_back(fs::absolute(folder) / file.filename().replace_extension(".tpak"));
    }
    for (const auto &[key, i] : cci_jobs) {
        auto &parts = jobs[i];
        require(parts.size() <= max_cci_parts, "Too many Xbox CCI parts");
        sort(parts.begin(), parts.end(), [](const Path &a, const Path &b) { return cci_part(a) < cci_part(b); });
        for (size_t part = 0; part < parts.size(); ++part)
            require(cci_part(parts[part]) == part + 1, "Xbox CCI parts must start at 1 with no gaps or duplicates");
        targets[i] = fs::absolute(folder) / fs::u8path(cci_stem(parts.front()).u8string() + ".tpak");
    }
    if (single && jobs.size() != 1)
        throw invalid_argument("Supply one game, matching BIN/CUE files, or an Xbox CCI set");
    auto keys = opts.switch_keys;
    if (any_of(files.begin(), files.end(), switch_package))
        keys = switch_packing_keys(keys);
    prepare_folder(folder, files, targets);
    init_codec();
    vector<uint64_t> sizes;
    for (const auto &job : jobs) {
        uint64_t bytes = 0;
        for (const auto &file : job)
            bytes += fs::file_size(file);
        sizes.push_back(bytes);
    }
    return schedule(sizes, opts.threads, [&](size_t i, unsigned workers) {
        Options local = opts;
        local.threads = workers;
        local.switch_keys = keys;
        return pack_one(jobs[i], targets[i], local, progress);
    });
}
static vector<Archive> unpack_impl(const Paths &archives, const Path &folder, unsigned threads,
                                   bool single) {
    parallelism(threads);
    auto files = select(archives, false, !single);
    Paths targets;
    vector<Paths> jobs;
    vector<uint64_t> sizes;
    for (const auto &file : files) {
        auto info = inspect(file);
        sizes.push_back(info.restored_bytes);
        Paths row;
        for (const auto &m : info.members) {
            targets.push_back(fs::absolute(folder) / fs::u8path(m.name));
            row.push_back(targets.back());
        }
        jobs.push_back(std::move(row));
    }
    prepare_folder(folder, files, targets);
    return schedule(sizes, threads,
                    [&](size_t i, unsigned workers) { return restore(files[i], workers, jobs[i]); });
}

vector<Archive> pack(const Paths &inputs, const Path &folder, const Options &opts) {
    return pack_impl(inputs, folder, opts, false);
}
vector<Archive> unpack(const Paths &archives, const Path &folder, unsigned threads) {
    return unpack_impl(archives, folder, threads, false);
}
Archive detail::pack_game(const Paths &inputs, const Path &folder, const Options &opts, PackProgress progress) {
    auto result = pack_impl(inputs, folder, opts, true, progress);
    return std::move(result.front());
}
Archive detail::unpack_game(const Path &archive, const Path &folder, unsigned threads) {
    auto result = unpack_impl({archive}, folder, threads, true);
    return std::move(result.front());
}
} // namespace taterpak
