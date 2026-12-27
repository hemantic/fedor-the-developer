#!/bin/sh
# Installs Fedor on this machine. Inside a local copy of a GitHub repository, it
# then connects that repository with `fedor init`. Flags go to `fedor init`:
#
#   curl -fsSL https://github.com/hemantic/fedor-the-developer/releases/latest/download/install.sh | sh -s -- --config base
#
# The archive is unpacked only when GitHub confirms that the release workflow of
# this repository built it.
set -eu

source=hemantic/fedor-the-developer
json=no

# stop CODE MESSAGE NEXT
stop() {
  if [ "$json" = yes ]; then
    printf '{"ok":false,"command":"install","changed":[],"result":{},"warnings":[],"next":"%s","error":{"code":%s,"message":"%s"}}\n' "$3" "$1" "$2"
  else
    printf '%s\nNext: %s\n' "$2" "$3" >&2
  fi
  exit "$1"
}

say() { printf '%s\n' "$1" >&2; }

# The whole script is one function, so a download that breaks off runs nothing.
main() {
  for arg in "$@"; do
    [ "$arg" = --json ] && json=yes
  done
  again="run the install command again"

  case "$(uname -s)" in
    Darwin) system=darwin ;;
    Linux) system=linux ;;
    *) stop 1 "Fedor runs on macOS and Linux, not on $(uname -s)" "use a computer with macOS or Linux" ;;
  esac
  case "$(uname -m)" in
    arm64 | aarch64) arch=arm64 ;;
    x86_64 | amd64) arch=x64 ;;
    *) stop 1 "Fedor has no build for the processor $(uname -m)" "use a computer with an arm64 or x64 processor" ;;
  esac
  # A shell under Rosetta reports the wrong processor.
  if [ "$system" = darwin ] && [ "$(sysctl -n hw.optional.arm64 2>/dev/null || echo 0)" = 1 ]; then
    arch=arm64
  fi

  for tool in git tar; do
    command -v "$tool" >/dev/null 2>&1 || stop 1 "$tool is not installed" "install $tool and $again"
  done
  command -v gh >/dev/null 2>&1 || stop 1 "The GitHub command line tool gh is not installed" "install it from https://cli.github.com, run gh auth login, and $again"
  gh auth status >/dev/null 2>&1 || stop 3 "gh is not logged in to GitHub" "run gh auth login and $again"

  archive="fedor_${system}_${arch}.tar.gz"
  place=$(mktemp -d)
  trap 'rm -rf "$place"' EXIT
  trap 'exit 1' HUP INT TERM

  say "Downloading Fedor for $system $arch"
  gh release download --repo "$source" --pattern "$archive" --dir "$place" >/dev/null 2>"$place/problem" ||
    { say "$(cat "$place/problem")"; stop 1 "The newest release could not be downloaded" "check the connection to GitHub and $again"; }
  gh attestation verify "$place/$archive" --repo "$source" --signer-workflow "$source/.github/workflows/release.yml" --source-ref refs/heads/main >/dev/null 2>"$place/problem" ||
    { say "$(cat "$place/problem")"; stop 1 "GitHub does not confirm that the release workflow built this archive, so nothing was installed" "update gh and $again"; }
  mkdir "$place/fedor"
  tar -xzf "$place/$archive" -C "$place/fedor" || stop 1 "The archive could not be unpacked" "$again"

  # The script itself may be the input, so questions go to the terminal.
  status=0
  if [ ! -t 0 ] && [ -t 2 ] && (: </dev/tty) 2>/dev/null; then
    "$place/fedor/fedor" __install "$@" </dev/tty || status=$?
  else
    "$place/fedor/fedor" __install "$@" </dev/null || status=$?
  fi
  exit "$status"
}

main "$@"
