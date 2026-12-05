#!/usr/bin/env python3
"""Tekno LLM Router simgesini SVG'den PNG/ICO'ya üretir (Pillow gerekmez)."""
import os
import re
import subprocess
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SVG = os.path.join(ROOT, "packaging", "icon.svg")
OUT = os.path.join(ROOT, "packaging", "icons")

SVG_CONTENT = """<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024">
  <defs>
    <linearGradient id="bg" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0" stop-color="#0f1b2d"/>
      <stop offset="1" stop-color="#173a63"/>
    </linearGradient>
    <linearGradient id="beam" x1="0" y1="0" x2="1" y2="0">
      <stop offset="0" stop-color="#47d18b"/>
      <stop offset="1" stop-color="#165dff"/>
    </linearGradient>
  </defs>
  <rect x="64" y="64" width="896" height="896" rx="200" fill="url(#bg)"/>
  <circle cx="512" cy="512" r="250" fill="none" stroke="url(#beam)" stroke-width="52"/>
  <circle cx="512" cy="512" r="96" fill="url(#beam)"/>
  <path d="M262 512h140M622 512h140" stroke="url(#beam)" stroke-width="52" stroke-linecap="round"/>
  <path d="M262 512l-56-56M762 512l56-56" stroke="#47d18b" stroke-width="40" stroke-linecap="round"/>
</svg>
"""


def main() -> int:
    os.makedirs(OUT, exist_ok=True)
    with open(SVG, "w", encoding="utf-8") as fh:
        fh.write(SVG_CONTENT)

    renderer = None
    for candidate in ("rsvg-convert", "inkscape", "magick", "convert"):
        if subprocess.call(["which", candidate], stdout=subprocess.DEVNULL) == 0:
            renderer = candidate
            break
    if renderer is None:
        print("SVG dönüştürücü bulunamadı (inkscape/rsvg-convert/imagemagick)", file=sys.stderr)
        return 1

    sizes = {"icon.png": 1024, "icon-512.png": 512, "icon-256.png": 256, "icon-64.png": 64}
    for name, size in sizes.items():
        out = os.path.join(OUT, name)
        if renderer == "rsvg-convert":
            cmd = [renderer, "-w", str(size), "-h", str(size), "-o", out, SVG]
        elif renderer == "inkscape":
            cmd = [renderer, SVG, "--export-type=png", f"--export-filename={out}", f"--export-width={size}", f"--export-height={size}"]
        else:
            cmd = [renderer, "-background", "none", "-resize", f"{size}x{size}", SVG, out]
        if subprocess.call(cmd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) != 0:
            print(f"{name} üretilemedi", file=sys.stderr)
            return 1

    # Windows .ico (çok boyutlu)
    ico = os.path.join(OUT, "icon.ico")
    if renderer in ("magick", "convert"):
        subprocess.check_call([renderer, os.path.join(OUT, "icon-256.png"),
                               "-define", "icon:auto-resize=256,128,64,48,32,16", ico])
    else:
        try:
            from PIL import Image  # type: ignore
            img = Image.open(os.path.join(OUT, "icon-256.png"))
            img.save(ico, sizes=[(256, 256), (128, 128), (64, 64), (48, 48), (32, 32), (16, 16)])
        except Exception as exc:  # noqa: BLE001
            print(f"ico üretilemedi: {exc}", file=sys.stderr)
            return 1
    print("simge hazır:", OUT)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
