"""The pages of a scan, one picture each (also TIFF with several pages), as one PDF.

Usage: seiten2pdf.py <target.pdf> <page> [<page> …]
"""
import sys
from pathlib import Path


def main():
    for stream in (sys.stdout, sys.stderr):      # a name outside Windows' code page must not end the run
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8", errors="replace")
    from PIL import Image, ImageSequence

    Image.MAX_IMAGE_PIXELS = 200_000_000
    target, pages = Path(sys.argv[1]), []
    for name in sys.argv[2:]:
        with Image.open(name) as picture:
            for frame in ImageSequence.Iterator(picture):
                dpi = frame.info.get("dpi") or (200, 200)
                page = frame.convert("1") if frame.mode == "1" else frame.convert("RGB")
                pages.append((page.copy(), max(72, min(1200, float(dpi[0] or 200)))))
    if not pages:
        sys.exit("keine Seiten")
    first, dpi = pages[0]
    first.save(target, "PDF", save_all=True, append_images=[p for p, _ in pages[1:]], resolution=dpi)
    print("ok:", target)


if __name__ == "__main__":
    if len(sys.argv) < 3:
        sys.exit(__doc__)
    main()
