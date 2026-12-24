# Import test fixtures

The `TestImportBattery_*` tests in `internal/importer` use these small archives
to exercise the same RAR and 7z readers used by the server.

## Contents

| Path | Description |
|---|---|
| `payload_a.bin` | 200 000-byte deterministic payload (repeating 0–255 pattern) |
| `payload_b.bin` | 120 000-byte deterministic payload (repeating 128–127 pattern) |
| `rar_single/archive.rar` | Single-part RAR containing `payload_a.bin` (store, no compression) |
| `rar_multi/archive.part01.rar` + `.part02.rar` | Two-part RAR containing `payload_a.bin`, split at 100 KB |
| `rar_widthmismatch/archive.part*.rar` | RAR volumes whose names change width after `part09` |
| `rar_oldstyle/archive.rar` + `.r00` | Old-style RAR volumes, available with `rar` tools that support `-vn` |
| `7z_single/archive.7z` | Single-part 7z containing `payload_b.bin` (store, no compression) |
| `7z_multi/archive.7z.001` + `.7z.002` | Multi-part 7z containing `payload_b.bin`, split at 100 KB |
| `manifest.json` | Inner file names and sizes for each fixture, used by tests for assertions |

## Why the archive entries are stored

The importer streams file data using the byte offsets recorded in the
archives. The generator uses store mode (`rar -m0` and `7z -mx=0`) so the
offsets map directly to the original file bytes.

## Regenerate and test

Install Python 3, `rar` and `7z`. From the repository root, run the
generator when a fixture needs to change.

```bash
bash internal/importer/testdata/gen_fixtures.sh
go test ./internal/importer -run '^TestImportBattery_'
git status --short -- internal/importer/testdata
```

The payload bytes follow a fixed pattern. Review the regenerated archives
and manifest before staging them with the test change.
