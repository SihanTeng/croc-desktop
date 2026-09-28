#!/usr/bin/env python3
"""Export launcher and website icons from the authored raster master. Requires Pillow."""
from pathlib import Path
from PIL import Image, ImageDraw
import json

ROOT = Path(__file__).resolve().parents[1]
source = Image.open(ROOT / "assets/brand/app-icon-master.png").convert("RGB")
full = source.resize((1024, 1024), Image.Resampling.LANCZOS)
# Desktop platforms use an explicit shape; mobile platforms apply their own masks.
tile = full.resize((840, 840), Image.Resampling.LANCZOS).convert("RGBA")
mask = Image.new("L", tile.size)
ImageDraw.Draw(mask).rounded_rectangle((0, 0, 839, 839), radius=188, fill=255)
tile.putalpha(mask)
desktop = Image.new("RGBA", (1024, 1024))
desktop.alpha_composite(tile, (92, 92))
desktop.save(ROOT / "build/appicon.png")
desktop.save(ROOT / "build/darwin/icons.icns", format="ICNS")
for target in ["build/appicon.ico", "build/windows/icon.ico"]:
    desktop.save(ROOT / target, format="ICO", sizes=[(s,s) for s in (16,24,32,48,64,128,256)])
full.save(ROOT / "build/ios/icon.png")
full.save(ROOT / "website/public/icon.png")
# Existing Android launchers and their adaptive foreground bitmaps.
for path in (ROOT / "build/android/app/src/main/res").glob("mipmap-*/*.png"):
    if path.name.startswith("ic_launcher"):
        dimensions = Image.open(path).size
        (desktop if "foreground" in path.name else full).resize(dimensions, Image.Resampling.LANCZOS).save(path)
# Keep any generated Xcode app-icon catalog aligned when it exists.
for contents in (ROOT / "build/ios").rglob("AppIcon.appiconset/Contents.json"):
    for spec in json.loads(contents.read_text()).get("images", []):
        if "filename" not in spec: continue
        size = round(float(spec["size"].split("x")[0]) * float(spec.get("scale", "1x")[:-1]))
        full.resize((size,size), Image.Resampling.LANCZOS).save(contents.parent / spec["filename"])
print("Updated croc-desktop launcher and website icons.")
