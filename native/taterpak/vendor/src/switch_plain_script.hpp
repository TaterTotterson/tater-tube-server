#pragma once
static constexpr const char *switch_plain_script = R"TPAKPY(
"""Build a reversible plaintext Switch container for TaterPak's block codecs."""
import os
import shutil
import struct
import sys
from pathlib import Path

from Crypto.Cipher import AES

MAGIC = b"SWP1"
RECORD = struct.Struct("<QQQQ16s16s")
CHUNK = 1 << 20


def sections(source, keys):
    from nsz.Fs import Nsp, Xci, Nca, Type
    from nsz.nut import Keys
    from nsz.SectionFs import isNcaPacked, sortedFs

    Keys.load(keys)
    container = Nsp.Nsp() if source.lower().endswith(".nsp") else Xci.Xci()
    container.open(source, "rb")
    records = []
    try:
        groups = [container] if source.lower().endswith(".nsp") else list(container.hfs0)
        for group in groups:
            for nca in group:
                if not isinstance(nca, Nca.Nca) or nca.header is None:
                    continue
                if nca.header.contentType not in (Type.Content.PROGRAM, Type.Content.PUBLICDATA):
                    continue
                if nca.size <= 0x4000 or not isNcaPacked(nca):
                    continue
                base = 0
                node = nca
                while node.isPartition:
                    base += node.offset
                    node = node.f
                for fs in sortedFs(nca):
                    for section in fs.getEncryptionSections():
                        kind = int(section.cryptoType)
                        if kind == 1:
                            continue
                        if kind not in (3, 4):
                            raise ValueError("Unsupported Switch section cipher")
                        key, counter = section.cryptoKey, section.cryptoCounter
                        if not isinstance(key, (bytes, bytearray)) or len(key) != 16:
                            raise ValueError("Missing Switch section key")
                        if not isinstance(counter, (bytes, bytearray)) or len(counter) != 16:
                            raise ValueError("Missing Switch section counter")
                        records.append((base + section.offset, section.size,
                                        section.offset, kind, bytes(key), bytes(counter)))
    finally:
        container.close()
    records.sort()
    end = 0
    size = os.path.getsize(source)
    for offset, length, relative, kind, key, counter in records:
        if not length or offset < end or offset + length > size or relative + length >= 1 << 64:
            raise ValueError("Invalid Switch section bounds")
        end = offset + length
    return records


def transform(path, records):
    with open(path, "r+b", buffering=0) as file:
        for offset, length, relative, kind, key, counter in records:
            cipher = AES.new(key, AES.MODE_CTR, nonce=counter[:8],
                             initial_value=relative >> 4)
            if relative & 15:
                cipher.encrypt(bytes(relative & 15))
            file.seek(offset)
            remaining = length
            while remaining:
                n = min(CHUNK, remaining)
                data = file.read(n)
                if len(data) != n:
                    raise ValueError("Truncated Switch section")
                file.seek(-n, os.SEEK_CUR)
                file.write(cipher.encrypt(data))
                remaining -= n


def main():
    mode, source, sidecar, output = sys.argv[1:5]
    if mode == "expand":
        from nsz.nut import Keys
        if len(sys.argv) > 5 and sys.argv[5]:
            Keys.load(sys.argv[5])
        try:
            from nsz.Decompressor import decompress
        except ImportError:
            from nsz.NszDecompressor import decompress
        decompress(Path(source), Path(output).parent, False, None)
        expected = Path(output).parent / (Path(source).stem + Path(output).suffix)
        if expected != Path(output):
            os.replace(expected, output)
        return
    if mode == "decrypt":
        records = sections(source, sys.argv[5])
        if not records:
            raise ValueError("No decryptable Switch sections")
        with open(sidecar, "wb") as f:
            f.write(MAGIC + struct.pack("<I", len(records)))
            for record in records:
                f.write(RECORD.pack(*record))
    elif mode == "encrypt":
        with open(sidecar, "rb") as f:
            header = f.read(8)
            if len(header) != 8 or header[:4] != MAGIC:
                raise ValueError("Invalid Switch section map")
            count = struct.unpack("<I", header[4:])[0]
            raw = f.read()
        if not count or count > 65536 or len(raw) != count * RECORD.size:
            raise ValueError("Invalid Switch section count")
        records = [RECORD.unpack_from(raw, i * RECORD.size) for i in range(count)]
        end = 0
        for offset, length, relative, kind, key, counter in records:
            if not length or offset < end or offset + length > os.path.getsize(source) or kind not in (3, 4):
                raise ValueError("Invalid Switch section bounds")
            end = offset + length
    else:
        raise ValueError("Unknown Switch transform")
    shutil.copyfile(source, output)
    transform(output, records)


if __name__ == "__main__":
    main()

)TPAKPY";
