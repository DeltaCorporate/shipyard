#!/usr/bin/env bash
# Run scripts/install.sh against a fake release made of a binary of this repository.
#
#   test.sh <shipyard binary>            only the CLI
#   test.sh <shipyard binary> with-k3s   then k3s and cert-manager, for real (Linux)
#
# It installs into /usr/local/bin, and changes ~/.kube: only for a throwaway machine, such as
# a CI runner or a container.
set -euo pipefail

[ "${CI:-}" = true ] || { echo "This installs software on the machine. Set CI=true on a throwaway one." >&2; exit 1; }

binary="$1"
script="$(cd "$(dirname "$0")/../.." && pwd)/scripts/install.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
installed=/usr/local/bin/shipyard

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$(uname -m)" in x86_64) arch=amd64 ;; *) arch=arm64 ;; esac
asset="shipyard-$os-$arch"

sums() { if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi; }
release() { # a directory with a good release
  mkdir "$work/$1"
  cp "$binary" "$work/$1/$asset"
  (cd "$work/$1" && sums "$asset" >checksums.txt)
}
# As users do: the script comes from a pipe
install_from() { SHIPYARD_RELEASE_URL="file://$work/$1" bash <"$script" >"$work/log" 2>&1; }

die() { echo "FAIL: $1" >&2; cat "$work/log" >&2; exit 1; }
refused() { # <release> <message>
  if INSTALL_K3S=false install_from "$1"; then die "$1: installed"; fi
  grep -q "$2" "$work/log" || die "$1: another reason"
  [ "$(cat "$installed" 2>/dev/null || true)" = "previous" ] || die "$1: the previous version is gone"
  echo "ok: $1 is refused"
}

sudo mkdir -p /usr/local/bin
echo previous | sudo tee "$installed" >/dev/null

release damaged-binary
echo x >>"$work/damaged-binary/$asset"
refused damaged-binary "checksum of $asset is wrong"

release no-checksum
echo "0000  shipyard-other" >"$work/no-checksum/checksums.txt"
refused no-checksum "no checksum for $asset"

release no-binary
rm "$work/no-binary/$asset"
refused no-binary "Failed to download"

head -c "$(($(wc -c <"$script") - 10))" "$script" >"$work/half.sh"
SHIPYARD_RELEASE_URL="file://$work/no-binary" bash <"$work/half.sh" >"$work/log" 2>&1 || true
if grep -q Installing "$work/log"; then die "half of the script did something"; fi
echo "ok: half of the script does nothing"

release good
INSTALL_K3S=false install_from good || die "the installation failed"
cmp -s "$binary" "$installed" || die "another binary is installed"
"$installed" --version >/dev/null
if [ -e "$HOME/.kube/config" ]; then die "a kubeconfig appeared"; fi
echo "ok: CLI only"

[ "${2:-}" = with-k3s ] || exit 0

SSL_EMAIL="" INSTALL_K3S=true install_from good || die "the installation with k3s failed"
[ "$(sudo stat -c %a /etc/rancher/k3s/k3s.yaml)" = 600 ] || die "everybody can read the kubeconfig of k3s"
[ "$(stat -c '%a %U' "$HOME/.kube/config")" = "600 $(id -un)" ] || die "wrong rights on ~/.kube/config"
export KUBECONFIG="$HOME/.kube/config"
# Its account at Let's Encrypt is not checked: they limit the accounts of an address
kubectl get clusterissuer letsencrypt-prod >/dev/null || die "no ClusterIssuer"
"$installed" status >"$work/log" 2>&1 || die "shipyard status failed"
echo "ok: with k3s and certificates"

# An installation that stopped halfway continues
unfinished=/etc/rancher/k3s/shipyard-setup-unfinished
[ "$(cat "$unfinished")" = no ] || die "the setup is not finished"
echo yes | sudo tee "$unfinished" >/dev/null
echo damaged >"$HOME/.kube/config"
INSTALL_K3S=true install_from good || die "the second installation failed"
if grep -q damaged "$HOME/.kube/config" || [ "$(cat "$unfinished")" != no ]; then die "the setup did not continue"; fi
echo "ok: an unfinished setup continues"
