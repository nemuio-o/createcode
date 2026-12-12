#!/usr/bin/env bash
#
# Build the CreateCode desktop AppImage with linuxdeploy.
#
# Usage:
#   VERSION=<version> LINUXDEPLOY_SHA256=<sha256> \
#     packaging/linux/build-appimage.sh <repo-root>
#
# env:
#   VERSION             release version used in the output file name (required)
#   LINUXDEPLOY_SHA256  SHA-256 of the pinned linuxdeploy AppImage (required)
#
# The AppImage is thin on purpose: it bundles no shared libraries and uses the
# host's GTK3 and WebKitGTK 4.1 (libwebkit2gtk-4.1-0). WebKitGTK always starts
# its WebKitWebProcess / WebKitNetworkProcess helpers from the host's install
# path, so bundling libwebkit2gtk from the build host makes the UI process and
# the helpers different WebKit versions, and the window stays blank. The build
# fails if linuxdeploy copies any library into the AppDir. Set
# APPIMAGE_EXTRACT_AND_RUN=1 so the tool itself runs on CI hosts without FUSE.
set -euo pipefail

repo_root="${1:-$(pwd)}"
version="${VERSION:?VERSION must be set}"
expected_sha256="${LINUXDEPLOY_SHA256:?LINUXDEPLOY_SHA256 must be set}"

# Pinned linuxdeploy release; bump the tag and the SHA-256 together.
linuxdeploy_tag="1-alpha-20251107-1"
linuxdeploy_url="https://github.com/linuxdeploy/linuxdeploy/releases/download/${linuxdeploy_tag}/linuxdeploy-x86_64.AppImage"

binary="${repo_root}/desktop/dist/CreateCode"
desktop_file="${repo_root}/packaging/linux/createcode.desktop"
icon_file="${repo_root}/desktop/frontend/public/icons/icon-512.png"

if [[ ! -x "${binary}" ]]; then
  echo "missing desktop binary: ${binary}" >&2
  exit 1
fi

appdir="$(mktemp -d)"
tool_dir="$(mktemp -d)"
cleanup() {
  rm -rf "${appdir}" "${tool_dir}"
}
trap cleanup EXIT

install -d \
  "${appdir}/usr/bin" \
  "${appdir}/usr/share/applications" \
  "${appdir}/usr/share/icons/hicolor/512x512/apps"
install -m 0755 "${binary}" "${appdir}/usr/bin/CreateCode"
install -m 0644 "${desktop_file}" "${appdir}/usr/share/applications/createcode.desktop"
install -m 0644 "${icon_file}" "${appdir}/usr/share/icons/hicolor/512x512/apps/createcode.png"

# linuxdeploy also looks for the desktop file and icon at the AppDir root.
cp "${appdir}/usr/share/applications/createcode.desktop" "${appdir}/createcode.desktop"
cp "${appdir}/usr/share/icons/hicolor/512x512/apps/createcode.png" "${appdir}/createcode.png"

curl -fsSL -o "${tool_dir}/linuxdeploy-x86_64.AppImage" "${linuxdeploy_url}"
echo "${expected_sha256}  ${tool_dir}/linuxdeploy-x86_64.AppImage" | sha256sum -c -
chmod +x "${tool_dir}/linuxdeploy-x86_64.AppImage"

export APPIMAGE_EXTRACT_AND_RUN=1
"${tool_dir}/linuxdeploy-x86_64.AppImage" \
  --appdir "${appdir}" \
  --desktop-file "${appdir}/usr/share/applications/createcode.desktop" \
  --icon-file "${appdir}/usr/share/icons/hicolor/512x512/apps/createcode.png" \
  --executable "${appdir}/usr/bin/CreateCode" \
  --exclude-library '*' \
  --output appimage

bundled="$(find "${appdir}/usr/lib" -name '*.so*' 2>/dev/null || true)"
if [[ -n "${bundled}" ]]; then
  echo "linuxdeploy bundled shared libraries; the AppImage must use the host's:" >&2
  echo "${bundled}" >&2
  exit 1
fi

# linuxdeploy writes to the current directory; normalize the asset name.
mv CreateCode-*.AppImage "CreateCode_${version}_linux_x86_64.AppImage"
