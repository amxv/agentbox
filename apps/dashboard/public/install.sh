#!/bin/sh
# Installs the agentbox command on macOS and Linux, or updates it:
#
#   curl -fsSL https://agentbox.ashray.xyz/install.sh | sh
#
# It downloads one file from GitHub Releases, checks it against the checksums
# published with the release, and puts it in ~/.local/bin. It needs no sudo and
# doesn't touch saved profiles. Settings, all optional:
#
#   AGENTBOX_INSTALL_DIR   another folder, as a full path
#   AGENTBOX_VERSION       a certain version, such as 0.4.0
#   AGENTBOX_RELEASES_URL  a fork's releases, such as https://github.com/you/agentbox/releases
set -eu

fail() {
  printf '%s\n' "$@" >&2
  exit 1
}

fetch() {
  curl --proto "$protocols" --proto-redir "$protocols" -fsSL --retry 2 --connect-timeout 20 "$@"
}

# For a copy that a package manager owns, prints the command that removes it.
# npm and similar tools put a link on the PATH, so this follows links.
removal_command() {
  file=$1
  hops=0
  while [ "$hops" -lt 20 ]; do
    case "$file" in
      */.vite-plus/*) echo 'vp remove -g @amxv/agentbox' ;;
      */.volta/*) echo 'volta uninstall @amxv/agentbox' ;;
      */.bun/*) echo 'bun remove -g @amxv/agentbox' ;;
      */pnpm/*) echo 'pnpm remove -g @amxv/agentbox' ;;
      */node_modules/*) echo 'npm uninstall -g @amxv/agentbox' ;;
      *)
        [ -L "$file" ] || return 0
        next=$(readlink "$file")
        case "$next" in /*) file=$next ;; *) file=$(dirname "$file")/$next ;; esac
        hops=$((hops + 1))
        continue
        ;;
    esac
    return 0
  done
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{ print $1 }'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{ print $1 }'
  else
    fail 'The installer needs sha256sum or shasum to check the download. Nothing was changed.'
  fi
}

# The whole script is read before main runs, so a cut-off download does nothing.
main() {
  releases=${AGENTBOX_RELEASES_URL:-https://github.com/amxv/agentbox/releases}
  releases=${releases%/}
  case "$releases" in
    https://*) protocols='=https' ;;
    http://127.0.0.1:* | http://localhost:*) protocols='=http,https' ;;
    *) fail 'AGENTBOX_RELEASES_URL must start with https://' ;;
  esac

  case "$(uname -s)" in
    Darwin) system=darwin ;;
    Linux) system=linux ;;
    *) fail 'This installer is for macOS and Linux. On Windows, run this in PowerShell:' '  irm https://agentbox.ashray.xyz/install.ps1 | iex' ;;
  esac
  case "$(uname -m)" in
    arm64 | aarch64) processor=arm64 ;;
    x86_64 | amd64) processor=amd64 ;;
    *) fail "There is no agentbox for this processor: $(uname -m)" ;;
  esac
  if [ "$system" = darwin ]; then
    # uname says x86_64 in a Rosetta terminal, so ask for the chip itself.
    [ "$(PATH="$PATH:/usr/sbin" sysctl -n hw.optional.arm64 2>/dev/null)" = 1 ] || fail 'agentbox needs a Mac with Apple silicon.'
    processor=arm64
  fi
  for tool in curl awk mktemp; do
    command -v "$tool" >/dev/null 2>&1 || fail "The installer needs $tool."
  done

  folder=${AGENTBOX_INSTALL_DIR:-"$HOME/.local/bin"}
  case "$folder" in /*) ;; *) fail 'AGENTBOX_INSTALL_DIR must be a full path.' ;; esac
  folder=${folder%/}
  target=$folder/agentbox

  # A link there is replaced, and what it points to is never written to. But a
  # package manager deletes what it finds at its own link, so that copy goes first.
  linked=
  if [ -L "$target" ]; then
    linked=$(readlink "$target")
    removal=$(removal_command "$target")
    if [ -n "$removal" ] && [ -e "$target" ]; then
      fail "$target belongs to the npm version of agentbox. Nothing was changed." \
        'Remove that one, then run the installer again. Your saved profiles stay.' "  $removal"
    fi
  elif [ -d "$target" ]; then
    fail "$target is a folder. Nothing was changed."
  elif [ -e "$target" ] && ! LC_ALL=C grep -q 'agentbox/internal/agentbox' "$target"; then
    fail "$target is a different program. Nothing was changed." \
      'Move it away, or set AGENTBOX_INSTALL_DIR to another folder.'
  fi

  version=${AGENTBOX_VERSION:-}
  if [ -z "$version" ]; then
    latest=$(fetch --head -o /dev/null -w '%{url_effective}' "$releases/latest") || fail "Could not reach $releases"
    version=${latest##*/tag/agentbox-cli-v}
  fi
  printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || fail "Found no agentbox release at $releases"

  mkdir -p "$folder" 2>/dev/null || fail "Could not create $folder"
  # In the same folder, so that the last step replaces the command at once.
  stage=$(mktemp -d "$folder/.agentbox-install.XXXXXX" 2>/dev/null) || fail "You can't write to $folder"
  trap 'rm -rf "$stage"' EXIT
  trap 'exit 130' INT
  trap 'exit 143' HUP TERM

  asset=agentbox_${system}_${processor}
  download=$releases/download/agentbox-cli-v$version
  printf 'Downloading agentbox %s...\n' "$version"
  fetch -o "$stage/SHA256SUMS" "$download/SHA256SUMS" ||
    fail "Release $version has no checksums to check the download against. Nothing was changed."
  expected=$(awk -v name="$asset" '$2 == name || $2 == "*" name { found++; sum = $1 } END { if (found == 1) print sum }' "$stage/SHA256SUMS")
  printf '%s\n' "$expected" | grep -Eq '^[0-9a-f]{64}$' ||
    fail "Release $version has no checksum for $asset. Nothing was changed."
  fetch -o "$stage/agentbox" "$download/$asset" || fail "Could not download $asset. Nothing was changed."
  [ "$(sha256 "$stage/agentbox")" = "$expected" ] ||
    fail "$asset does not match the checksum of release $version. Nothing was changed."
  chmod 755 "$stage/agentbox"
  [ "$("$stage/agentbox" --version)" = "$version" ] ||
    fail "agentbox $version does not run on this computer. Nothing was changed."
  mv -f "$stage/agentbox" "$target"

  printf 'Installed agentbox %s at %s\n' "$version" "$target"
  if [ -n "$linked" ]; then
    printf 'It replaced a link to %s, which was left as it is.\n' "$linked"
  fi
  check_path
}

# Says what to do when typing "agentbox" would not start the copy just installed.
check_path() {
  on_path=
  rest=${PATH:-}:
  while [ -n "$rest" ]; do
    entry=${rest%%:*}
    rest=${rest#*:}
    entry=${entry%/}
    if [ "$entry" = "$folder" ]; then
      on_path=1
    elif [ -n "$entry" ] && [ -f "$entry/agentbox" ] && [ -x "$entry/agentbox" ]; then
      if [ -n "$on_path" ]; then
        printf '\nThere is another copy at %s. It no longer runs when you type agentbox.\n' "$entry/agentbox"
      else
        printf '\nThere is another copy at %s, and it comes first when you type agentbox.\n' "$entry/agentbox"
      fi
      removal=$(removal_command "$entry/agentbox")
      if [ -n "$removal" ]; then
        printf 'It is the npm version. Remove it with:\n  %s\n' "$removal"
      fi
    fi
  done
  [ -z "$on_path" ] || return 0
  printf '\n%s is not on your PATH. Add it, then open a new terminal:\n' "$folder"
  case "${SHELL:-}" in
    */zsh) printf "  echo 'export PATH=\"%s:\$PATH\"' >> ~/.zshrc\n" "$folder" ;;
    */fish) printf '  fish_add_path "%s"\n' "$folder" ;;
    */bash)
      profile=.bashrc
      if [ "$system" = darwin ]; then profile=.bash_profile; fi
      printf "  echo 'export PATH=\"%s:\$PATH\"' >> ~/%s\n" "$folder" "$profile"
      ;;
    *) printf "  export PATH=\"%s:\$PATH\"\n" "$folder" ;;
  esac
}

main
