"""Copy the app icon from assets/icons/ into web/icons/ for the browser, and
make packaging/macos/reoman.icns for the Mac app. (Linux uses web/icons/icon-512.png,
the Windows program icon comes from scripts/make_syso.py.)

assets/icons/ is the source (SVG, ICO, PNG 16–512). The web page also needs
sizes and shapes that are not in it:
  - icon-192.png: scaled down from app-512.png,
  - apple-touch-icon.png (180) and icon-maskable-*.png: full square without the
    transparent corners (iOS rounds them itself, Android cuts its own shape).
    The corners get the background blue; the motif already sits inside the
    80 % circle Android keeps.

Only needs Pillow:

    python scripts/make_icons.py
"""

from __future__ import annotations

import shutil
from pathlib import Path

from PIL import Image

ROOT = Path(__file__).resolve().parent.parent
SRC = ROOT / "assets" / "icons"
OUT = ROOT / "web" / "icons"
BLUE = (0x16, 0x88, 0xE8, 255)  # background of app.svg


def main() -> None:
    OUT.mkdir(parents=True, exist_ok=True)
    for old in OUT.iterdir():
        old.unlink()
    shutil.copyfile(SRC / "svg" / "app.svg", OUT / "icon.svg")
    shutil.copyfile(SRC / "ico" / "app.ico", OUT / "favicon.ico")

    app = Image.open(SRC / "png" / "app-512.png").convert("RGBA")
    app.save(OUT / "icon-512.png", optimize=True)
    app.resize((192, 192), Image.LANCZOS).save(OUT / "icon-192.png", optimize=True)

    full = Image.new("RGBA", app.size, BLUE)
    full.alpha_composite(app)
    full = full.convert("RGB")
    full.resize((180, 180), Image.LANCZOS).save(OUT / "apple-touch-icon.png", optimize=True)
    full.save(OUT / "icon-maskable-512.png", optimize=True)
    full.resize((192, 192), Image.LANCZOS).save(OUT / "icon-maskable-192.png", optimize=True)
    print("icons in", OUT)

    write_icns(app, ROOT / "packaging" / "macos" / "reoman.icns")


# .icns for the Mac app: "icns", total length, then per size a 4-letter type,
# its length (with the 8-byte header) and a PNG. Both numbers are big-endian.
ICNS_TYPES = [("icp4", 16), ("icp5", 32), ("ic11", 32), ("ic12", 64), ("ic07", 128),
              ("ic13", 256), ("ic08", 256), ("ic14", 512), ("ic09", 512)]


def write_icns(app: Image.Image, path: Path) -> None:
    import io
    import struct

    body = b""
    for kind, size in ICNS_TYPES:
        img = app if size == app.width else app.resize((size, size), Image.LANCZOS)
        buf = io.BytesIO()
        img.save(buf, "PNG", optimize=True)
        png = buf.getvalue()
        body += kind.encode("ascii") + struct.pack(">I", len(png) + 8) + png
    path.write_bytes(b"icns" + struct.pack(">I", len(body) + 8) + body)
    print("wrote", path)


if __name__ == "__main__":
    main()
