#!/bin/sh
# Install gdu from its GitHub releases.
#
#   curl -fsSL https://github.com/dundee/gdu/releases/latest/download/install.sh | sh
#
# Environment variables:
#   GDU_VERSION      release to install, e.g. v6.0.0 (default: latest)
#   GDU_INSTALL_DIR  directory to install into (default: /usr/local/bin,
#                    using sudo if needed, or ~/.local/bin when sudo is missing)
#
# The whole script is wrapped in main, called on the last line, so a download
# cut short never runs a partial script.

set -eu

REPO="dundee/gdu"

say() {
	printf 'gdu-install: %s\n' "$*" >&2
}

die() {
	say "error: $*"
	exit 1
}

has() {
	command -v "$1" >/dev/null 2>&1
}

download() {
	# download URL FILE
	if has curl; then
		curl -fsSL --proto '=https' --tlsv1.2 -o "$2" "$1"
	elif has wget; then
		# BusyBox wget has no --https-only; every URL used here is https anyway
		if wget --help 2>&1 | grep -q -- --https-only; then
			wget -q --https-only -O "$2" "$1"
		else
			wget -q -O "$2" "$1"
		fi
	else
		die "neither curl nor wget is installed"
	fi
}

sha256_of() {
	if has sha256sum; then
		sha256sum "$1" | cut -d ' ' -f 1
	elif has shasum; then
		shasum -a 256 "$1" | cut -d ' ' -f 1
	elif has sha256; then
		sha256 -q "$1"
	elif has openssl; then
		openssl dgst -sha256 "$1" | sed 's/^.*= *//'
	else
		die "no SHA-256 tool found (sha256sum, shasum, sha256 or openssl)"
	fi
}

# big_endian succeeds when this machine stores numbers big-endian, read from
# the ELF header (EI_DATA: 1 little, 2 big) of the shell running us.
big_endian() {
	[ "$(od -An -tu1 -j5 -N1 /bin/sh 2>/dev/null | tr -d ' ')" = "2" ]
}

detect_os() {
	os=$(uname -s)
	case "$os" in
	Linux)
		if [ "$(uname -o 2>/dev/null)" = "Android" ]; then
			echo android
		else
			echo linux
		fi
		;;
	Darwin) echo darwin ;;
	FreeBSD) echo freebsd ;;
	NetBSD) echo netbsd ;;
	OpenBSD) echo openbsd ;;
	MINGW* | MSYS* | CYGWIN* | Windows_NT)
		die "on Windows, install gdu with winget (winget install dundee.gdu) or from https://github.com/$REPO/releases"
		;;
	*) die "unsupported operating system: $os" ;;
	esac
}

detect_arch() {
	# detect_arch OS
	machine=$(uname -m)
	case "$machine" in
	x86_64 | amd64) echo amd64 ;;
	i386 | i486 | i586 | i686 | i86pc | x86) echo 386 ;;
	aarch64 | arm64) echo arm64 ;;
	armv5*) [ "$1" = linux ] && echo armv5l || echo arm ;;
	armv6*) [ "$1" = linux ] && echo armv6l || echo arm ;;
	armv7* | armv8l) [ "$1" = linux ] && echo armv7l || echo arm ;;
	arm*) echo arm ;;
	mips64*)
		if [ "$machine" = mips64el ] || ! big_endian; then echo mips64le; else echo mips64; fi
		;;
	mips*)
		if [ "$machine" = mipsel ] || ! big_endian; then echo mipsle; else echo mips; fi
		;;
	ppc64le | powerpc64le) echo ppc64le ;;
	ppc64 | powerpc64)
		if big_endian; then echo ppc64; else echo ppc64le; fi
		;;
	s390x) echo s390x ;;
	*) die "unsupported architecture: $machine" ;;
	esac
}

asset_name() {
	# asset_name OS ARCH
	# the static build has no runtime dependencies, so it runs on any distro,
	# musl-based ones included
	if [ "$1" = linux ] && [ "$2" = amd64 ]; then
		echo gdu_linux_amd64_static
	else
		echo "gdu_$1_$2"
	fi
}

pick_install_dir() {
	if [ -n "${GDU_INSTALL_DIR:-}" ]; then
		echo "$GDU_INSTALL_DIR"
	elif [ -w /usr/local/bin ] || has sudo; then
		echo /usr/local/bin
	else
		echo "$HOME/.local/bin"
	fi
}

# run_in DIR CMD... runs CMD with sudo when DIR is not writable by us.
run_in() {
	_target=$1
	shift
	if [ -w "$_target" ]; then
		"$@"
	elif has sudo; then
		sudo "$@"
	else
		die "$_target is not writable and sudo is not available; set GDU_INSTALL_DIR"
	fi
}

main() {
	os=$(detect_os)
	arch=$(detect_arch "$os")
	name=$(asset_name "$os" "$arch")

	version=${GDU_VERSION:-latest}
	if [ "$version" = latest ]; then
		base="https://github.com/$REPO/releases/latest/download"
	else
		case "$version" in
		v*) ;;
		*) version="v$version" ;;
		esac
		base="https://github.com/$REPO/releases/download/$version"
	fi

	tmp=$(mktemp -d 2>/dev/null || mktemp -d -t gdu-install)
	trap 'rm -rf "$tmp"' EXIT
	trap 'exit 1' HUP INT TERM

	say "downloading $name.tgz ($version)"
	download "$base/$name.tgz" "$tmp/$name.tgz" ||
		die "could not download $base/$name.tgz"
	download "$base/sha256sums.txt" "$tmp/sha256sums.txt" ||
		die "could not download $base/sha256sums.txt"

	expected=$(awk -v f="$name.tgz" '$2 == f || $2 == "*" f { print $1 }' "$tmp/sha256sums.txt")
	[ -n "$expected" ] || die "$name.tgz is not listed in sha256sums.txt"
	actual=$(sha256_of "$tmp/$name.tgz")
	[ "$expected" = "$actual" ] ||
		die "checksum mismatch for $name.tgz (expected $expected, got $actual)"
	say "checksum verified"

	tar -xzf "$tmp/$name.tgz" -C "$tmp" "$name" ||
		die "could not extract $name from $name.tgz"

	dir=$(pick_install_dir)
	if [ ! -d "$dir" ]; then
		parent=$(dirname "$dir")
		while [ ! -d "$parent" ]; do parent=$(dirname "$parent"); done
		run_in "$parent" mkdir -p "$dir"
	fi
	if [ ! -w "$dir" ] && has sudo; then
		say "$dir is not writable, using sudo"
	fi
	run_in "$dir" install -m 0755 "$tmp/$name" "$dir/gdu"

	installed=$("$dir/gdu" --version 2>/dev/null | awk 'NR == 1 { print $NF }') || true
	say "installed gdu ${installed:-$version} to $dir/gdu"
	case ":$PATH:" in
	*":$dir:"*) ;;
	*) say "warning: $dir is not in your PATH" ;;
	esac
	say "update it later with: gdu --self-update"
}

main "$@"
