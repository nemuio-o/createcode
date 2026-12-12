#!/usr/bin/env bash
set -euo pipefail

repo_root="${1:-$(pwd)}"
version="${VERSION:?VERSION must be set}"
expected_sha256="${LINUXDEPLOY_SHA256:?LINUXDEPLOY_SHA256 must be set}"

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

mv CreateCode-*.AppImage "CreateCode_${version}_linux_x86_64.AppImage"
