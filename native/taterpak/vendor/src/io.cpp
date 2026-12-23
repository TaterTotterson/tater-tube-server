#include "internal.hpp"

#include <cerrno>
#include <cstdlib>
#ifndef _WIN32
#include <unistd.h>
#endif
#ifdef __linux__
#include <fcntl.h>
#include <stdio.h>
#include <sys/syscall.h>
#endif
#include <random>
#include <set>
#ifdef __APPLE__
#include <CommonCrypto/CommonDigest.h>
#include <stdio.h>
#elif defined(_WIN32)
#include <windows.h>
#include <bcrypt.h>
#else
#include <openssl/evp.h>
#endif

namespace taterpak::detail {
#ifdef __APPLE__
struct Sha::State {
    CC_SHA256_CTX ctx;
    State() { CC_SHA256_Init(&ctx); }
    void update(const void *data, size_t bytes) { CC_SHA256_Update(&ctx, data, CC_LONG(bytes)); }
    void finish(Digest &d) { CC_SHA256_Final(d.data(), &ctx); }
};
#elif defined(_WIN32)
namespace {
struct ShaProvider {
    BCRYPT_ALG_HANDLE handle = nullptr;
    ShaProvider() {
        require(BCryptOpenAlgorithmProvider(&handle, BCRYPT_SHA256_ALGORITHM, nullptr, 0) >= 0,
                "Windows SHA-256 provider unavailable");
    }
    ~ShaProvider() { BCryptCloseAlgorithmProvider(handle, 0); }
};
} // namespace
struct Sha::State {
    BCRYPT_HASH_HANDLE ctx = nullptr;
    State() {
        static const ShaProvider provider;
        require(BCryptCreateHash(provider.handle, &ctx, nullptr, 0, nullptr, 0, 0) >= 0,
                "Cannot initialize SHA-256");
    }
    ~State() { BCryptDestroyHash(ctx); }
    void update(const void *data, size_t bytes) {
        auto p = static_cast<const unsigned char *>(data);
        require(bytes <= ULONG_MAX && BCryptHashData(ctx, const_cast<PUCHAR>(p), ULONG(bytes), 0) >= 0,
                "SHA-256 update failed");
    }
    void finish(Digest &d) {
        require(BCryptFinishHash(ctx, d.data(), ULONG(d.size()), 0) >= 0, "SHA-256 finalization failed");
    }
};
#else
struct Sha::State {
    unique_ptr<EVP_MD_CTX, decltype(&EVP_MD_CTX_free)> ctx{EVP_MD_CTX_new(), EVP_MD_CTX_free};
    State() {
        require(ctx && EVP_DigestInit_ex(ctx.get(), EVP_sha256(), nullptr) == 1, "SHA-256 unavailable");
    }
    void update(const void *data, size_t bytes) {
        require(EVP_DigestUpdate(ctx.get(), data, bytes) == 1, "SHA-256 update failed");
    }
    void finish(Digest &d) {
        require(EVP_DigestFinal_ex(ctx.get(), d.data(), nullptr) == 1, "SHA-256 finalization failed");
    }
};
#endif
Sha::Sha() : state(make_unique<State>()) {}
Sha::~Sha() = default;
void Sha::update(const void *data, size_t bytes) {
    if (bytes)
        state->update(data, bytes);
}
Digest Sha::finish() {
    Digest d;
    state->finish(d);
    return d;
}

Digest digest(const Bytes &b) {
    Sha sha;
    sha.update(b);
    return sha.finish();
}
Digest file_digest(const Path &path) {
    auto in = input(path);
    Sha sha;
    for (uint64_t remaining = fs::file_size(path); remaining;) {
        auto n = min(remaining, block);
        sha.update(read(in, n));
        remaining -= n;
    }
    require(in.peek() == EOF && !in.bad(), "Input changed during hashing");
    return sha.finish();
}
string hex_digest(const Digest &d) {
    static constexpr char digits[] = "0123456789abcdef";
    string result;
    for (auto c : d) {
        result += digits[c >> 4];
        result += digits[c & 15];
    }
    return result;
}

ifstream input(const Path &p) {
    ifstream f(p, ios::binary);
    require(bool(f), "Cannot read " + p.u8string());
    return f;
}
ofstream output(const Path &p) {
    // Called only inside a newly created private scratch directory.
    ofstream f(p, ios::binary);
    require(bool(f), "Cannot stage " + p.u8string());
    f.exceptions(ios::badbit | ios::failbit);
    return f;
}
Bytes read(istream &f, size_t n) {
    Bytes b(n);
    if (n)
        f.read(reinterpret_cast<char *>(b.data()), n);
    require(bool(f), "Short read or truncated data");
    return b;
}
Bytes at(istream &f, uint64_t pos, size_t n) {
    f.seekg(pos);
    return read(f, n);
}
void write(ostream &f, const Bytes &b) {
    if (!b.empty())
        f.write(reinterpret_cast<const char *>(b.data()), b.size());
    require(bool(f), "Write failed");
}

Scratch::Scratch(const Path &parent) {
#ifdef _WIN32
    random_device rd;
    for (unsigned tries = 0; tries < 32; ++tries) {
        path = parent / (".tpak-" + to_string(rd()) + "-" + to_string(rd()));
        if (fs::create_directory(path))
            return;
    }
    throw runtime_error("Cannot create private staging folder");
#else
    auto pattern = (parent / ".tpak-XXXXXXXX").string();
    if (!mkdtemp(pattern.data()))
        throw system_error(errno, generic_category(), "Cannot stage in " + parent.string());
    path = pattern;
#endif
}
Scratch::~Scratch() {
    error_code ignored;
    if (!path.empty())
        fs::remove_all(path, ignored);
}

bool valid_utf8(const string &name) {
    for (size_t i = 0; i < name.size();) {
        auto c = uint8_t(name[i++]);
        if (c < 128)
            continue;
        if (c < 194 || c > 244)
            return false;
        unsigned count = c < 224 ? 1 : c < 240 ? 2 : 3;
        unsigned value = c & (0x3f >> count);
        for (unsigned k = 0; k < count; ++k) {
            if (i == name.size() || (name[i] & 0xc0) != 0x80)
                return false;
            value = (value << 6) | (name[i++] & 63);
        }
        if ((count == 2 && value < 0x800) || (count == 3 && value < 0x10000) || value > 0x10ffff ||
            (value >= 0xd800 && value <= 0xdfff))
            return false;
    }
    return true;
}
void validate_name(const string &s) {
    require(!s.empty() && s.size() <= 255 && valid_utf8(s) && s.back() != ' ' && s.back() != '.' &&
                s.find_first_of("/\\:*?\"<>|") == string::npos &&
                none_of(s.begin(), s.end(), [](uint8_t c) { return c < 32 || c == 127; }),
            "Unsafe or unsupported filename");
    string first = lower(s.substr(0, s.find('.')));
    while (!first.empty() && first.back() == ' ')
        first.pop_back();
    // Windows also recognizes the superscript digits 1, 2 and 3 as
    // device numbers. Apply the same restrictions on every platform.
    bool port = first.substr(0, 3) == "com" || first.substr(0, 3) == "lpt";
    bool device_number = (first.size() == 4 && first[3] >= '1' && first[3] <= '9') ||
                         (first.size() == 5 && uint8_t(first[3]) == 0xc2 &&
                          (uint8_t(first[4]) == 0xb9 || uint8_t(first[4]) == 0xb2 ||
                           uint8_t(first[4]) == 0xb3));
    require(first != "con" && first != "prn" && first != "nul" && first != "aux" &&
                first != "conin$" && first != "conout$" && !(port && device_number),
            "Reserved filename");
}

bool linked_path(const Path &p) {
#ifdef _WIN32
    auto attributes = GetFileAttributesW(p.c_str());
    if (attributes == INVALID_FILE_ATTRIBUTES)
        return fs::is_symlink(p);
    if (attributes & FILE_ATTRIBUTE_REPARSE_POINT)
        return true;
    if (attributes & FILE_ATTRIBUTE_DIRECTORY)
        return false;

    // Some filesystems (including Unix shares exposed by Wine) resolve
    // links without setting the reparse bit. Check the actual file name.
    HANDLE h = CreateFileW(p.c_str(), 0, FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE,
                           nullptr, OPEN_EXISTING, FILE_FLAG_OPEN_REPARSE_POINT, nullptr);
    if (h == INVALID_HANDLE_VALUE)
        throw system_error(int(GetLastError()), system_category(), "Cannot inspect " + p.u8string());
    unique_ptr<void, decltype(&CloseHandle)> guard(h, CloseHandle);
    wstring final_path(MAX_PATH, L'\0');
    DWORD n = GetFinalPathNameByHandleW(h, final_path.data(), DWORD(final_path.size()), 0);
    if (n >= final_path.size()) {
        final_path.resize(n + 1);
        n = GetFinalPathNameByHandleW(h, final_path.data(), DWORD(final_path.size()), 0);
    }
    if (!n || n >= final_path.size())
        return fs::is_symlink(p); // Some network volumes don't supply normalized paths.
    final_path.resize(n);
    if (final_path.compare(0, 8, L"\\\\?\\UNC\\") == 0)
        final_path.replace(0, 8, L"\\\\");
    else if (final_path.compare(0, 4, L"\\\\?\\") == 0)
        final_path.erase(0, 4);
    Path resolved(final_path);
    auto requested = fs::absolute(p).lexically_normal();
    auto parent = requested.parent_path();
    if (parent != resolved.parent_path() && !fs::equivalent(parent, resolved.parent_path()))
        return true;
    return CompareStringOrdinal(requested.filename().c_str(), -1, resolved.filename().c_str(), -1,
                                TRUE) != CSTR_EQUAL;
#else
    return fs::is_symlink(p);
#endif
}

Paths select(const Paths &paths, bool packing, bool allow_folder) {
    Paths files;
    bool directory = allow_folder && paths.size() == 1 && fs::is_directory(paths.front());
    if (directory) {
        for (const auto &e : fs::directory_iterator(paths.front())) {
            auto p = e.path();
            if (name(p).front() != '.' && (suffix(p) == ".tpak") != packing &&
                e.is_regular_file() && !linked_path(p))
                files.push_back(p);
        }
        sort(files.begin(), files.end());
    } else
        files = paths;
    require(!files.empty(), "No eligible files found");
    set<Path> seen;
    for (auto &p : files) {
        require(directory || (fs::is_regular_file(p) && !linked_path(p)),
                "Expected a regular file at " + p.u8string());
        p = fs::canonical(p);
        require(seen.insert(p).second, "Duplicate input file");
        if (packing) {
            validate_name(name(p));
            require(suffix(p) != ".tpak", "Use unpack to restore a .tpak file");
            require(fs::file_size(p) <= limit, "Member exceeds 128 GiB");
        }
    }
    return files;
}
void prepare_folder(const Path &folder, const Paths &inputs, const Paths &targets) {
    require(!folder.empty() && !linked_path(folder), "Choose an output folder without a symlink");
    if (fs::exists(folder)) {
        require(fs::is_directory(folder), "Output must be a directory");
        for (const auto &p : inputs)
            require(!fs::equivalent(folder, p.parent_path()), "Choose a separate output folder");
    }
    set<string> seen;
    for (const auto &p : targets) {
        validate_name(name(p));
        require(seen.insert(lower(name(p))).second, "Duplicate output " + name(p));
        require(fs::symlink_status(p).type() == fs::file_type::not_found,
                "Output exists at " + p.u8string() + ". Nothing overwritten.");
    }
    fs::create_directories(folder);
}
void publish(const Path &staged, const Path &destination) {
    // Exclusive publication even if another writer wins after preflight.
#ifdef _WIN32
    // Same-volume move without MOVEFILE_REPLACE_EXISTING. Also works on
    // removable media where creating a hard link is unsupported.
    if (!MoveFileExW(staged.c_str(), destination.c_str(), 0)) {
        auto code = GetLastError();
        throw system_error(int(code), system_category(), "Cannot publish " + destination.u8string());
    }
#else
#ifdef __APPLE__
    if (renamex_np(staged.c_str(), destination.c_str(), RENAME_EXCL) == 0)
        return;
    if (errno == EEXIST)
        throw runtime_error("Output already exists at " + destination.u8string());
#elif defined(__linux__) && defined(SYS_renameat2) && defined(RENAME_NOREPLACE)
    // Removable filesystems may support exclusive rename without hard links.
    if (syscall(SYS_renameat2, AT_FDCWD, staged.c_str(), AT_FDCWD, destination.c_str(),
                RENAME_NOREPLACE) == 0)
        return;
    int error = errno;
    if (error != ENOSYS && error != EINVAL && error != EOPNOTSUPP)
        throw system_error(error, generic_category(), "Cannot publish " + destination.u8string());
#endif
    error_code linkError;
    fs::create_hard_link(staged, destination, linkError);
    if (!linkError)
        return;
    if (linkError != errc::operation_not_supported && linkError != errc::not_supported &&
        linkError != errc::function_not_supported)
        throw system_error(linkError, "Cannot publish " + destination.u8string());
    // Some SMB mounts support neither exclusive rename nor hard links.
    // Worker scratch files are private. Never replace an existing name.
    require(fs::copy_file(staged, destination, fs::copy_options::none),
            "Cannot create " + destination.u8string());
    require(file_digest(staged) == file_digest(destination),
            "Scratch file verification failed at " + destination.u8string());
#endif
}
} // namespace taterpak::detail
