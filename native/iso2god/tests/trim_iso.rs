use std::fs;
use std::process::Command;

#[test]
fn converts_synthetic_xdvdfs_without_trailing_padding() {
    let temp = std::env::temp_dir().join(format!("tater-iso2god-test-{}", std::process::id()));
    let _ = fs::remove_dir_all(&temp);
    fs::create_dir(&temp).unwrap();
    let source = temp.join("disc.iso");
    let dest = temp.join("god");
    let mut iso = vec![0_u8; 0x20000];
    let volume = 32 * 2048;
    iso[volume..volume + 20].copy_from_slice(b"MICROSOFT*XBOX*MEDIA");
    iso[volume + 20..volume + 24].copy_from_slice(&33_u32.to_le_bytes());
    iso[volume + 24..volume + 28].copy_from_slice(&2048_u32.to_le_bytes());
    let dir = 33 * 2048;
    iso[dir + 4..dir + 8].copy_from_slice(&34_u32.to_le_bytes());
    iso[dir + 8..dir + 12].copy_from_slice(&128_u32.to_le_bytes());
    iso[dir + 12] = 0x20;
    iso[dir + 13] = 11;
    iso[dir + 14..dir + 25].copy_from_slice(b"default.xex");
    let xex = 34 * 2048;
    iso[xex..xex + 4].copy_from_slice(b"XEX2");
    iso[xex + 20..xex + 24].copy_from_slice(&1_u32.to_be_bytes());
    iso[xex + 24..xex + 28].copy_from_slice(&0x40006_u32.to_be_bytes());
    iso[xex + 28..xex + 32].copy_from_slice(&0x40_u32.to_be_bytes());
    iso[xex + 0x40..xex + 0x44].copy_from_slice(&0xAABBCCDD_u32.to_be_bytes());
    iso[xex + 0x44..xex + 0x48].copy_from_slice(&1_u32.to_be_bytes());
    iso[xex + 0x48..xex + 0x4c].copy_from_slice(&1_u32.to_be_bytes());
    iso[xex + 0x4c..xex + 0x50].copy_from_slice(&0x1234ABCD_u32.to_be_bytes());
    fs::write(&source, &iso).unwrap();
    let output = Command::new(env!("CARGO_BIN_EXE_iso2god"))
        .args(["--trim", source.to_str().unwrap(), dest.to_str().unwrap()])
        .output()
        .unwrap();
    assert!(
        output.status.success(),
        "converter failed: {}\n{}",
        String::from_utf8_lossy(&output.stdout),
        String::from_utf8_lossy(&output.stderr)
    );
    let part = dest.join("1234ABCD/00007000/AABBCCDD.data/Data0000");
    let part_size = fs::metadata(part).unwrap().len();
    assert_eq!(part_size, 8192 + 35 * 2048);
    let header = fs::read(dest.join("1234ABCD/00007000/AABBCCDD")).unwrap();
    assert_eq!(u32::from_le_bytes(header[0x3a0..0x3a4].try_into().unwrap()), 1);
    assert_eq!(u32::from_be_bytes(header[0x3a4..0x3a8].try_into().unwrap()) as u64 * 256, part_size);
    assert_eq!(u32::from_be_bytes(header[0x39d..0x3a1].try_into().unwrap()), 1);
    assert_eq!(u64::from_be_bytes(header[0x3a1..0x3a9].try_into().unwrap()), part_size);
    fs::remove_dir_all(temp).unwrap();
}
