#!/usr/bin/env bash
# Builds the croc-desktop AppImage from a Linux binary linked against
# WebKitGTK 4.1 (GTK3).
#
#   build/linux/appimage/build-appimage.sh <binary> <icon.png> <output.AppImage>
#
# Why this is not a plain `linuxdeploy -e <binary>`:
#
# libwebkit2gtk-4.1 starts helper programs (WebKitWebProcess,
# WebKitNetworkProcess, WebKitGPUProcess) and loads injected-bundle/ from a
# directory compiled into the library, e.g. /usr/lib/x86_64-linux-gnu/
# webkit2gtk-4.1 on Debian/Ubuntu. linuxdeploy copies the library but not
# the helpers, so the AppImage only started where the host happened to have
# helpers at that Debian path, and even then they came from a different
# WebKit build than the bundled library (issue #3).
#
# So we bundle the helpers from the same build as the library, at the same
# path under AppDir/usr, and patch that path in the bundled library to the
# same-length relative path "././/<rest>", which AppRun resolves by starting
# the app in "$APPDIR/usr". The process must therefore not change its working
# directory while WebKit may spawn helpers.
#
# libwayland-* are excluded so the host's (matching its compositor and
# cursor themes) are used; an older bundled libwayland-cursor recursed
# forever on a self-inheriting cursor theme.
#
# linuxdeploy-plugin-gtk bundles GSettings schemas, GDK pixbuf loaders and
# GTK modules, which the Ubuntu-built GTK would otherwise look for at Ubuntu
# paths. Its hook forces GDK_BACKEND=x11; we drop that line so Wayland
# sessions stay native.
set -euo pipefail

if [ "$#" -ne 3 ]; then
    echo "usage: $0 <binary> <icon.png> <output.AppImage>" >&2
    exit 2
fi

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
binary="$(realpath "$1")"
icon="$(realpath "$2")"
output="$(realpath -m "$3")"
name=croc-desktop
# The single desktop entry shared with the deb/rpm/arch packages (nfpm).
desktop_file="$(cd "$here/.." && pwd)/$name.desktop"
work="${APPIMAGE_WORKDIR:-$(mktemp -d)}"
appdir="$work/AppDir"

arch="$(uname -m)"
# Build tools are downloaded and executed, so each one is pinned to an
# immutable release/commit AND its sha256 is verified before use. Bump both
# deliberately (checksums: `gh api repos/linuxdeploy/linuxdeploy/releases/tags/<tag>`
# lists each asset's digest).
linuxdeploy_tag=1-alpha-20251107-1
case "$arch" in
    x86_64)  linuxdeploy_sha256=c20cd71e3a4e3b80c3483cef793cda3f4e990aca14014d23c544ca3ce1270b4d ;;
    aarch64) linuxdeploy_sha256=620095110d693282b8ebeb244a95b5e911cf8f65f76c88b4b47d16ae6346fcff ;;
    *) echo "error: no pinned linuxdeploy checksum for $arch" >&2; exit 1 ;;
esac
plugin_gtk_commit=7a3fbc31a9e5075073ff8790f26effbac5f84453
plugin_gtk_sha256=b0f4cbc684a0103a9651f0955b635eaea0096b3a66c0f5a2c2aa337960375171

# verify_sha256 <file> <expected>: abort (and delete the file) on mismatch.
verify_sha256() {
    local actual
    actual="$(sha256sum "$1" | cut -d' ' -f1)"
    if [ "$actual" != "$2" ]; then
        echo "error: sha256 mismatch for $1" >&2
        echo "  expected $2" >&2
        echo "  actual   $actual" >&2
        rm -f "$1"
        exit 1
    fi
}

# --- locate WebKit's helper directory -------------------------------------
webkit_libdir="$(pkg-config --variable=libdir webkit2gtk-4.1)"
helper_dir="$webkit_libdir/webkit2gtk-4.1"
for f in WebKitWebProcess WebKitNetworkProcess injected-bundle/libwebkit2gtkinjectedbundle.so; do
    if [ ! -e "$helper_dir/$f" ]; then
        echo "error: $helper_dir/$f not found (install libwebkit2gtk-4.1-dev)" >&2
        exit 1
    fi
done
case "$helper_dir" in
    /usr/*) ;;
    *) echo "error: WebKit helper dir $helper_dir is not under /usr" >&2; exit 1 ;;
esac
# "/usr" -> "././": same length, relative to the working directory AppRun sets.
patched_helper_dir="././${helper_dir#/usr}"
bundled_helper_dir="$appdir/usr${helper_dir#/usr}"

# --- tools -----------------------------------------------------------------
mkdir -p "$work/tools"
linuxdeploy="$work/tools/linuxdeploy-$arch.AppImage"
if [ ! -f "$linuxdeploy" ]; then
    curl -fsSLo "$linuxdeploy" "https://github.com/linuxdeploy/linuxdeploy/releases/download/$linuxdeploy_tag/linuxdeploy-$arch.AppImage"
fi
# Verified on every run, including a cached copy in APPIMAGE_WORKDIR.
verify_sha256 "$linuxdeploy" "$linuxdeploy_sha256"
chmod +x "$linuxdeploy"
plugin_gtk="$work/tools/linuxdeploy-plugin-gtk.sh"
curl -fsSLo "$plugin_gtk" "https://raw.githubusercontent.com/linuxdeploy/linuxdeploy-plugin-gtk/$plugin_gtk_commit/linuxdeploy-plugin-gtk.sh"
verify_sha256 "$plugin_gtk" "$plugin_gtk_sha256"
grep -q '^export GDK_BACKEND=x11' "$plugin_gtk" || { echo "error: plugin-gtk changed; review the GDK_BACKEND override" >&2; exit 1; }
sed -i '/^export GDK_BACKEND=x11/d' "$plugin_gtk"
chmod +x "$plugin_gtk"
export PATH="$work/tools:$PATH" # linuxdeploy discovers plugins on PATH

# --- AppDir ----------------------------------------------------------------
rm -rf "$appdir"
mkdir -p "$appdir/usr/bin" "$bundled_helper_dir"
install -m 0755 "$binary" "$appdir/usr/bin/$name"
# WebKitGPUProcess exists in newer WebKit builds; MiniBrowser is not needed.
for f in WebKitWebProcess WebKitNetworkProcess WebKitGPUProcess injected-bundle; do
    if [ -e "$helper_dir/$f" ]; then
        cp -a "$helper_dir/$f" "$bundled_helper_dir/"
    fi
done
icon_png="$work/$name.png"
cp "$icon" "$icon_png"

cat > "$work/AppRun" <<'EOF'
#!/usr/bin/env bash
this_dir="$(dirname "$(readlink -f "$0")")"
export APPDIR="${APPDIR:-$this_dir}"
for hook in "$this_dir"/apprun-hooks/*.sh; do
    [ -f "$hook" ] && . "$hook"
done
# The bundled libwebkit2gtk finds its helper programs relative to the
# working directory (see build/linux/appimage/build-appimage.sh).
cd "$this_dir/usr" || exit 1
exec "$this_dir/usr/bin/croc-desktop" "$@"
EOF
chmod +x "$work/AppRun"

export DEPLOY_GTK_VERSION=3
export APPIMAGE_EXTRACT_AND_RUN=1 # no FUSE on CI runners or in containers
# linuxdeploy's bundled strip cannot handle .relr.dyn sections from newer toolchains
export NO_STRIP=1
# The env var, unlike --exclude-library, also reaches the linuxdeploy run that
# plugin-gtk starts for its libraries.
export LINUXDEPLOY_EXCLUDED_LIBRARIES='libwayland-*'

deploy_args=(
    --appdir "$appdir"
    -e "$appdir/usr/bin/$name"
    -d "$desktop_file"
    -i "$icon_png"
    --custom-apprun "$work/AppRun"
    --plugin gtk
)
# --deploy-deps-only does not recurse, so list every directory with ELF files.
while IFS= read -r -d '' dir; do
    deploy_args+=(--deploy-deps-only "$dir")
done < <(find "$bundled_helper_dir" -type d -print0)

"$linuxdeploy" "${deploy_args[@]}"

# --- point the bundled WebKit at the bundled helpers -----------------------
webkit_lib="$(find "$appdir/usr/lib" -maxdepth 1 -name 'libwebkit2gtk-4.1.so*' -type f | head -1)"
[ -n "$webkit_lib" ] || { echo "error: libwebkit2gtk-4.1 was not bundled" >&2; exit 1; }
if ! grep -qaF "$helper_dir" "$webkit_lib"; then
    echo "error: $helper_dir not found in $webkit_lib; the helper path patch would be a no-op" >&2
    exit 1
fi
sed -i "s|$helper_dir|$patched_helper_dir|g" "$webkit_lib"
if grep -qaF "$helper_dir" "$webkit_lib"; then
    echo "error: $helper_dir is still present in $webkit_lib" >&2
    exit 1
fi
if find "$appdir/usr/lib" -maxdepth 1 -name 'libwayland-*' | grep -q .; then
    echo "error: libwayland libraries were bundled" >&2
    exit 1
fi

# --- package ---------------------------------------------------------------
# A second run finds everything deployed and only builds the image; it must
# not replace the patched library.
(cd "$work" && OUTPUT="$output" "$linuxdeploy" --appdir "$appdir" --output appimage)

# Check the image itself, not the AppDir.
(cd "$work" && rm -rf squashfs-root && "$output" --appimage-extract >/dev/null)
packed="$work/squashfs-root"
grep -qaF "$patched_helper_dir" "$packed/usr/lib/$(basename "$webkit_lib")" \
    || { echo "error: the packed libwebkit2gtk is not patched" >&2; exit 1; }
for f in WebKitWebProcess WebKitNetworkProcess injected-bundle/libwebkit2gtkinjectedbundle.so; do
    [ -e "$packed/usr${helper_dir#/usr}/$f" ] || { echo "error: $f missing from the AppImage" >&2; exit 1; }
done
rm -rf "$packed"
echo "AppImage written to $output"
