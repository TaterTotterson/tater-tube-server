#include "internal.hpp"
#include "profile_codec.hpp"
#include "gamecube.hpp"
#include <FLAC/stream_decoder.h>
#include <FLAC/stream_encoder.h>
#include <map>
#include <mutex>

namespace taterpak::detail {
using namespace blockbench;
static_assert(block_size == block && ::profiles::cdi == 25);

void init_codec() {
    require(tatercrunch::strict_math::supported(),
            "TaterCrunch requires little endian and round to nearest");
    static once_flag once;
    call_once(once, [] { tatercrunch::init(); });
}

bool compact_cube(const Path &source, const Path &dest) {
    auto src = input(source);
    auto out = output(dest);
    gamecube::compact(src, out);
    out.close();
    return fs::file_size(dest) < fs::file_size(source);
}
void restore_cube(const Path &compact, ostream &out) {
    auto src = input(compact);
    restore_cube(src, out);
}

void restore_cube(istream &compact, ostream &out) { gamecube::restore(compact, out); }

namespace {
struct Audio {
    const Bytes &source;
    Bytes data;
    size_t pos = 0, written = 0;
    bool failed = false;
};

// Reserve storage before entering libFLAC. No allocation or exception crosses
// a C callback boundary. Stop encoding as soon as the raw candidate wins.
FLAC__StreamEncoderWriteStatus emit_audio(const FLAC__StreamEncoder *, const FLAC__byte b[], size_t n,
                                          unsigned, unsigned, void *ctx) {
    auto &a = *static_cast<Audio *>(ctx);
    if (n >= a.source.size() - a.data.size())
        return FLAC__STREAM_ENCODER_WRITE_STATUS_FATAL_ERROR;
    a.data.insert(a.data.end(), b, b + n);
    return FLAC__STREAM_ENCODER_WRITE_STATUS_OK;
}

Bytes encode_audio(const Bytes &raw) {
    Audio a{raw, {}};
    using Encoder = unique_ptr<FLAC__StreamEncoder, decltype(&FLAC__stream_encoder_delete)>;
    Encoder encoder(FLAC__stream_encoder_new(), FLAC__stream_encoder_delete);
    auto e = encoder.get();
    a.data.reserve(raw.size());
    if (!e || !FLAC__stream_encoder_set_channels(e, 2) ||
        !FLAC__stream_encoder_set_bits_per_sample(e, 16) ||
        !FLAC__stream_encoder_set_sample_rate(e, 44100) ||
        !FLAC__stream_encoder_set_compression_level(e, 8) ||
        !FLAC__stream_encoder_set_total_samples_estimate(e, raw.size() / 4) ||
        FLAC__stream_encoder_init_stream(e, emit_audio, nullptr, nullptr, nullptr, &a) !=
            FLAC__STREAM_ENCODER_INIT_STATUS_OK)
        return {};
    vector<FLAC__int32> samples(raw.size() / 2);
    for (size_t i = 0; i < samples.size(); ++i)
        samples[i] = int16_t(le(&raw[2 * i], 2));
    if (!FLAC__stream_encoder_process_interleaved(e, samples.data(), raw.size() / 4) ||
        !FLAC__stream_encoder_finish(e))
        return {};
    return std::move(a.data);
}

FLAC__StreamDecoderReadStatus read_audio(const FLAC__StreamDecoder *, FLAC__byte buf[], size_t *n,
                                         void *ctx) {
    auto &a = *static_cast<Audio *>(ctx);
    *n = min(*n, a.source.size() - a.pos);
    if (!*n)
        return FLAC__STREAM_DECODER_READ_STATUS_END_OF_STREAM;
    copy_n(a.source.data() + a.pos, *n, buf);
    a.pos += *n;
    return FLAC__STREAM_DECODER_READ_STATUS_CONTINUE;
}
FLAC__StreamDecoderWriteStatus receive_audio(const FLAC__StreamDecoder *, const FLAC__Frame *frame,
                                             const FLAC__int32 *const pcm[], void *ctx) {
    auto &a = *static_cast<Audio *>(ctx);
    const auto &h = frame->header;
    if (h.channels != 2 || h.bits_per_sample != 16 || h.sample_rate != 44100 ||
        h.blocksize > (a.data.size() - a.written) / 4)
        return FLAC__STREAM_DECODER_WRITE_STATUS_ABORT;
    for (unsigned i = 0; i < h.blocksize; ++i)
        for (unsigned c = 0; c < 2; ++c) {
            auto sample = uint16_t(pcm[c][i]);
            a.data[a.written++] = uint8_t(sample);
            a.data[a.written++] = uint8_t(sample >> 8);
        }
    return FLAC__STREAM_DECODER_WRITE_STATUS_CONTINUE;
}
void audio_error(const FLAC__StreamDecoder *, FLAC__StreamDecoderErrorStatus, void *ctx) {
    static_cast<Audio *>(ctx)->failed = true;
}
Bytes decode_audio(const Bytes &bytes, size_t n) {
    Audio a{bytes, Bytes(n)};
    using Decoder = unique_ptr<FLAC__StreamDecoder, decltype(&FLAC__stream_decoder_delete)>;
    Decoder decoder(FLAC__stream_decoder_new(), FLAC__stream_decoder_delete);
    auto d = decoder.get();
    require(n % 4 == 0 && d &&
                FLAC__stream_decoder_init_stream(d, read_audio, nullptr, nullptr, nullptr, nullptr,
                                                 receive_audio, nullptr, audio_error,
                                                 &a) == FLAC__STREAM_DECODER_INIT_STATUS_OK &&
                FLAC__stream_decoder_process_until_end_of_stream(d) && FLAC__stream_decoder_finish(d) &&
                !a.failed && a.pos == bytes.size() && a.written == n,
            "Invalid FLAC block");
    return std::move(a.data);
}

uint32_t hint(const Layout &l, uint64_t offset, uint64_t n) {
    const auto &p = l.profile;
    if (p == "nes") {
        if (l.size <= block)
            return 1;
        auto begin = l.prg > offset ? l.prg - offset : 0;
        auto cut = l.cut > offset ? min(n, l.cut - offset) : 0;
        if (offset + n <= l.end && (n - cut) % 16 == 0)
            return ::profiles::nes_page | (begin << 20) | cut;
        return 0;
    }
    if (p == "n64" || p == "64dd")
        return ::profiles::word_order | l.swap;
    if (p == "ps1")
        return offset < l.audio ? 3 + (2352 - offset % 2352) % 2352 : 0;
    if (p == "dreamcast" && offset + block > l.track) {
        auto skip = offset < l.track ? l.track - offset : (2336 - (offset - l.track) % 2336) % 2336;
        return ::profiles::cdi_hint + skip;
    }
    static const map<string, unsigned> machines{{"gb", GameBoy},
                                                {"gbc", GameBoy},
                                                {"snes", Snes},
                                                {"gba", Arm},
                                                {"nds", Arm},
                                                {"3ds", Arm},
                                                {"3do", Arm},
                                                {"vb", V810},
                                                {"gamecube", PowerPC},
                                                {"wii", PowerPC},
                                                {"xbox", Xbox},
                                                {"xbox360", PowerPC},
                                                {"gamewatch", ::profiles::watch},
                                                {"cso", ::profiles::index_delta},
                                                {"switch", ::profiles::padding},
                                                {"switch2", ::profiles::padding},
                                                {"megadrive", M68k},
                                                {"sms", Sega8},
                                                {"gg", Sega8},
                                                {"saturn", SH2},
                                                {"dreamcast", SH4},
                                                {"ps2", MipsLE},
                                                {"psp", MipsLE},
                                                {"neogeo", Neo68k},
                                                {"pce", Mos6502},
                                                {"a2600", Mos6502},
                                                {"a5200", Mos6502},
                                                {"a7800", Mos6502},
                                                {"lynx", Mos6502},
                                                {"jaguar", M68k}};
    auto it = machines.find(p);
    if (it == machines.end())
        return 0;
    return ::profiles::machine_hint + (p == "neogeo" && l.native_neo ? unsigned(M68k) : it->second);
}
} // namespace

Bytes encode_block(Bytes raw, const Layout &l, uint64_t pos, const Options &opts) {
    auto n = raw.size();
    // A constant block needs exactly one byte. No codec can beat that.
    if (n > 1 && all_of(raw.begin() + 1, raw.end(), [&](uint8_t x) { return x == raw[0]; })) {
        Bytes stream;
        append(stream, n);
        stream.push_back(::profiles::padding);
        append(stream, 1);
        stream.push_back(raw[0]);
        return stream;
    }
    Block winner{Raw, raw};
    auto consider = [&](Block b) {
        if (!b.data.empty() && b.data.size() < winner.data.size())
            winner = std::move(b);
    };
    auto trial = [&](Codec codec) {
        Block b{codec, {}};
        transform<false>(raw, b);
        consider(std::move(b));
    };
    trial(Zstd3);
    if (!opts.quick || winner.codec != Raw) {
        trial(Zstd19);
        if (!opts.fast_load) {
            trial(Neural32);
            if (opts.wide)
                trial(Neural64);
        }
    }
    if ((l.profile == "msu1" || pos >= l.audio) && n % 4 == 0)
        consider({Codec(flac), encode_audio(raw)});
    if (auto h = hint(l, pos, n); !opts.fast_load && h) {
        Block small{}, large{};
        ::profiles::encode(raw, h, opts.wide, small, large);
        consider(std::move(small));
        consider(std::move(large));
    }
    Bytes stream;
    append(stream, n);
    stream.push_back(uint8_t(winner.codec));
    append(stream, winner.data.size());
    stream.insert(stream.end(), winner.data.begin(), winner.data.end());
    return stream;
}

Bytes decode_block(unsigned tag, Bytes data, size_t n) {
    require(n && n <= max_block_size && (n <= block ? tag <= ::profiles::cdi : fast_codec(tag)) &&
                !data.empty() && data.size() <= n, "Bad block");
    if (tag == Raw) {
        require(data.size() == n, "Wrong raw length");
        return data;
    }
    if (tag == flac)
        return decode_audio(data, n);
    Block stream{Codec(tag), std::move(data)};
    Bytes raw(n);
    ::profiles::decode(raw, stream);
    require(raw.size() == n, "Bad decoded length");
    return raw;
}
} // namespace taterpak::detail
