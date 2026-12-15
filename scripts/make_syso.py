"""Put the app icon into the Windows program: writes rsrc_windows_amd64.syso and
rsrc_windows_arm64.syso next to main.go. "go build" links such files on its own
(only for GOOS=windows and the matching GOARCH), so the build needs no extra tool.

A .syso is a COFF object file with a .rsrc section: the resource tree with
RT_ICON (one entry per image of the .ico) and RT_GROUP_ICON (the list of them).
Plain Python, no packages, no download:

    python scripts/make_syso.py
"""

from __future__ import annotations

import struct
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
ICO = ROOT / "assets" / "icons" / "ico" / "app.ico"

RT_ICON, RT_GROUP_ICON = 3, 14
LANG = 0x0409
MACHINES = {  # GOARCH: (COFF machine, relocation type "address without image base")
    "amd64": (0x8664, 0x0003),  # IMAGE_REL_AMD64_ADDR32NB
    "arm64": (0xAA64, 0x0002),  # IMAGE_REL_ARM64_ADDR32NB
}


def read_ico(path: Path) -> list[tuple[bytes, bytes]]:
    """(12-byte directory entry without the offset, image data) per image."""
    data = path.read_bytes()
    _reserved, kind, count = struct.unpack_from("<HHH", data, 0)
    if kind != 1:
        raise SystemExit(f"{path} is not an icon file")
    images = []
    for i in range(count):
        entry = data[6 + 16 * i: 6 + 16 * (i + 1)]
        size, offset = struct.unpack_from("<II", entry, 8)
        images.append((entry[:12], data[offset: offset + size]))
    return images


def align(b: bytearray, n: int = 8) -> None:
    b.extend(b"\0" * (-len(b) % n))


def build_rsrc(images: list[tuple[bytes, bytes]]) -> tuple[bytes, list[int]]:
    """The .rsrc section and the offsets of the fields that need a relocation."""
    group = struct.pack("<HHH", 0, 1, len(images)) + b"".join(
        head + struct.pack("<H", i + 1) for i, (head, _) in enumerate(images))
    # leaves: (type, id, data)
    leaves = [(RT_ICON, i + 1, img) for i, (_, img) in enumerate(images)]
    leaves.append((RT_GROUP_ICON, 1, group))
    types = [RT_ICON, RT_GROUP_ICON]

    def dir_size(n: int) -> int:
        return 16 + 8 * n

    # layout: root dir, one dir per type, one language dir per leaf, data entries, data
    root_off = 0
    type_off = {}
    pos = dir_size(len(types))
    for t in types:
        type_off[t] = pos
        pos += dir_size(sum(1 for lt, _, _ in leaves if lt == t))
    lang_off = []
    for _ in leaves:
        lang_off.append(pos)
        pos += dir_size(1)
    entry_off = []
    for _ in leaves:
        entry_off.append(pos)
        pos += 16
    data_off = []
    for _, _, d in leaves:
        pos += -pos % 8
        data_off.append(pos)
        pos += len(d)

    out = bytearray()

    def directory(entries: list[tuple[int, int]]) -> None:
        out.extend(struct.pack("<IIHHHH", 0, 0, 0, 0, 0, len(entries)))
        for ident, target in entries:
            out.extend(struct.pack("<II", ident, target))

    directory([(t, 0x80000000 | type_off[t]) for t in types])
    for t in types:
        directory([(ident, 0x80000000 | lang_off[i])
                   for i, (lt, ident, _) in enumerate(leaves) if lt == t])
    for i in range(len(leaves)):
        directory([(LANG, entry_off[i])])
    relocs = []
    for i, (_, _, d) in enumerate(leaves):
        relocs.append(len(out))
        out.extend(struct.pack("<IIII", data_off[i], len(d), 0, 0))
    for i, (_, _, d) in enumerate(leaves):
        align(out)
        assert len(out) == data_off[i]
        out.extend(d)
    align(out, 4)
    return bytes(out), relocs


def coff(machine: int, reloc_type: int, rsrc: bytes, relocs: list[int]) -> bytes:
    header_size, section_size = 20, 40
    raw_off = header_size + section_size
    reloc_off = raw_off + len(rsrc)
    sym_off = reloc_off + 10 * len(relocs)
    out = bytearray()
    out += struct.pack("<HHIIIHH", machine, 1, 0, sym_off, 1, 0, 0)
    out += struct.pack("<8sIIIIIIHHI", b".rsrc", 0, 0, len(rsrc), raw_off, reloc_off, 0,
                       len(relocs), 0, 0x40000040)  # initialized data, readable
    out += rsrc
    for r in relocs:
        out += struct.pack("<IIH", r, 0, reloc_type)  # symbol 0 = the .rsrc section
    out += struct.pack("<8sIhHBB", b".rsrc", 0, 1, 0, 3, 0)  # static section symbol
    out += struct.pack("<I", 4)  # empty string table
    return bytes(out)


def main() -> None:
    rsrc, relocs = build_rsrc(read_ico(ICO))
    for arch, (machine, reloc_type) in MACHINES.items():
        path = ROOT / f"rsrc_windows_{arch}.syso"
        path.write_bytes(coff(machine, reloc_type, rsrc, relocs))
        print("wrote", path.name)


if __name__ == "__main__":
    main()
