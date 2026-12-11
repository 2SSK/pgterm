#!/bin/sh
# Installs pgterm from a GitHub release, Linux or macOS, amd64 or arm64:
#
#   curl -fsSL https://raw.githubusercontent.com/2SSK/pgterm/main/scripts/install.sh | sh
#
#   PGTERM_VERSION      a release tag such as v0.1.0 (default: the latest)
#   PGTERM_INSTALL_DIR  where the binary goes (default: ~/.local/bin)
#
# The archive is checked against the release's checksums.txt before
# anything is installed. No sudo: pick a directory you can write.
set -eu

repo=2SSK/pgterm

fail() {
	printf 'pgterm install: %s\n' "$*" >&2
	exit 1
}

platform() {
	case $(uname -s) in
	Linux) os=linux ;;
	Darwin) os=darwin ;;
	*) fail "no build for $(uname -s): Linux and macOS only" ;;
	esac
	case $(uname -m) in
	x86_64 | amd64) arch=amd64 ;;
	arm64 | aarch64) arch=arm64 ;;
	*) fail "no build for $(uname -m): amd64 and arm64 only" ;;
	esac
	# A shell under Rosetta reports x86_64 on Apple silicon: take the native build.
	if [ "$os" = darwin ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null)" = 1 ]; then
		arch=arm64
	fi
}

fetch() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL -o "$2" "$1" || fail "could not download $1"
	elif command -v wget >/dev/null 2>&1; then
		wget -qO "$2" "$1" || fail "could not download $1"
	else
		fail "needs curl or wget"
	fi
}

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d' ' -f1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d' ' -f1
	else
		fail "needs sha256sum or shasum to check the download"
	fi
}

main() {
	platform
	version=${PGTERM_VERSION:-latest}
	dir=${PGTERM_INSTALL_DIR:-$HOME/.local/bin}
	if [ "$version" = latest ]; then
		base=https://github.com/$repo/releases/latest/download
	else
		base=https://github.com/$repo/releases/download/$version
	fi
	archive=pgterm_${os}_${arch}.tar.gz

	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT INT TERM

	printf 'Downloading pgterm (%s, %s/%s)\n' "$version" "$os" "$arch"
	fetch "$base/$archive" "$tmp/$archive"
	fetch "$base/checksums.txt" "$tmp/checksums.txt"

	want=$(awk -v f="$archive" '$2 == f { print $1 }' "$tmp/checksums.txt")
	[ -n "$want" ] || fail "$archive is not in checksums.txt"
	[ "$(sha256 "$tmp/$archive")" = "$want" ] || fail "checksum mismatch for $archive: not installed"

	tar -xzf "$tmp/$archive" -C "$tmp" pgterm
	mkdir -p "$dir" || fail "cannot create $dir"
	[ -w "$dir" ] || fail "cannot write to $dir: set PGTERM_INSTALL_DIR to a directory you own"
	# Copy then rename, so a running pgterm is never overwritten half way.
	cp "$tmp/pgterm" "$dir/.pgterm.new"
	chmod 0755 "$dir/.pgterm.new"
	mv -f "$dir/.pgterm.new" "$dir/pgterm"

	printf 'Installed %s to %s\n' "$("$dir/pgterm" --version)" "$dir/pgterm"
	# shellcheck disable=SC2016 # $PATH is printed for the profile, not expanded
	case ":$PATH:" in
	*":$dir:"*) ;;
	*) printf '\n%s is not on your PATH. Add it to your shell profile:\n  export PATH="%s:$PATH"\n' "$dir" "$dir" ;;
	esac
}

# Everything runs from here, so a download cut short runs nothing.
main "$@"
