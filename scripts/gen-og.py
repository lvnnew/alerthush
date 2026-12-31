#!/usr/bin/env python3
"""Generate site/brand/og.png (1280x640) for alerthush."""
from __future__ import annotations

import os
import struct
import subprocess
import sys
import zlib
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "site" / "brand" / "og.png"
W, H = 1280, 640
BG = (0x0B, 0x11, 0x17)
ACCENT = (0xF5, 0x9E, 0x0B)
MUTED = (0x94, 0xA3, 0xB8)
TITLE = "alerthush"
SUB = "Evidence-backed fixes for noisy Prometheus alerts"


def write_minimal_png(path: Path) -> None:
    """1x1 PNG expanded — fallback only; prefer real generators."""
    # Build a solid-color PNG via raw DEFLATE (simplest: use subprocess convert if below fails)
    raise RuntimeError("minimal PNG stub should not be called without dimensions")


def png_from_rgb_rows(path: Path, width: int, height: int, rows: list[bytes]) -> None:
    raw = b"".join(b"\x00" + row for row in rows)
    compressed = zlib.compress(raw, 9)

    def chunk(tag: bytes, data: bytes) -> bytes:
        return struct.pack(">I", len(data)) + tag + data + struct.pack(">I", zlib.crc32(tag + data) & 0xFFFFFFFF)

    ihdr = struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0)
    with path.open("wb") as f:
        f.write(b"\x89PNG\r\n\x1a\n")
        f.write(chunk(b"IHDR", ihdr))
        f.write(chunk(b"IDAT", compressed))
        f.write(chunk(b"IEND", b""))


def lerp(a: int, b: int, t: float) -> int:
    return int(a + (b - a) * t)


def pil_generate(path: Path) -> bool:
    try:
        from PIL import Image, ImageDraw, ImageFont
    except ImportError:
        return False

    img = Image.new("RGB", (W, H), BG)
    draw = ImageDraw.Draw(img)

    for y in range(H):
        t = y / max(H - 1, 1)
        r = lerp(BG[0], min(255, BG[0] + 18), t * 0.4)
        g = lerp(BG[1], min(255, BG[1] + 22), t * 0.4)
        b = lerp(BG[2], min(255, BG[2] + 35), t * 0.4)
        draw.line([(0, y), (W, y)], fill=(r, g, b))

    # Geometric mark (bell + slash) right side
    cx, cy = 980, 320
    draw.arc((cx - 90, cy - 70, cx + 90, cy + 50), 200, 340, fill=ACCENT, width=6)
    draw.line((cx - 55, cy + 45, cx + 55, cy + 45), fill=ACCENT, width=5)
    draw.arc((cx - 28, cy + 42, cx + 28, cy + 78), 0, 180, fill=ACCENT, width=4)
    draw.line((cx + 70, cy - 85, cx - 75, cy + 95), fill=ACCENT, width=10)
    draw.ellipse((cx - 6, cy - 88, cx + 6, cy - 76), fill=ACCENT)

    for i, h in enumerate([12, 28, 18, 32, 10]):
        x = cx - 130 + i * 14
        draw.line([(x, cy + 30 - h), (x, cy + 30 + h)], fill=ACCENT, width=3)

    font_title = font_sub = None
    for name, size in (("DejaVuSans-Bold.ttf", 96), ("LiberationSans-Bold.ttf", 96), ("FreeSansBold.ttf", 96)):
        try:
            font_title = ImageFont.truetype(name, size)
            break
        except OSError:
            continue
    for name, size in (("DejaVuSans.ttf", 36), ("LiberationSans-Regular.ttf", 36), ("FreeSans.ttf", 36)):
        try:
            font_sub = ImageFont.truetype(name, size)
            break
        except OSError:
            continue
    if font_title is None:
        font_title = ImageFont.load_default()
    if font_sub is None:
        font_sub = ImageFont.load_default()

    draw.text((80, 200), TITLE, fill=ACCENT, font=font_title)
    draw.text((84, 330), SUB, fill=MUTED, font=font_sub)
    draw.rectangle((80, 420, 220, 424), fill=ACCENT)

    path.parent.mkdir(parents=True, exist_ok=True)
    img.save(path, "PNG", optimize=True)
    return True


def imagemagick_generate(path: Path) -> bool:
    if subprocess.run(["which", "convert"], capture_output=True).returncode != 0:
        return False
    path.parent.mkdir(parents=True, exist_ok=True)
    # Annotated canvas + simple vector bell via draw commands
    cmd = [
        "convert",
        "-size",
        f"{W}x{H}",
        f"xc:#{BG[0]:02x}{BG[1]:02x}{BG[2]:02x}",
        "-fill",
        f"#{ACCENT[0]:02x}{ACCENT[1]:02x}{ACCENT[2]:02x}",
        "-stroke",
        f"#{ACCENT[0]:02x}{ACCENT[1]:02x}{ACCENT[2]:02x}",
        "-strokewidth",
        "6",
        "-draw",
        "arc 890,250 1070,430 200,340",
        "-draw",
        "line 935,395 1025,395",
        "-strokewidth",
        "10",
        "-draw",
        "line 1050,235 905,405",
        "-font",
        "DejaVu-Sans-Bold",
        "-pointsize",
        "96",
        "-annotate",
        "+80+280",
        TITLE,
        "-fill",
        f"#{MUTED[0]:02x}{MUTED[1]:02x}{MUTED[2]:02x}",
        "-font",
        "DejaVu-Sans",
        "-pointsize",
        "32",
        "-annotate",
        "+84+400",
        SUB,
        str(path),
    ]
    try:
        subprocess.run(cmd, check=True, capture_output=True)
        return path.is_file()
    except (subprocess.CalledProcessError, FileNotFoundError):
        return False


def solid_png_fallback(path: Path) -> None:
    """Write full-size solid BG PNG (valid but no text) if nothing else works."""
    row = bytes(BG) * W
    rows = [row] * H
    path.parent.mkdir(parents=True, exist_ok=True)
    png_from_rgb_rows(path, W, H, rows)


def main() -> int:
    if pil_generate(OUT):
        print(f"Wrote {OUT} (Pillow)")
        return 0
    if imagemagick_generate(OUT):
        print(f"Wrote {OUT} (ImageMagick)")
        return 0
    print("Pillow and ImageMagick unavailable; writing solid fallback PNG", file=sys.stderr)
    solid_png_fallback(OUT)
    print(f"Wrote {OUT} (fallback)")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())