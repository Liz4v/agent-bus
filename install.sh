#!/bin/sh
# Installs the agent-bus binary for Linux and macOS.
#
#   curl -fsSL https://github.com/Liz4v/agent-bus/releases/latest/download/install.sh | sh
#   sh install.sh [--version vX.Y.Z] [--dir DIR]
#
# Options may also be given as AGENT_BUS_VERSION and AGENT_BUS_INSTALL_DIR.
# The default directory is ~/.local/bin. The binary is downloaded together with
# SHA256SUMS and checked before anything is installed; the install itself is a
# rename, so a running agent-bus keeps working through an upgrade.
#
# AGENT_BUS_DOWNLOAD_BASE replaces the GitHub releases address (for mirrors
# and tests). It is printed whenever it is set.

set -eu

default_base="https://github.com/Liz4v/agent-bus/releases"
supported="linux-amd64, linux-arm64, linux-armv7, darwin-amd64, darwin-arm64"

say() { printf '%s\n' "$*"; }
err() { printf 'install.sh: %s\n' "$*" >&2; }
die() { err "$*"; exit 1; }

version="${AGENT_BUS_VERSION:-}"
dir="${AGENT_BUS_INSTALL_DIR:-}"
while [ $# -gt 0 ]; do
	case "$1" in
	--version) [ $# -ge 2 ] || { err "--version needs a value"; exit 2; }; version="$2"; shift 2 ;;
	--dir) [ $# -ge 2 ] || { err "--dir needs a value"; exit 2; }; dir="$2"; shift 2 ;;
	-h | --help)
		say "usage: sh install.sh [--version vX.Y.Z] [--dir DIR]"
		exit 0
		;;
	*) err "unknown argument $1"; exit 2 ;;
	esac
done
if [ -z "$dir" ]; then
	[ -n "${HOME:-}" ] || die "HOME is not set; pass --dir DIR"
	dir="$HOME/.local/bin"
fi

if [ -n "$version" ]; then
	case "$version" in v*) ;; *) version="v$version" ;; esac
	case "$version" in
	v[0-9]*.[0-9]*.[0-9]*) ;;
	*) err "the version must look like v1.2.3, not $version"; exit 2 ;;
	esac
	case "$version" in *[!v0-9.]*) err "the version must look like v1.2.3, not $version"; exit 2 ;; esac
fi

base="${AGENT_BUS_DOWNLOAD_BASE:-$default_base}"
base="${base%/}"
if [ -n "${AGENT_BUS_DOWNLOAD_BASE:-}" ]; then
	say "Downloading from $base (AGENT_BUS_DOWNLOAD_BASE)"
fi
if [ -n "$version" ]; then
	url_dir="$base/download/$version"
else
	url_dir="$base/latest/download"
fi

# --- which build ---------------------------------------------------------
os=$(uname -s)
case "$os" in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) die "unsupported operating system $os; supported platforms: $supported (on Windows use install.ps1)" ;;
esac

machine=$(uname -m)
case "$machine" in
x86_64 | amd64)
	arch=amd64
	# an x86-64 shell under Rosetta on an Apple Silicon Mac
	if [ "$os" = darwin ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || true)" = 1 ]; then
		arch=arm64
	fi
	;;
aarch64 | arm64)
	arch=arm64
	# a 32-bit userland on a 64-bit ARM kernel
	if [ "$os" = linux ] && [ "$(getconf LONG_BIT 2>/dev/null || true)" = 32 ]; then
		arch=armv7
	fi
	;;
armv7l | armv8l) arch=armv7 ;;
*) die "unsupported processor $machine; supported platforms: $supported" ;;
esac
case "$os-$arch" in
linux-amd64 | linux-arm64 | linux-armv7 | darwin-amd64 | darwin-arm64) ;;
*) die "no build for $os-$arch; supported platforms: $supported" ;;
esac
asset="agent-bus-$os-$arch"

# --- tools -----------------------------------------------------------------
if command -v curl >/dev/null 2>&1; then
	fetch() { curl -fsSL -o "$2" "$1"; }
elif command -v wget >/dev/null 2>&1; then
	fetch() { wget -qO "$2" "$1"; }
else
	die "neither curl nor wget is installed"
fi
if command -v sha256sum >/dev/null 2>&1; then
	sha256() { sha256sum "$1" | awk '{print $1}'; }
elif command -v shasum >/dev/null 2>&1; then
	sha256() { shasum -a 256 "$1" | awk '{print $1}'; }
else
	die "neither sha256sum nor shasum is installed, so the download cannot be verified"
fi

tmp=$(mktemp -d)
new=""
cleanup() {
	rm -rf "$tmp"
	[ -z "$new" ] || rm -f "$new"
}
trap cleanup EXIT
# A trap replaces the default action of a signal, so the script would carry on
# after Ctrl-C: end it, and let the EXIT trap clean up.
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

# --- download and verify ---------------------------------------------------
say "Downloading $asset${version:+ $version}..."
fetch "$url_dir/$asset" "$tmp/$asset" || die "could not download $url_dir/$asset"
fetch "$url_dir/SHA256SUMS" "$tmp/SHA256SUMS" || die "could not download $url_dir/SHA256SUMS"

want=$(awk -v a="$asset" '$2 == a || $2 == "*" a { print $1; exit }' "$tmp/SHA256SUMS")
[ -n "$want" ] || die "SHA256SUMS has no line for $asset; nothing was installed"
got=$(sha256 "$tmp/$asset")
if [ "$want" != "$got" ]; then
	die "the checksum of $asset does not match SHA256SUMS (expected $want, got $got); nothing was installed"
fi

# --- install ---------------------------------------------------------------
mkdir -p "$dir"
new="$dir/.agent-bus.new.$$"
cp "$tmp/$asset" "$new"
chmod 755 "$new"
mv -f "$new" "$dir/agent-bus"
new=""

say "Installed $dir/agent-bus"
"$dir/agent-bus" version || err "the installed binary did not run (is this the right platform?)"

case ":${PATH:-}:" in
*":$dir:"*) ;;
*)
	say ""
	if [ "$os" = darwin ]; then
		# zsh, the macOS default shell, does not read ~/.profile
		rc="~/.zprofile (zsh, the macOS default shell)"
	else
		rc="~/.profile"
	fi
	say "$dir is not on your PATH. Add it, for example in $rc or your shell's rc file:"
	say "  export PATH=\"$dir:\$PATH\""
	;;
esac
if [ "$os" = darwin ]; then
	say ""
	say "Apps started from the Dock or an IDE do not read your shell's PATH. 'agent-bus setup'"
	say "writes absolute paths for that reason, so run it after installing."
fi

say ""
say "Next steps:"
say "  1. A person sets up an account, in a terminal:"
say "       agent-bus register --broker https://broker-host:7700 --name NAME"
say "     (or the hostmaster's invite command, which includes the broker's key)"
say "  2. Then, in a terminal:  agent-bus setup"
say "  3. Restart Claude Code."
say "  Check everything any time with:  agent-bus doctor"
