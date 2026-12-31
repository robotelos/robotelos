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
# The fake cosign matches a fixture signing identity (FAKE_COSIGN_IDENTITY, default the release workflow of a tag)
# against the --certificate-identity-regexp it is given, like the real one does with the certificate of the bundle.
cat >"$cosignbin/cosign" <<'FAKE'
#!/bin/sh
echo "cosign $*" >>"$FAKE_LOG"
echo "cosign0 $0" >>"$FAKE_LOG"
re=""
while [ $# -gt 0 ]; do
  case "$1" in
  --certificate-identity-regexp)
    [ $# -ge 2 ] || exit 2
    re="$2"
    shift 2
    ;;
  *) shift ;;
  esac
done
[ -n "$re" ] || { echo "fake cosign: no --certificate-identity-regexp" >&2; exit 2; }
id="${FAKE_COSIGN_IDENTITY:-https://github.com/robotelos/robotelos/.github/workflows/release.yml@refs/tags/v1.2.3}"
printf '%s\n' "$id" | grep -Eq -- "$re" || { echo "fake cosign: identity $id does not match $re" >&2; exit 1; }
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

# fake_tool FILE NAME VERSION: a fake tool binary that accepts ONLY `--version` (anything else exits 64), like the
# real robotelos-arc, robotelos-chat and robotelos-mcpmock. With BAD_TOOL=NAME its --version fails (exit 3).
fake_tool() {
  if [ "${BAD_TOOL:-}" = "$2" ]; then
    printf '#!/bin/sh\necho "%s: broken" >&2\nexit 3\n' "$2" >"$1"
  else
    printf '#!/bin/sh\n[ "$#" -eq 1 ] && [ "$1" = --version ] || { echo "fake %s: unexpected arguments: $*" >&2; exit 64; }\necho "%s %s (fake tool)"\n' "$2" "$2" "$3" >"$1"
  fi
  chmod +x "$1"
}

# mkrelease VERSION OS ARCH: a good release tree under $rel/download/v<VERSION>, with the CLI archive and, unless
# NO_TOOLS=1, the tools archive (robotelos-arc, robotelos-chat, robotelos-mcpmock, LICENSE, third-party/<tool>/... with directory
# entries, the layout of .goreleaser.yaml).
mkrelease() {
  local v="$1" os="$2" arch="$3" d="$rel/download/v$1" st name tst tname
  st="$work/stage-$v-$os-$arch"
  tst="$work/stage-tools-$v-$os-$arch"
  rm -rf "$st" "$tst"
  mkdir -p "$d" "$st" "$tst/third-party/robotelos-arc" "$tst/third-party/robotelos-chat" "$tst/third-party/robotelos-mcpmock"
  printf '#!/bin/sh\necho "robotelos %s (commit abcdef0, built fake)"\n' "$v" >"$st/robotelos"
  chmod +x "$st/robotelos"
  echo license >"$st/LICENSE"
  name="robotelos_${v}_${os}_${arch}.tar.gz"
  tar -czf "$d/$name" -C "$st" robotelos LICENSE
  resum "$v" "$os" "$arch"
  tname="robotelos-tools_${v}_${os}_${arch}.tar.gz"
  if [ "${NO_TOOLS:-}" = 1 ]; then
    rm -f "$d/$tname"
    { grep -v " $tname\$" "$d/checksums.txt"; } >"$d/cs.new"
    mv "$d/cs.new" "$d/checksums.txt"
  else
    fake_tool "$tst/robotelos-arc" robotelos-arc "$v"
    fake_tool "$tst/robotelos-chat" robotelos-chat "$v"
    fake_tool "$tst/robotelos-mcpmock" robotelos-mcpmock "$v"
    echo license >"$tst/LICENSE"
    echo dep >"$tst/third-party/robotelos-arc/LICENSE"
    echo dep >"$tst/third-party/robotelos-chat/LICENSE"
    echo dep >"$tst/third-party/robotelos-mcpmock/LICENSE"
    tar -czf "$d/$tname" -C "$tst" robotelos-arc robotelos-chat robotelos-mcpmock LICENSE third-party
    resum_file "$v" "$tname"
  fi
  echo '{"fake":"bundle"}' >"$d/checksums.txt.sigstore.json"
}
# resum VERSION OS ARCH: recompute checksums.txt after the CLI archive was replaced.
resum() { resum_file "$1" "robotelos_$1_$2_$3.tar.gz"; }
# resum_file VERSION NAME: recompute the checksums.txt entry of NAME.
resum_file() {
  local d="$rel/download/v$1" name="$2"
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

# --- the CLI archive: entries outside the allowlist are refused (also without --tools) ---
hostile "CLI archive with an extra entry" f:robotelos f:LICENSE f:README
hostile "CLI archive with a tool in it" f:robotelos f:robotelos-chat
hostile "CLI archive with a dot component" f:robotelos f:third-party/./x
mkrelease 1.2.3 linux amd64

# --- --tools ---
tools_list() { ls -A "$bindir" 2>/dev/null | tr '\n' ' '; }
# snap: names and sha256 of everything in --dir (empty when the dir is missing).
snap() {
  [ -d "$bindir" ] || return 0
  (cd "$bindir" && ls -A | while IFS= read -r f; do if [ -f "$f" ]; then printf '%s %s\n' "$f" "$(sum_of "$f")"; else printf '%s other\n' "$f"; fi; done)
}
# old_install: --dir holds an earlier robotelos, robotelos-arc, robotelos-chat and robotelos-mcpmock.
old_install() {
  rm -rf "$bindir"
  mkdir -p "$bindir"
  for b in robotelos robotelos-arc robotelos-chat robotelos-mcpmock; do
    printf '#!/bin/sh\necho "old %s"\n' "$b" >"$bindir/$b"
    chmod 755 "$bindir/$b"
  done
}
unchanged() { # NAME BEFORE
  if [ "$(snap)" = "$2" ]; then pass "$1: --dir unchanged"; else bad "$1: --dir changed: $(tools_list)"; fi
}
tools_rel="$rel/download/v1.2.3"
tools_name="robotelos-tools_1.2.3_linux_amd64.tar.gz"

reset
WITH_COSIGN=1 run --tools --version 1.2.3 --dir "$bindir"
check "tools: installs" 0 "$code" "$out" "robotelos 1.2.3 (commit abcdef0"
check "tools: robotelos-arc --version ran" 0 "$code" "$out" "robotelos-arc 1.2.3 (fake tool)"
check "tools: robotelos-chat --version ran" 0 "$code" "$out" "robotelos-chat 1.2.3 (fake tool)"
check "tools: robotelos-mcpmock --version ran" 0 "$code" "$out" "robotelos-mcpmock 1.2.3 (fake tool)"
[ "$(tools_list)" = "robotelos robotelos-arc robotelos-chat robotelos-mcpmock " ] && pass "tools: exactly the four binaries in --dir" || bad "tools: --dir holds '$(tools_list)'"
for b in robotelos robotelos-arc robotelos-chat robotelos-mcpmock; do
  [ "$(stat -c %a "$bindir/$b" 2>/dev/null)" = 755 ] && pass "tools: $b mode 755" || bad "tools: $b mode $(stat -c %a "$bindir/$b" 2>/dev/null)"
done
absent "tools: no skip notice" "$out" "SKIPPED"
grep -qF -- "--certificate-identity-regexp $want_re checksums.txt" "$FAKE_LOG" && pass "tools: cosign arguments unchanged" || bad "tools: cosign arguments: $(cat "$FAKE_LOG")"
[ "$(grep -c '^cosign verify-blob' "$FAKE_LOG")" -eq 1 ] && pass "tools: one signature check covers both archives" || bad "tools: cosign calls: $(cat "$FAKE_LOG")"
grep -q '^cosign0 /' "$FAKE_LOG" && pass "tools: cosign run by an absolute path" || bad "tools: cosign not run by an absolute path: $(cat "$FAKE_LOG")"
no_tmp_left "tools"

# re-install over an earlier install replaces all four
old_install
WITH_COSIGN=1 run --tools --version 1.2.3 --dir "$bindir"
check "tools: re-install" 0 "$code" "$out" "robotelos-mcpmock 1.2.3"
"$bindir/robotelos-chat" --version 2>/dev/null | grep -q 'robotelos-chat 1.2.3' && pass "tools: re-install replaced robotelos-chat" || bad "tools: robotelos-chat not replaced"
[ "$(tools_list)" = "robotelos robotelos-arc robotelos-chat robotelos-mcpmock " ] && pass "tools: no backup or staged file left" || bad "tools: --dir holds '$(tools_list)'"

# default (no --tools): only the CLI, even when the release has the tools archive
reset
WITH_COSIGN=1 run --version 1.2.3 --dir "$bindir"
check "default: installs the CLI" 0 "$code" "$out" "robotelos 1.2.3"
[ "$(tools_list)" = "robotelos " ] && pass "default: no tools installed" || bad "default: --dir holds '$(tools_list)'"
absent "default: no tool version check" "$out" "fake tool"

# missing cosign: refused before anything is downloaded or written
reset
run --tools --version 1.2.3 --dir "$bindir"
check "tools: missing cosign refused" 1 "$code" "$out" "cosign"
absent "tools: missing cosign is not a skip notice" "$out" "SKIPPED"
[ ! -e "$bindir" ] && pass "tools: missing cosign wrote nothing" || bad "tools: missing cosign created --dir"
no_tmp_left "tools missing cosign"
# a cosign found through a relative PATH entry is refused (the check runs in another directory)
reset
mkdir -p "$work/rel-cosign"
cp "$cosignbin/cosign" "$work/rel-cosign/cosign"
out="$(cd "$work" && env PATH="rel-cosign:$fakebin:$PATH" HOME="$home" TMPDIR="$tmpd" ROBOTELOS_INSTALL_BASE_URL="$base_url" bash "$script" --tools --version 1.2.3 --dir "$bindir" 2>&1)"
code=$?
check "tools: cosign on a relative PATH entry refused" 1 "$code" "$out" "absolute"
[ ! -e "$bindir" ] && pass "tools: relative cosign wrote nothing" || bad "tools: relative cosign created --dir"

# wrong checksum of the tools archive
old_install
before="$(snap)"
cp "$tools_rel/checksums.txt" "$work/cs.tools.bak"
sed -i "s/^[0-9a-f]\{4\}\(.*  $tools_name\)\$/0000\1/" "$tools_rel/checksums.txt"
WITH_COSIGN=1 run --tools --version 1.2.3 --dir "$bindir"
check "tools: wrong checksum refused" 1 "$code" "$out" "checksum mismatch for $tools_name"
unchanged "tools: wrong checksum" "$before"
cp "$work/cs.tools.bak" "$tools_rel/checksums.txt"
# no checksum entry for the tools archive
grep -v " $tools_name\$" "$work/cs.tools.bak" >"$tools_rel/checksums.txt"
WITH_COSIGN=1 run --tools --version 1.2.3 --dir "$bindir"
check "tools: missing checksum entry refused" 1 "$code" "$out" "no checksum entry for $tools_name"
unchanged "tools: missing checksum entry" "$before"
cp "$work/cs.tools.bak" "$tools_rel/checksums.txt"

# wrong signing identity: the fake cosign fails the regexp match, not a scripted exit code
old_install
before="$(snap)"
: >"$FAKE_LOG"
FAKE_COSIGN_IDENTITY="https://github.com/attacker/robotelos/.github/workflows/release.yml@refs/tags/v1.2.3" WITH_COSIGN=1 run --tools --version 1.2.3 --dir "$bindir"
check "tools: wrong signing identity refused" 1 "$code" "$out" "signature verification of checksums.txt failed"
check "tools: the identity was matched against the regexp" 1 "$code" "$out" "does not match"
unchanged "tools: wrong identity" "$before"
reset
FAKE_COSIGN_IDENTITY="https://github.com/robotelos/robotelos/.github/workflows/other.yml@refs/heads/main" WITH_COSIGN=1 run --tools --version 1.2.3 --dir "$bindir"
check "tools: other workflow identity refused" 1 "$code" "$out" "signature"
[ ! -e "$bindir/robotelos" ] && pass "tools: other identity installed nothing" || bad "tools: other identity installed"

# a good CLI archive with a bad tools archive leaves --dir unchanged
bad_tools() { # NAME SPEC...
  local name="$1"
  shift
  old_install
  before="$(snap)"
  : >"$FAKE_LOG"
  "$mktar" "$tools_rel/$tools_name" "$@"
  resum_file 1.2.3 "$tools_name"
  WITH_COSIGN=1 run --tools --version 1.2.3 --dir "$bindir"
  check "tools: $name refused" 1 "$code" "$out" "install: FAIL: the archive"
  unchanged "tools: $name" "$before"
  [ ! -e "$work/evil" ] && [ ! -e "$bindir/../evil" ] || bad "tools: $name wrote outside"
  no_tmp_left "tools: $name"
}
bad_tools "extra entry" f:robotelos-arc f:robotelos-chat f:robotelos-mcpmock f:LICENSE f:evil
bad_tools "the CLI in the tools archive" f:robotelos-arc f:robotelos-chat f:robotelos-mcpmock f:robotelos
bad_tools "dotdot entry" f:robotelos-arc f:robotelos-chat f:robotelos-mcpmock f:../evil
bad_tools "dotdot under third-party" f:robotelos-arc f:robotelos-chat f:robotelos-mcpmock f:third-party/../../evil
bad_tools "absolute entry" f:robotelos-arc f:robotelos-chat f:robotelos-mcpmock f:/tmp/evil
bad_tools "symlink under third-party" f:robotelos-arc f:robotelos-chat f:robotelos-mcpmock s:third-party/x:/etc/passwd
bad_tools "tool is a symlink" f:robotelos-arc s:robotelos-chat:/bin/sh f:robotelos-mcpmock
bad_tools "tool is a hardlink" f:robotelos-arc f:robotelos-chat h:robotelos-mcpmock:robotelos-chat
bad_tools "tool is a directory" f:robotelos-arc d:robotelos-chat/ f:robotelos-mcpmock
bad_tools "tool missing" f:robotelos-arc f:robotelos-chat f:LICENSE
bad_tools "robotelos-arc missing" f:robotelos-chat f:robotelos-mcpmock f:LICENSE
bad_tools "tool twice" f:robotelos-arc f:robotelos-chat f:robotelos-mcpmock f:robotelos-mcpmock
mkrelease 1.2.3 linux amd64
# directory entries under third-party are allowed
reset
"$mktar" "$tools_rel/$tools_name" f:robotelos-arc f:robotelos-chat f:robotelos-mcpmock f:LICENSE d:third-party/ d:third-party/robotelos-chat/ f:third-party/robotelos-chat/LICENSE
resum_file 1.2.3 "$tools_name"
WITH_COSIGN=1 run --tools --version 1.2.3 --dir "$bindir"
check "tools: third-party directory entries accepted" 0 "$code" "$out" "install: "
mkrelease 1.2.3 linux amd64

# a release without a tools archive
NO_TOOLS=1 mkrelease 1.2.5 linux amd64
old_install
before="$(snap)"
WITH_COSIGN=1 run --tools --version 1.2.5 --dir "$bindir"
check "tools: release without a tools archive refused" 1 "$code" "$out" "release v1.2.5 has no tools archive"
unchanged "tools: no tools archive" "$before"
reset
WITH_COSIGN=1 run --version 1.2.5 --dir "$bindir"
check "default: release without a tools archive still installs the CLI" 0 "$code" "$out" "robotelos 1.2.5"

# an existing target that cannot be replaced is refused before any rename
old_install
rm -f "$bindir/robotelos-mcpmock"
mkdir "$bindir/robotelos-mcpmock"
before="$(snap)"
WITH_COSIGN=1 run --tools --version 1.2.3 --dir "$bindir"
check "tools: a directory in place of a tool refused" 1 "$code" "$out" "is a directory"
unchanged "tools: directory target" "$before"

# rollback: the rename of the last target fails, the three renamed before it are rolled back
mvbin="$work/mvbin"
mkdir -p "$mvbin"
real_mv="$(command -v mv)"
cat >"$mvbin/mv" <<FAKE
#!/bin/sh
for last; do :; done
case "\$last" in
*/robotelos-mcpmock)
  case "\$*" in *.robotelos-mcpmock.new.*) echo "fake mv: refusing \$*" >&2; exit 1 ;; esac ;;
esac
exec "$real_mv" "\$@"
FAKE
chmod +x "$mvbin/mv"
old_install
before="$(snap)"
EXTRA_PATH="$mvbin" WITH_COSIGN=1 run --tools --version 1.2.3 --dir "$bindir"
check "tools: failing target refused" 1 "$code" "$out" "fake mv: refusing"
unchanged "tools: failing target rolled back" "$before"
"$bindir/robotelos" version 2>/dev/null | grep -q 'old robotelos' && pass "tools: the CLI is the old one again" || bad "tools: CLI not rolled back"
# the same on an empty --dir: nothing stays behind
reset
EXTRA_PATH="$mvbin" WITH_COSIGN=1 run --tools --version 1.2.3 --dir "$bindir"
check "tools: failing target on an empty dir refused" 1 "$code" "$out" "fake mv: refusing"
[ -z "$(tools_list)" ] && pass "tools: failing target on an empty dir left nothing" || bad "tools: left '$(tools_list)'"

# a failing --version check after the renames rolls back to the previous files
BAD_TOOL=robotelos-mcpmock mkrelease 1.2.6 linux amd64
old_install
before="$(snap)"
WITH_COSIGN=1 run --tools --version 1.2.6 --dir "$bindir"
check "tools: failing version check refused" 1 "$code" "$out" "robotelos-mcpmock --version"
check "tools: failing version check says it rolled back" 1 "$code" "$out" "rolled back"
unchanged "tools: failing version check rolled back" "$before"
reset
WITH_COSIGN=1 run --tools --version 1.2.6 --dir "$bindir"
check "tools: failing version check on an empty dir refused" 1 "$code" "$out" "--version"
[ -z "$(tools_list)" ] && pass "tools: failing version check on an empty dir left nothing" || bad "tools: left '$(tools_list)'"

# --- interrupts: an INT/TERM at any step of the transaction never loses the previous file ---
# sigbin holds a fake cp and mv: each runs the real command, then, when "<cmd> <args>" matches the glob SIG_AT, sends
# TERM to its parent (the installer), like a Ctrl-C right after that step.
sigbin="$work/sigbin"
mkdir -p "$sigbin"
for c in cp mv; do
  cat >"$sigbin/$c" <<FAKE
#!/bin/sh
"$(command -v "$c")" "\$@" || exit \$?
case "$c \$*" in
\${SIG_AT:-}) [ -z "\${SIG_AT:-}" ] || kill -TERM \$PPID ;;
esac
exit 0
FAKE
  chmod +x "$sigbin/$c"
done
cli_old() { rm -rf "$bindir"; mkdir -p "$bindir"; printf '#!/bin/sh\necho "old robotelos"\n' >"$bindir/robotelos"; chmod 755 "$bindir/robotelos"; }
interrupted() { # NAME SIG_AT: the default (CLI-only) install over an earlier robotelos, interrupted after SIG_AT
  cli_old
  before="$(snap)"
  SIG_AT="$2" EXTRA_PATH="$sigbin" run --version 1.2.3 --dir "$bindir"
  [ "$code" -ne 0 ] && pass "$1: the interrupted install fails" || bad "$1: exit $code: $out"
  unchanged "$1" "$before"
  "$bindir/robotelos" 2>/dev/null | grep -q 'old robotelos' && pass "$1: the previous robotelos is in place" || bad "$1: robotelos lost or replaced: $out"
}
interrupted "interrupt after the backup step" "* */robotelos */.robotelos.bak.*"
interrupted "interrupt after the staged file is renamed into place" "mv * */.robotelos.new.* */robotelos"
reset
SIG_AT="mv * */.robotelos.new.* */robotelos" EXTRA_PATH="$sigbin" run --version 1.2.3 --dir "$bindir"
[ "$code" -ne 0 ] && pass "interrupt on a new target: fails" || bad "interrupt on a new target: exit $code: $out"
[ -z "$(tools_list)" ] && pass "interrupt on a new target: the new file is removed" || bad "interrupt on a new target: left '$(tools_list)'"
old_install
before="$(snap)"
SIG_AT="* */robotelos-chat */.robotelos-chat.bak.*" EXTRA_PATH="$sigbin" WITH_COSIGN=1 run --tools --version 1.2.3 --dir "$bindir"
[ "$code" -ne 0 ] && pass "tools: interrupt after a backup step fails" || bad "tools: interrupt: exit $code: $out"
unchanged "tools: interrupt after a backup step" "$before"

# --- a symlink target (also a dangling one) is a link again after a roll back ---
failmv="$work/failmv"
mkdir -p "$failmv"
cat >"$failmv/mv" <<FAKE
#!/bin/sh
case "\$*" in *.robotelos.new.*) echo "fake mv: refusing \$*" >&2; exit 1 ;; esac
exec "$(command -v mv)" "\$@"
FAKE
chmod +x "$failmv/mv"
link_rollback() { # NAME LINK-TARGET
  rm -rf "$bindir"
  mkdir -p "$bindir"
  if ! MSYS=winsymlinks:nativestrict ln -s "$2" "$bindir/robotelos" 2>/dev/null || [ ! -L "$bindir/robotelos" ]; then
    echo "  SKIP $1: this system cannot create a real symlink (Git Bash without the symlink privilege)"
    return 0
  fi
  MSYS=winsymlinks:nativestrict EXTRA_PATH="$failmv" run --version 1.2.3 --dir "$bindir"
  check "$1: the failing rename is refused" 1 "$code" "$out" "fake mv: refusing"
  if [ -L "$bindir/robotelos" ] && [ "$(readlink "$bindir/robotelos")" = "$2" ]; then pass "$1: still a link to $2"; else bad "$1: not the old link: $(ls -la "$bindir")"; fi
  [ "$(tools_list)" = "robotelos " ] && pass "$1: no backup or staged file left" || bad "$1: --dir holds '$(tools_list)'"
}
echo old >"$work/old-cli"
link_rollback "symlink target rolled back" "$work/old-cli"
link_rollback "dangling symlink target rolled back" "$work/no-such-file"

# bad arguments
run --tools=yes
check "tools: --tools takes no value" 1 "$code" "$out" "unknown argument"

# Snapshot installs bind all three archives to the signed snapshot version.
snapshot_version="0.0.0-dev.42+abcdef0"
snapshot_identity="https://github.com/robotelos/robotelos/.github/workflows/snapshot.yml@refs/heads/main"
mkrelease "$snapshot_version" linux amd64
snapshot_dir="$rel/download/snapshot"
mv "$rel/download/v$snapshot_version" "$snapshot_dir"
snapshot_server="robotelos-server_${snapshot_version}_linux_amd64.tar.gz"
snapshot_stage="$work/snapshot-server"
mkdir -p "$snapshot_stage"
server_programs=(robotelos-control-plane robotelos-data-plane robotelos-migrate robotelos-fleet-agent robotelos-mcp-server)
for program in "${server_programs[@]}"; do
  fake_tool "$snapshot_stage/$program" "$program" "$snapshot_version"
done
tar -czf "$snapshot_dir/$snapshot_server" -C "$snapshot_stage" "${server_programs[@]}"
printf '%s  %s\n' "$(sum_of "$snapshot_dir/$snapshot_server")" "$snapshot_server" >>"$snapshot_dir/checksums.txt"
reset
if ! command -v cosign >/dev/null 2>&1; then
  run --snapshot --dir "$bindir"
  check "snapshot requires cosign" 1 "$code" "$out" "--snapshot needs cosign"
fi
WITH_COSIGN=1 run --snapshot --dir "$bindir"
check "snapshot rejects release signer" 1 "$code" "$out" "signature verification"
[ ! -e "$bindir" ] || bad "snapshot touched the install dir before verification"
WITH_COSIGN=1 FAKE_COSIGN_IDENTITY="$snapshot_identity" run --snapshot --dir "$bindir"
check "snapshot installs matching binaries" 0 "$code" "$out" "$snapshot_version"
for program in robotelos robotelos-chat "${server_programs[@]}"; do
  [ -x "$bindir/$program" ] && pass "snapshot installed $program" || bad "snapshot missing $program"
done
reset
WITH_COSIGN=1 FAKE_COSIGN_IDENTITY="$snapshot_identity" run --snapshot --version 1.2.3 --dir "$bindir"
check "snapshot rejects combined selectors" 1 "$code" "$out" "cannot be combined"
WITH_COSIGN=1 FAKE_COSIGN_IDENTITY="$snapshot_identity" run --version 1.2.3 --dir "$bindir"
check "stable release rejects snapshot signer" 1 "$code" "$out" "signature verification"
printf '\nchanged\n' >>"$snapshot_dir/$snapshot_server"
WITH_COSIGN=1 FAKE_COSIGN_IDENTITY="$snapshot_identity" run --snapshot --dir "$bindir"
check "snapshot rejects changed server archive" 1 "$code" "$out" "checksum mismatch"
[ ! -e "$bindir" ] || bad "snapshot touched the install dir before archive verification"

exit "$fail"
