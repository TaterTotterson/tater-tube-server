#include "internal.hpp"
#include "switch_plain_script.hpp"

#include <cerrno>
#include <cstdlib>
#include <sstream>
#include <system_error>
#ifdef _WIN32
#include <windows.h>
#else
#include <fcntl.h>
#include <spawn.h>
#include <sys/wait.h>
#include <unistd.h>
extern char **environ;
#endif

namespace taterpak::detail {
namespace {
#ifdef _WIN32
wstring quote_windows(const wstring &arg) {
    wstring result = L"\"";
    size_t slashes = 0;
    for (wchar_t c : arg) {
        if (c == L'\\') {
            ++slashes;
            continue;
        }
        result.append(slashes * (c == L'"' ? 2 : 1), L'\\');
        slashes = 0;
        if (c == L'"')
            result += L'\\';
        result += c;
    }
    result.append(slashes * 2, L'\\');
    return result + L'"';
}
#endif

// Pass arguments directly to the process API. Game and key paths must never
// be interpreted by a shell.
void run_command(const vector<string> &args, const Path &log) {
#ifdef _WIN32
    wstring command;
    for (const auto &arg : args)
        command += (command.empty() ? L"" : L" ") + quote_windows(fs::u8path(arg).wstring());
    SECURITY_ATTRIBUTES security{sizeof(SECURITY_ATTRIBUTES), nullptr, TRUE};
    HANDLE output = CreateFileW(log.c_str(), GENERIC_WRITE, FILE_SHARE_READ, &security,
                                CREATE_ALWAYS, FILE_ATTRIBUTE_TEMPORARY, nullptr);
    require(output != INVALID_HANDLE_VALUE, "Could not create Switch helper log");
    STARTUPINFOW startup{};
    startup.cb = sizeof(startup);
    startup.dwFlags = STARTF_USESTDHANDLES;
    startup.hStdInput = GetStdHandle(STD_INPUT_HANDLE);
    startup.hStdOutput = output;
    startup.hStdError = output;
    PROCESS_INFORMATION process{};
    BOOL started = CreateProcessW(nullptr, command.data(), nullptr, nullptr, TRUE,
                                  CREATE_NO_WINDOW, nullptr, nullptr, &startup, &process);
    CloseHandle(output);
    require(started, "Switch helper could not be started");
    DWORD status = 1;
    auto waited = WaitForSingleObject(process.hProcess, INFINITE);
    auto code = GetExitCodeProcess(process.hProcess, &status);
    CloseHandle(process.hThread);
    CloseHandle(process.hProcess);
    require(waited == WAIT_OBJECT_0 && code && status == 0,
            "Switch helper failed; check its log and user-provided keys");
#else
    vector<char *> argv;
    for (const auto &arg : args)
        argv.push_back(const_cast<char *>(arg.c_str()));
    argv.push_back(nullptr);
    posix_spawn_file_actions_t actions;
    int error = posix_spawn_file_actions_init(&actions);
    require(!error, "Could not start Switch helper");
    error = posix_spawn_file_actions_addopen(&actions, STDOUT_FILENO, log.c_str(),
                                            O_WRONLY | O_CREAT | O_TRUNC, 0600);
    if (!error)
        error = posix_spawn_file_actions_adddup2(&actions, STDOUT_FILENO, STDERR_FILENO);
    pid_t pid = 0;
    if (!error)
        error = posix_spawnp(&pid, args[0].c_str(), &actions, nullptr, argv.data(), environ);
    posix_spawn_file_actions_destroy(&actions);
    require(!error, error == ENOENT ? "Switch helper executable not found on PATH" : "Could not start Switch helper");
    int status = 0;
    require(waitpid(pid, &status, 0) == pid && WIFEXITED(status) && WEXITSTATUS(status) == 0,
            "Switch helper failed; check its log and user-provided keys");
#endif
}

string python_for_nsz() {
    if (auto override = getenv("TATERPAK_SWITCH_PYTHON"))
        return override;
#ifdef _WIN32
    return "python";
#else
    auto path = getenv("PATH");
    if (path) {
        istringstream parts(path);
        string dir;
        while (getline(parts, dir, ':')) {
            auto executable = fs::path(dir.empty() ? "." : dir) / "nsz";
            if (!fs::is_regular_file(executable))
                continue;
            ifstream stream(executable);
            string line;
            getline(stream, line);
            if (line.rfind("#!", 0) == 0) {
                istringstream words(line.substr(2));
                string interpreter;
                words >> interpreter;
                if (interpreter == "/usr/bin/env")
                    words >> interpreter;
                if (!interpreter.empty())
                    return interpreter;
            }
        }
    }
    return "python3";
#endif
}

Path switch_script(const Path &directory) {
    auto script = directory / "switch_plain.py";
    auto out = output(script);
    out << switch_plain_script;
    out.close();
    return script;
}
} // namespace

Path expand_switch(const Path &source, const Path &dest_dir, const Path &keys) {
    auto ext = suffix(source);
    require(ext == ".nsz" || ext == ".xcz", "Expected NSZ or XCZ input");
    auto restored_ext = ext == ".nsz" ? ".nsp" : ".xci";
    auto input_file = source;
    if (source.extension() != ext) {
        input_file = dest_dir / ("input" + ext);
        fs::copy_file(source, input_file);
    }
    auto restored = dest_dir / (input_file.stem().u8string() + restored_ext);
    Scratch scratch(dest_dir);
    auto script = switch_script(scratch.path);
    run_command({python_for_nsz(), script.u8string(), "expand", input_file.u8string(),
                 "-", restored.u8string(), keys.u8string()}, scratch.path / "helper.log");
    require(fs::is_regular_file(restored), "NSZ did not restore a Switch file");
    return restored;
}

Path switch_packing_keys(const Path &configured) {
    Path keyfile = configured;
    if (keyfile.empty()) {
        if (auto home = getenv("HOME"))
            keyfile = fs::path(home) / ".switch" / "prod.keys";
    }
    error_code ec;
    auto message = "Switch packing requires a readable, nonempty prod.keys file";
    require(fs::is_regular_file(keyfile, ec), message);
    ifstream file(keyfile, ios::binary);
    require(file.peek() != EOF, message);
    return keyfile;
}

Bytes decrypt_switch(const Path &source, const Path &dest, const Path &keys) {
    Scratch scratch(dest.parent_path());
    auto script = switch_script(scratch.path);
    auto map = scratch.path / "sections";
    run_command({python_for_nsz(), script.u8string(), "decrypt", source.u8string(),
                 map.u8string(), dest.u8string(), keys.u8string()}, scratch.path / "helper.log");
    auto length = fs::file_size(map);
    require(length >= 72 && length <= 4 * 1024 * 1024, "Invalid Switch section map size");
    auto in = input(map);
    return read(in, size_t(length));
}

void restore_plain_switch(const Path &plain, const Bytes &sections, ostream &out) {
    Scratch scratch(plain.parent_path());
    auto script = switch_script(scratch.path);
    auto map = scratch.path / "sections";
    auto map_out = output(map);
    write(map_out, sections);
    map_out.close();
    auto encrypted = scratch.path / "encrypted";
    run_command({python_for_nsz(), script.u8string(), "encrypt", plain.u8string(),
                 map.u8string(), encrypted.u8string()}, scratch.path / "helper.log");
    auto in = input(encrypted);
    for (uint64_t remaining = fs::file_size(encrypted); remaining;) {
        auto n = min(remaining, block);
        write(out, read(in, n));
        remaining -= n;
    }
}
} // namespace taterpak::detail
