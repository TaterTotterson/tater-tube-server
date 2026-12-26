use std::io::{Read, Seek, SeekFrom, Write};

use anyhow::Error;

mod con_header;
pub use con_header::*;

mod file_layout;
pub use file_layout::*;

mod gdf_sector;
pub use gdf_sector::*;

mod hash_list;
pub use hash_list::*;

pub const BLOCKS_PER_PART: u64 = 0xa1c4;
pub const BLOCKS_PER_SUBPART: u64 = 0xcc;
pub const BLOCK_SIZE: u64 = 0x1000;
pub const SUBPARTS_PER_PART: u32 = 0xcb;
pub const SUBPART_SIZE: u64 = BLOCK_SIZE * BLOCKS_PER_SUBPART;

pub fn write_part<R: Read + Seek, W: Write + Seek>(
    mut data_volume: R,
    part_index: u64,
    data_size: u64,
    mut part_file: W,
) -> Result<(), Error> {
    let start = part_index * BLOCKS_PER_PART * BLOCK_SIZE;
    data_volume.seek_relative(start as i64)?;
    let mut remaining = data_size.saturating_sub(start).min(BLOCKS_PER_PART * BLOCK_SIZE);

    let mut master_hash_list = HashList::new();

    let master_hash_list_position = part_file.stream_position()?;
    master_hash_list.write(&mut part_file)?;

    let mut subpart_buf = Vec::with_capacity(SUBPART_SIZE as usize);

    for _subpart_index in 0..SUBPARTS_PER_PART {
        if remaining == 0 {
            break;
        }
        let length = remaining.min(SUBPART_SIZE);
        data_volume
            .by_ref()
            .take(length)
            .read_to_end(&mut subpart_buf)?;

        anyhow::ensure!(subpart_buf.len() as u64 == length, "ISO ended before the used data boundary");

        if subpart_buf.is_empty() {
            break;
        }

        let mut sub_hash_list = HashList::new();

        for block in subpart_buf.chunks(BLOCK_SIZE as usize) {
            sub_hash_list.add_block_hash(block);
        }

        sub_hash_list.write(&mut part_file)?;
        master_hash_list.add_block_hash(sub_hash_list.bytes());

        // using io::copy here to benefit from potential reflink optimizations
        // https://doc.rust-lang.org/std/io/fn.copy.html#platform-specific-behavior
        data_volume.seek_relative(0 - subpart_buf.len() as i64)?;
        std::io::copy(&mut data_volume.by_ref().take(length), &mut part_file)?;
        remaining -= subpart_buf.len() as u64;

        if subpart_buf.len() < SUBPART_SIZE as usize {
            break;
        }
        subpart_buf.clear();
    }

    part_file.seek(SeekFrom::Start(master_hash_list_position))?;
    master_hash_list.write(&mut part_file)?;

    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Cursor;

    #[test]
    fn last_part_stops_at_used_data() {
        let used = 5000_u64;
        let source = vec![0x5a; 16000];
        let mut output = Cursor::new(Vec::new());
        write_part(Cursor::new(source), 0, used, &mut output).unwrap();
        assert_eq!(output.get_ref().len(), (2 * BLOCK_SIZE + used) as usize);
        assert!(output.get_ref()[8192..].iter().all(|byte| *byte == 0x5a));
    }
}
