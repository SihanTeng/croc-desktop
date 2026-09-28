#!/usr/bin/env python3
"""Replace Wails' desktop-derived iOS icons with the opaque mobile source.

Uses Python's standard library and macOS sips; no Pillow dependency at build time.
"""
import json
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
catalog = Path(sys.argv[1]) if len(sys.argv) > 1 else ROOT / "build/ios/xcode/main/Assets.xcassets/AppIcon.appiconset"
contents = json.loads((catalog / "Contents.json").read_text())
for spec in contents.get("images", []):
    if "filename" not in spec:
        continue
    size = round(float(spec["size"].split("x")[0]) * float(spec.get("scale", "1x")[:-1]))
    subprocess.run(["sips", "-z", str(size), str(size), str(ROOT / "build/ios/icon.png"), "--out", str(catalog / spec["filename"])], check=True, stdout=subprocess.DEVNULL)
print("Updated opaque iOS app icons in", catalog)
