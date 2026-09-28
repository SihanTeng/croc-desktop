# croc-desktop icon

`app-icon-master.png` is the authored raster source, generated for this project on 2026-09-28. The white crocodile and blue identity are retained; the file sheet represents transfer.

Regenerate platform sizes with `python3 scripts/generate-icons.py` (Pillow required). Desktop exports have transparent padding and rounded corners; iOS stays opaque for the system mask. The website consumes the same source.

The iOS Xcode-generation task runs `scripts/generate-ios-icons.py` after Wails generation, so the opaque mobile source replaces the desktop-padded default. That build step uses only Python and macOS `sips`.
