#!/usr/bin/env python3
"""Stamp the app version into every checked-in build asset.

build/config.yml (info.version) is the single source of truth for the
version that committed build assets carry. This script propagates it:

    scripts/stamp-version.py              # re-sync assets from build/config.yml
    scripts/stamp-version.py v0.3.0       # set config.yml to 0.3.0, then sync
    scripts/stamp-version.py v0.3.0 --require-release   # reject pre-releases

Release CI runs it with the git tag before building/packaging (see
.github/workflows/release.yml). Do NOT use `wails3 update build-assets` to
bump versions: it regenerates nfpm.yaml, the iOS plists, entitlements and
other customised files from Wails templates and would revert local fixes.

Windows/Apple version fields must be purely numeric, so a pre-release such
as 1.2.3-rc.1 is written as 1.2.3 there (and the full string elsewhere).
--require-release makes that an error instead; the Windows release job uses
it because an MSI cannot distinguish 1.2.3-rc.1 from 1.2.3 (see release.yml).
"""

from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
SEMVER = re.compile(r"^(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?$")


def sub(path: str, pattern: str, repl: str, count: int = 0, expect: int | None = None) -> None:
    """Regex-replace in a file; fail loudly if the key is missing."""
    p = ROOT / path
    text = p.read_text(encoding="utf-8")
    new, n = re.subn(pattern, repl, text, count=count, flags=re.MULTILINE)
    if n == 0 or (expect is not None and n != expect):
        sys.exit(f"stamp-version: {path}: expected {expect or 'at least 1'} match(es) for {pattern!r}, got {n}")
    if new != text:
        # newline="" keeps the file's existing line endings
        with open(p, "w", encoding="utf-8", newline="") as f:
            f.write(new)
    print(f"  {path}")


def config_version() -> str:
    text = (ROOT / "build/config.yml").read_text(encoding="utf-8")
    m = re.search(r'^info:\n(?:  .*\n)*?  version: "([^"]+)"', text, re.MULTILINE)
    if not m:
        sys.exit("stamp-version: info.version not found in build/config.yml")
    return m.group(1)


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("version", nargs="?", help="new version (a leading 'v' is stripped); default: build/config.yml")
    ap.add_argument("--require-release", action="store_true", help="reject pre-release versions (X.Y.Z only)")
    args = ap.parse_args()

    full = (args.version or config_version()).removeprefix("v")
    m = SEMVER.match(full)
    if not m:
        sys.exit(f"stamp-version: {full!r} is not a semantic version (X.Y.Z or X.Y.Z-pre)")
    if m.group(4) and args.require_release:
        sys.exit(
            f"stamp-version: {full!r} is a pre-release. Windows Installer compares only the first three\n"
            "version fields, so an MSI for it would be indistinguishable from the final release and\n"
            "break MajorUpgrade. Tag releases as vX.Y.Z (bump the patch for test builds)."
        )
    num = ".".join(m.group(1, 2, 3))  # numeric X.Y.Z for Windows/Apple fields
    quad = num + ".0"

    print(f"stamp-version: {full} (numeric {num})")
    # source of truth: info.version and ios.version
    sub("build/config.yml", r'^(  version: )"[^"]*"', rf'\g<1>"{full}"', expect=2)
    # Windows exe resources (wails3 generate syso)
    # Keep the FileVersion string: Windows' FileVersionInfo (Explorer's
    # Details tab, PowerShell's VersionInfo) treats a string table without it
    # as unusable and reports every field blank.
    sub("build/windows/info.json", r'("file_version": )"[^"]*"', rf'\g<1>"{num}"', expect=1)
    sub("build/windows/info.json", r'("product_version": )"[^"]*"', rf'\g<1>"{num}"', expect=1)
    sub("build/windows/info.json", r'("FileVersion": )"[^"]*"', rf'\g<1>"{num}"', expect=1)
    sub("build/windows/info.json", r'("ProductVersion": )"[^"]*"', rf'\g<1>"{full}"', expect=1)
    # first assemblyIdentity is the app's own; the second is Common-Controls 6.0
    sub("build/windows/wails.exe.manifest", r'(<assemblyIdentity type="win32" name="[^"]*" version=)"[^"]*"', rf'\g<1>"{quad}"', count=1, expect=1)
    # NSIS installer (wails3 task windows:package)
    sub("build/windows/nsis/wails_tools.nsh", r'(!define INFO_PRODUCTVERSION )"[^"]*"', rf'\g<1>"{num}"', expect=1)
    # MSI (release.yml); case-sensitive so the <?xml version=?> decl is untouched
    sub("build/windows/wix/Product.wxs", r'(<Product\b[^>]*?\bVersion=)"[^"]*"', rf'\g<1>"{quad}"', expect=1)
    # MSIX reference manifests (4-part, last field must be 0)
    sub("build/windows/msix/app_manifest.xml", r'(<Identity\b[^>]*?\bVersion=)"[^"]*"', rf'\g<1>"{quad}"', expect=1)
    sub("build/windows/msix/template.xml", r'(<PackageInformation\b[^>]*?\bVersion=)"[^"]*"', rf'\g<1>"{quad}"', expect=1)
    # Apple bundles (the release macOS plist is rendered from Info.plist.tpl)
    for plist in ("build/ios/Info.plist", "build/darwin/Info.dev.plist"):
        sub(plist, r'(<key>CFBundleShortVersionString</key>\s*<string>)[^<]*', rf"\g<1>{num}", expect=1)
        sub(plist, r'(<key>CFBundleVersion</key>\s*<string>)[^<]*', rf"\g<1>{num}", expect=1)
    sub("build/ios/Info.dev.plist", r'(<key>CFBundleShortVersionString</key>\s*<string>)[^<]*', rf"\g<1>{num}-dev", expect=1)
    sub("build/ios/Info.dev.plist", r'(<key>CFBundleVersion</key>\s*<string>)[^<]*', rf"\g<1>{num}", expect=1)
    # nfpm.yaml takes ${VERSION} from the environment; Android versionName /
    # versionCode come from the Taskfile VERSION via -PappVersion.


if __name__ == "__main__":
    main()
