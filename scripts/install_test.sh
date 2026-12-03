#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# Test of scripts/install.sh. A fake release tree (real tar.gz archives, real sha256) is served through the test-only
# override ROBOTELOS_INSTALL_BASE_URL=file://...; uname and cosign are faked through PATH. Archives with hostile
# entries (../evil, absolute path, symlink, hardlink) are written by a small Go program, because bash tar cannot make
# them portably. Run: make release-scripts-test
set -uo pipefail
[ -z "${DBG:-}" ] || set -x
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/release-test-lib.sh
source "$here/release-test-lib.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

script="$here/install.sh"
rel="$work/rel"
fakebin="$work/fakebin"
cosignbin="$work/cosignbin"
home="$work/home"
tmpd="$work/tmp"
mkdir -p "$rel" "$fakebin" "$cosignbin" "$home" "$tmpd"

# winpath DIR: a path that curl understands inside file:// (C:/... under Git Bash, unchanged elsewhere).
winpath() { (cd "$1" && { pwd -W 2>/dev/null || pwd; }); }
base_url="file:///$(winpath "$rel" | sed 's|^/||')"

cat >"$fakebin/uname" <<'FAKE'
#!/bin/sh
case "$1" in
-s) echo "${FAKE_OS:-Linux}" ;;
-m) echo "${FAKE_ARCH:-x86_64}" ;;
*) echo "fake uname: unexpected $*" >&2; exit 99 ;;
esac
FAKE
chmod +x "$fakebin/uname"
cat >"$cosignbin/cosign" <<'FAKE'
#!/bin/sh
echo "cosign $*" >>"$FAKE_LOG"
exit "${FAKE_COSIGN_RC:-0}"
FAKE
chmod +x "$cosignbin/cosign"
export FAKE_LOG="$work/calls.log"

# The Go helper that writes hostile archives: mktar OUT type:name[:link] ...  (types: f file, d dir, s symlink, h hardlink)
mkdir -p "$work/gotar"
cat >"$work/gotar/main.go" <<'GO'
package main

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"strings"
)

func main() {
	out, _ := os.Create(os.Args[1])
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	for _, spec := range os.Args[2:] {
		p := strings.SplitN(spec, ":", 3)
		h := &tar.Header{Name: p[1], Mode: 0o755, Typeflag: tar.TypeReg}
		body := "#!/bin/sh\necho evil\n"
		switch p[0] {
		case "d":
			h.Typeflag, h.Size, body = tar.TypeDir, 0, ""
		case "s":
			h.Typeflag, h.Linkname, h.Size, body = tar.TypeSymlink, p[2], 0, ""
		case "h":
			h.Typeflag, h.Linkname, h.Size, body = tar.TypeLink, p[2], 0, ""
		default:
			h.Size = int64(len(body))
		}
		if err := tw.WriteHeader(h); err != nil {
			panic(err)
		}
		if body != "" {
			tw.Write([]byte(body))
		}
	}
	tw.Close()
	gz.Close()
	out.Close()
}
GO
(cd "$work/gotar" && go build -o "$work/mktar$(go env GOEXE)" main.go) || {
  echo "cannot build the tar helper"
  exit 1
}
mktar="$work/mktar$(go env GOEXE)"

sum_of() { sha256sum "$1" | awk '{print $1}'; }

# mkrelease VERSION OS ARCH: a good release tree under $rel/download/v<VERSION>.
mkrelease() {
  local v="$1" os="$2" arch="$3" d="$rel/download/v$1" st name
  st="$work/stage-$v-$os-$arch"
  mkdir -p "$d" "$st"
  printf '#!/bin/sh\necho "robotelos %s (commit abcdef0, built fake)"\n' "$v" >"$st/robotelos"
  chmod +x "$st/robotelos"
  echo license >"$st/LICENSE"
  name="robotelos_${v}_${os}_${arch}.tar.gz"
  tar -czf "$d/$name" -C "$st" robotelos LICENSE
  resum "$v" "$os" "$arch"
  echo '{"fake":"bundle"}' >"$d/checksums.txt.sigstore.json"
}
# resheck VERSION OS ARCH: recompute checksums.txt after an archive was replaced.
resum() {
  local d="$rel/download/v$1" name="robotelos_$1_$2_$3.tar.gz"
  touch "$d/checksums.txt"
  { grep -v " $name\$" "$d/checksums.txt"; echo "$(sum_of "$d/$name")  $name"; } >"$d/cs.new"
  mv "$d/cs.new" "$d/checksums.txt"
}
set_latest() { printf '%s\n' "$1" >"$rel/latest-url.txt"; }

mkrelease 1.2.3 linux amd64
mkrelease 1.2.3 linux arm64
mkrelease 1.2.3 darwin arm64
mkrelease 1.3.0-rc.1 linux amd64
set_latest "https://github.com/robotelos/robotelos/releases/tag/v1.2.3"

# run [ARGS...]: runs install.sh with the fakes; sets out and code. Extra env goes through the caller (env X=Y run ...).
run() {
  local p="$fakebin:$PATH"
  [ -z "${WITH_COSIGN:-}" ] || p="$cosignbin:$p"
  [ -n "${EXTRA_PATH:-}" ] && p="$EXTRA_PATH:$p"
  out="$(env PATH="$p" HOME="$home" TMPDIR="$tmpd" ROBOTELOS_INSTALL_BASE_URL="${BASE:-$base_url}" bash ${DBG:+-x} "$script" "$@" 2>&1)"
  code=$?
}
absent() {
  local name="$1" hay="$2" sub="$3"
  if [[ "$hay" == *"$sub"* ]]; then bad "$name: output has '$sub': $hay"; else pass "$name"; fi
}
bindir="$work/bin"
installed() { [ -x "$bindir/robotelos" ]; }
reset() { rm -rf "$bindir" "$tmpd"/* ; : >"$FAKE_LOG"; }
no_tmp_left() {
  if [ -z "$(ls -A "$tmpd")" ]; then pass "$1: temp dir removed"; else bad "$1: temp left: $(ls -A "$tmpd")"; fi
}

# --- the script and the main wrapper ---
if [ -f "$script" ]; then
  last="$(grep -v '^[[:space:]]*$' "$script" | tail -n 1)"
  [ "$last" = 'main "$@"' ] && pass "last non-empty line is main \"\$@\"" || bad "last line is '$last'"
else
  bad "scripts/install.sh does not exist"
fi
# The identity regexp equals the one of release-smoke.sh (and MAINTAINERS.md).
want_re="$(grep -m1 '^IDENTITY_REGEXP=' "$here/release-smoke.sh" | sed "s/^IDENTITY_REGEXP='//; s/'\$//")"
got_re="$(grep -m1 '^IDENTITY_REGEXP=' "$script" 2>/dev/null | sed "s/^IDENTITY_REGEXP='//; s/'\$//")"
if [ -n "$want_re" ] && [ "$want_re" = "$got_re" ]; then pass "identity regexp equals release-smoke.sh"; else bad "identity regexp differs: '$got_re' vs '$want_re'"; fi

# --- happy path ---
reset
run --version 1.2.3 --dir "$bindir"
check "happy path" 0 "$code" "$out" "robotelos 1.2.3 (commit abcdef0"
installed && pass "happy: binary installed" || bad "happy: no binary"
[ "$(stat -c %a "$bindir/robotelos" 2>/dev/null)" = 755 ] && pass "happy: mode 755" || bad "happy: mode $(stat -c %a "$bindir/robotelos")"
[ "$(find "$work/bin" -type f | wc -l)" -eq 1 ] && pass "happy: only the binary in --dir" || bad "happy: extra files in --dir"
[ -z "$(find "$home" -type f)" ] && pass "happy: nothing written in HOME" || bad "happy: HOME touched"
check "cosign absent notice" 0 "$code" "$out" "SKIPPED"
check "WARNING for the override" 0 "$code" "$out" "WARNING"
check "PATH hint when dir not on PATH" 0 "$code" "$out" "not on your PATH"
no_tmp_left "happy"

# dir on PATH: no hint; missing dir is created (nested)
reset
EXTRA_PATH="$work/bin2/deep" run --version 1.2.3 --dir "$work/bin2/deep"
check "nested dir created" 0 "$code" "$out" "robotelos 1.2.3"
absent "no PATH hint when on PATH" "$out" "not on your PATH"
rm -rf "$work/bin2"

# arm64 / darwin mapping
reset
FAKE_OS=Darwin FAKE_ARCH=arm64 run --version 1.2.3 --dir "$bindir"
check "darwin arm64 (fake)" 0 "$code" "$out" "robotelos 1.2.3"
reset
FAKE_ARCH=aarch64 run --version 1.2.3 --dir "$bindir"
check "linux aarch64 maps to arm64" 0 "$code" "$out" "robotelos 1.2.3"

# re-install replaces
reset
run --version 1.2.3 --dir "$bindir"
echo old >"$bindir/robotelos"
run --version 1.2.3 --dir "$bindir"
check "re-install" 0 "$code" "$out" "robotelos 1.2.3"
[ -x "$bindir/robotelos" ] && "$bindir/robotelos" version | grep -q 'robotelos 1.2.3' && pass "re-install replaced the file" || bad "re-install did not replace"

# an existing directory named robotelos in the target dir must be refused, not moved into
reset
mkdir -p "$bindir/robotelos"
run --version 1.2.3 --dir "$bindir"
check "target path is a directory: refused" 1 "$code" "$out" "is a directory"
[ ! -e "$bindir/robotelos/robotelos" ] && pass "nothing moved into the directory" || bad "binary landed inside the directory"
rm -rf "$bindir/robotelos"

# --- default version ---
reset
run --dir "$bindir"
check "default resolves latest stable" 0 "$code" "$out" "robotelos 1.2.3"
set_latest "https://github.com/robotelos/robotelos/releases/tag/v1.3.0-rc.1"
reset
run --dir "$bindir"
check "latest redirect to an rc refused" 1 "$code" "$out" "install: FAIL"
installed && bad "rc latest: installed" || pass "rc latest: nothing installed"
for u in "https://github.com/robotelos/robotelos/releases" "https://github.com/robotelos/robotelos/releases/tag/1.2.3" "https://github.com/robotelos/robotelos/releases/tag/v1.2" "https://example.com/x/releases/tag/v1.2.3" ""; do
  set_latest "$u"
  reset
  run --dir "$bindir"
  check "latest url '$u' refused" 1 "$code" "$out" "install: FAIL"
done
set_latest "https://github.com/robotelos/robotelos/releases/tag/v1.2.3"
reset
run --version 1.3.0-rc.1 --dir "$bindir"
check "exact rc version accepted" 0 "$code" "$out" "robotelos 1.3.0-rc.1"

# --- bad arguments ---
for v in v1.2.3 1.2 01.2.3 1.2.3+build latest "1.2.3 " "" "1.2.3-"; do
  reset
  run --version "$v" --dir "$bindir"
  check "non-SemVer --version '$v' refused" 1 "$code" "$out" "install: FAIL"
  installed && bad "version '$v': installed" || true
done
run --bogus
check "unknown flag" 1 "$code" "$out" "install: FAIL"
run --version
check "--version without value" 1 "$code" "$out" "install: FAIL"

# --- unsupported platform ---
reset
FAKE_OS=MINGW64_NT run --version 1.2.3 --dir "$bindir"
check "unsupported OS" 1 "$code" "$out" "unsupported operating system"
FAKE_ARCH=i686 run --version 1.2.3 --dir "$bindir"
check "unsupported arch" 1 "$code" "$out" "unsupported architecture"
installed && bad "unsupported: installed" || pass "unsupported: nothing installed"

# --- checksums ---
reset
cp "$rel/download/v1.2.3/checksums.txt" "$work/cs.bak"
sed -i 's/^[0-9a-f]\{4\}/0000/' "$rel/download/v1.2.3/checksums.txt"
run --version 1.2.3 --dir "$bindir"
check "checksum mismatch" 1 "$code" "$out" "checksum"
installed && bad "mismatch: installed" || pass "mismatch: nothing installed"
no_tmp_left "mismatch"
: >"$rel/download/v1.2.3/checksums.txt"
run --version 1.2.3 --dir "$bindir"
check "empty checksums.txt (missing entry)" 1 "$code" "$out" "no checksum entry"
# a substring-style entry does not satisfy the exact match
sed "s/\$/.sbom.json/" "$work/cs.bak" | head -n 1 >"$rel/download/v1.2.3/checksums.txt"
run --version 1.2.3 --dir "$bindir"
check "sbom-style entry does not match" 1 "$code" "$out" "no checksum entry"
installed && bad "sbom entry: installed" || pass "sbom entry: nothing installed"
# a prefixed name does not match either
sed 's/  /  x/' "$work/cs.bak" | head -n 1 >"$rel/download/v1.2.3/checksums.txt"
run --version 1.2.3 --dir "$bindir"
check "prefixed entry does not match" 1 "$code" "$out" "no checksum entry"
cp "$work/cs.bak" "$rel/download/v1.2.3/checksums.txt"

# --- cosign ---
reset
WITH_COSIGN=1 run --version 1.2.3 --dir "$bindir"
check "cosign present and ok" 0 "$code" "$out" "robotelos 1.2.3"
absent "cosign ok: no skip notice" "$out" "SKIPPED"
grep -qF -- 'verify-blob --bundle checksums.txt.sigstore.json --certificate-oidc-issuer https://token.actions.githubusercontent.com --certificate-identity-regexp' "$FAKE_LOG" && grep -qF -- "$want_re checksums.txt" "$FAKE_LOG" && pass "cosign arguments" || bad "cosign arguments: $(cat "$FAKE_LOG")"
reset
FAKE_COSIGN_RC=1 WITH_COSIGN=1 run --version 1.2.3 --dir "$bindir"
check "cosign failing refuses" 1 "$code" "$out" "signature"
installed && bad "cosign failed: installed" || pass "cosign failed: nothing installed"
no_tmp_left "cosign failing"

# --- hostile archives ---
hostile() { # NAME SPEC...
  local name="$1"
  shift
  reset
  "$mktar" "$rel/download/v1.2.3/robotelos_1.2.3_linux_amd64.tar.gz" "$@"
  resum 1.2.3 linux amd64
  run --version 1.2.3 --dir "$bindir"
  check "$name refused" 1 "$code" "$out" "install: FAIL"
  installed && bad "$name: installed" || pass "$name: nothing installed"
  [ ! -e "$work/evil" ] && [ ! -e "$bindir/../evil" ] || bad "$name: wrote outside"
  no_tmp_left "$name"
}
hostile "dotdot entry" f:robotelos f:../evil
hostile "dotdot inside path" f:robotelos f:a/../../evil
hostile "absolute entry" f:robotelos f:/tmp/evil
hostile "symlink entry" f:robotelos s:link:/etc/passwd
hostile "hardlink entry" f:robotelos h:link:robotelos
hostile "robotelos is a symlink" s:robotelos:/bin/sh
hostile "no robotelos entry" f:LICENSE
hostile "robotelos twice" f:robotelos f:robotelos
hostile "robotelos is a directory" d:robotelos
mkrelease 1.2.3 linux amd64 # restore the good archive
reset
"$mktar" "$rel/download/v1.2.3/robotelos_1.2.3_linux_amd64.tar.gz" f:robotelos f:LICENSE d:third-party/ f:third-party/a.txt
resum 1.2.3 linux amd64
run --version 1.2.3 --dir "$bindir"
check "archive with LICENSE and third-party is accepted" 0 "$code" "$out" "install: "
mkrelease 1.2.3 linux amd64

# --- the override must be a file:// URL ---
reset
BASE="https://example.com/x" run --version 1.2.3 --dir "$bindir"
check "override must be file://" 1 "$code" "$out" "file://"
installed && bad "https override: installed" || pass "https override: nothing installed"

# --- a missing file ---
reset
rm "$rel/download/v1.2.3/checksums.txt.sigstore.json"
run --version 1.2.3 --dir "$bindir"
check "missing sigstore bundle" 1 "$code" "$out" "install: FAIL"
echo '{"fake":"bundle"}' >"$rel/download/v1.2.3/checksums.txt.sigstore.json"

exit "$fail"
