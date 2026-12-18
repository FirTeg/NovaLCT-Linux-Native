#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
VERSION="${VERSION:-0.6.0}"
BIN="${ROOT_DIR}/bin/novalct"
OUT_DIR="${ROOT_DIR}/dist"
TOPDIR="${OUT_DIR}/rpmbuild"

if [[ ! -x "${BIN}" ]]; then
  echo "Binary ${BIN} not found; run 'make build' first." >&2
  exit 1
fi

if ! command -v rpmbuild >/dev/null 2>&1; then
  echo "rpmbuild not installed on this host. Run on Fedora (dnf install rpm-build) or via nfpm." >&2
  exit 1
fi

rm -rf "${TOPDIR}"
mkdir -p "${TOPDIR}"/{BUILD,RPMS,SOURCES,SPECS,SRPMS}
cp "${BIN}" "${TOPDIR}/SOURCES/novalct"
cp "${ROOT_DIR}/packaging/udev/60-novastar.rules" "${TOPDIR}/SOURCES/"
cp "${ROOT_DIR}/packaging/desktop/novalct-linux.desktop" "${TOPDIR}/SOURCES/"
cp "${ROOT_DIR}/packaging/desktop/novalct-linux.png" "${TOPDIR}/SOURCES/"
cp "${ROOT_DIR}/packaging/rpm/novalct-linux.spec" "${TOPDIR}/SPECS/"

rpmbuild --define "_topdir ${TOPDIR}" --define "version ${VERSION}" -bb "${TOPDIR}/SPECS/novalct-linux.spec"
cp "${TOPDIR}"/RPMS/*/*.rpm "${OUT_DIR}/"
echo "Built Fedora RPM package(s) in ${OUT_DIR}/"
