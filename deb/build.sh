#!/usr/bin/env bash
# Build .deb package for iot-platform
# Usage: ./deb/build.sh [version]
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$PROJECT_ROOT"

# ── Version ──────────────────────────────────────────────────────────
if [ -n "${1:-}" ]; then
    VERSION="$1"
elif [ -f "$PROJECT_ROOT/version.txt" ]; then
    VERSION="$(tr -d '[:space:]' < "$PROJECT_ROOT/version.txt")"
else
    VERSION="0.0.0-$(date +%Y%m%d)"
fi
echo "==> Building iot-platform_${VERSION}_amd64.deb"

# ── Build web UI ─────────────────────────────────────────────────────
echo "==> Building web UI"
cd web && npm ci && npm run build
cd "$PROJECT_ROOT"

# ── Build Linux binary ───────────────────────────────────────────────
echo "==> Building Linux binary"
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w -X main.Version=${VERSION} -X main.Commit=${COMMIT}" -o bin/platform ./cmd/platform

# ── Prepare staging area ─────────────────────────────────────────────
# Layout:
#   /opt/iot-platform/{bin,etc,lib} — application (certs go under etc/)
#   /var/log/iot-platform           — logs
#   /etc/logrotate.d/iot-platform   — log rotation
STAGE=$(mktemp -d)
trap 'rm -rf "$STAGE"' EXIT

PKG="${STAGE}/iot-platform"
mkdir -p "${PKG}/DEBIAN"
mkdir -p "${PKG}/opt/iot-platform/bin"
mkdir -p "${PKG}/opt/iot-platform/etc/certs"
mkdir -p "${PKG}/opt/iot-platform/etc/automation/nodes"
mkdir -p "${PKG}/opt/iot-platform/lib/automation"
mkdir -p "${PKG}/opt/iot-platform/automation"
mkdir -p "${PKG}/var/log/iot-platform"
mkdir -p "${PKG}/etc/logrotate.d"
mkdir -p "${PKG}/lib/systemd/system"

# Binary
install -m 0755 bin/platform "${PKG}/opt/iot-platform/bin/platform"

# NOTE: config.yml is NOT shipped — postinst creates a placeholder only on
#       fresh install.  On upgrade the existing file is preserved by dpkg.

# Log rotation
install -m 0644 "${SCRIPT_DIR}/logrotate" "${PKG}/etc/logrotate.d/iot-platform"

# Automation editor is bundled: a private Node.js plus Node-RED. The VDS
# image does not have a nodejs package new enough for Node-RED, and a hard
# Depends would leave iot-platform unconfigured.
NODE_VERSION="v20.18.1"
echo "==> Bundling Node.js ${NODE_VERSION} and Node-RED"
NODE_DIST="$(mktemp -d)"
curl -fsSL "https://nodejs.org/dist/${NODE_VERSION}/SHASUMS256.txt" -o "${NODE_DIST}/SHASUMS256.txt"
curl -fsSL "https://nodejs.org/dist/${NODE_VERSION}/node-${NODE_VERSION}-linux-x64.tar.xz" -o "${NODE_DIST}/node-${NODE_VERSION}-linux-x64.tar.xz"
( cd "${NODE_DIST}" && grep "node-${NODE_VERSION}-linux-x64.tar.xz" SHASUMS256.txt | sha256sum -c - )
mkdir -p "${PKG}/opt/iot-platform/automation/runtime"
tar -xJf "${NODE_DIST}/node-${NODE_VERSION}-linux-x64.tar.xz" -C "${PKG}/opt/iot-platform/automation/runtime" --strip-components=1
rm -rf "${PKG}/opt/iot-platform/automation/runtime/include" "${PKG}/opt/iot-platform/automation/runtime/share" "${NODE_DIST}"

install -m 0644 "${PROJECT_ROOT}/deploy/nodered/settings.js" "${PKG}/opt/iot-platform/etc/automation/settings.js"
install -m 0644 "${PROJECT_ROOT}/deploy/nodered/editor.css" "${PKG}/opt/iot-platform/etc/automation/editor.css"
install -m 0644 "${PROJECT_ROOT}/deploy/nodered/flows.json" "${PKG}/opt/iot-platform/etc/automation/flows.json"
install -m 0644 "${PROJECT_ROOT}/deploy/nodered/package.json" "${PKG}/opt/iot-platform/automation/package.json"
install -m 0644 "${PROJECT_ROOT}/deploy/nodered/nodes/package.json" "${PKG}/opt/iot-platform/etc/automation/nodes/package.json"
install -m 0644 "${PROJECT_ROOT}/deploy/nodered/nodes/cogitor.js" "${PKG}/opt/iot-platform/etc/automation/nodes/cogitor.js"
install -m 0644 "${PROJECT_ROOT}/deploy/nodered/nodes/cogitor.html" "${PKG}/opt/iot-platform/etc/automation/nodes/cogitor.html"
install -m 0644 "${PROJECT_ROOT}/deploy/nodered/nodes/topics.js" "${PKG}/opt/iot-platform/etc/automation/nodes/topics.js"
export PATH="${PKG}/opt/iot-platform/automation/runtime/bin:${PATH}"
export npm_config_cache="$(mktemp -d)"
npm install --prefix "${PKG}/opt/iot-platform/automation" --omit=dev --omit=optional --no-audit --no-fund
rm -rf "${npm_config_cache}"

# Systemd units
install -m 0644 "${SCRIPT_DIR}/iot-platform.service" "${PKG}/lib/systemd/system/iot-platform.service"
install -m 0644 "${SCRIPT_DIR}/iot-platform-automation.service" "${PKG}/lib/systemd/system/iot-platform-automation.service"

# Directory ownership
chmod 0755 "${PKG}/opt/iot-platform"
chmod 0755 "${PKG}/opt/iot-platform/etc"
chmod 0755 "${PKG}/opt/iot-platform/etc/certs"
chmod 0755 "${PKG}/opt/iot-platform/lib"
chmod 0755 "${PKG}/opt/iot-platform/lib/automation"
chmod 0755 "${PKG}/opt/iot-platform/etc/automation"
chmod 0755 "${PKG}/opt/iot-platform/automation"
chmod 0755 "${PKG}/var/log/iot-platform"

# ── DEBIAN control files ─────────────────────────────────────────────
sed "s/^Version:.*/Version: ${VERSION}/" "${SCRIPT_DIR}/DEBIAN/control" \
    > "${PKG}/DEBIAN/control"

for f in preinst postinst prerm postrm; do
    install -m 0755 "${SCRIPT_DIR}/DEBIAN/${f}" "${PKG}/DEBIAN/${f}"
done

# ── Build .deb ───────────────────────────────────────────────────────
mkdir -p dist
echo "==> Running dpkg-deb"
dpkg-deb --build --root-owner-group "${PKG}" "dist/iot-platform_${VERSION}_amd64.deb"

echo ""
echo "==> Package ready: dist/iot-platform_${VERSION}_amd64.deb"
ls -lh "dist/iot-platform_${VERSION}_amd64.deb"
echo ""
echo "Install with:"
echo "  sudo dpkg -i dist/iot-platform_${VERSION}_amd64.deb"
echo "  sudo apt-get install -f   # fix dependencies if needed"
