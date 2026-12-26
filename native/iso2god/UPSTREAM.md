# ISO2GoD source

Vendored from [iliazeus/iso2god-rs](https://github.com/iliazeus/iso2god-rs)
tag `v1.8.1`, commit `118495547cf687bd8cce21378f81283b8f4da7a2`.
The upstream license is in `LICENSE`.

The local `write_part` change caps the final data part at the last used
XDVDFS sector selected by `--trim`. The upstream command calculates a used length,
but previously allowed the final part to read further to the source ISO's
end. The local synthetic disc test checks the exact trimmed output size.
