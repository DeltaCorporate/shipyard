#!/bin/bash
set -e

# Shipyard CLI Installer with k3s
# Usage: curl -sSL https://github.com/DeltaCorporate/shipyard/releases/latest/download/install.sh | bash
# Options, to put before bash: curl -sSL <same address> | INSTALL_K3S=false bash
#   INSTALL_K3S=false             only install the CLI
#   SSL_EMAIL=me@example.com      email for Let's Encrypt, instead of the question
#   SHIPYARD_RELEASE_URL=<url>    another place to download the release from

REPO="DeltaCorporate/shipyard"
RELEASE_URL="${SHIPYARD_RELEASE_URL:-https://github.com/${REPO}/releases/latest/download}"
INSTALL_DIR="/usr/local/bin"
BINARY_NAME="shipyard"
# Someone who already has a cluster gets k3s only by asking for it
if [ -z "$INSTALL_K3S" ] && [ -s "$HOME/.kube/config" ]; then
  INSTALL_K3S=false
  CLUSTER_FOUND=true
fi
INSTALL_K3S=${INSTALL_K3S:-true}

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

fail() {
  echo -e "${RED}❌ $1${NC}" >&2
  exit 1
}

# fetch <url> <file>
fetch() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL -o "$2" "$1"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$2" "$1"
  else
    fail "Neither curl nor wget found. Please install one of them."
  fi || fail "Failed to download $1"
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1"
  else
    shasum -a 256 "$1"
  fi | cut -d ' ' -f 1
}

# Everything is in a function: bash runs nothing if the download of this script stops halfway
main() {
echo -e "${BLUE}🚀 Installing Shipyard CLI...${NC}"

# Detect OS and architecture
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)

case $ARCH in
  x86_64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo -e "${RED}❌ Unsupported architecture: $ARCH${NC}"; exit 1 ;;
esac

case $OS in
  linux) PLATFORM="linux" ;;
  darwin) PLATFORM="darwin" ;;
  *) echo -e "${RED}❌ Unsupported OS: $OS${NC}"; exit 1 ;;
esac

ASSET="shipyard-${PLATFORM}-${ARCH}"

echo -e "${YELLOW}📋 Detected platform: ${PLATFORM}-${ARCH}${NC}"
echo -e "${YELLOW}📦 Downloading from: ${RELEASE_URL}/${ASSET}${NC}"

TMP_DIR=$(mktemp -d)
trap 'rm -rf "$TMP_DIR"' EXIT

fetch "$RELEASE_URL/$ASSET" "$TMP_DIR/$BINARY_NAME"
fetch "$RELEASE_URL/checksums.txt" "$TMP_DIR/checksums.txt"
EXPECTED=$(awk -v asset="$ASSET" '$2 == asset || $2 == "*" asset { print $1 }' "$TMP_DIR/checksums.txt")
[ -n "$EXPECTED" ] || fail "The release has no checksum for $ASSET, nothing was installed"
[ "$(sha256 "$TMP_DIR/$BINARY_NAME")" = "$EXPECTED" ] ||
  fail "The checksum of $ASSET is wrong: the download is damaged, nothing was installed"

as_root() { if [ "$(id -u)" = 0 ]; then "$@"; else sudo "$@"; fi; }

SUDO=""
if [ ! -w "$INSTALL_DIR" ] && [ "$(id -u)" != 0 ]; then
  echo -e "${YELLOW}🔑 Installing to $INSTALL_DIR (requires sudo)${NC}"
  SUDO=sudo
fi
$SUDO mkdir -p "$INSTALL_DIR"
$SUDO install -m 755 "$TMP_DIR/$BINARY_NAME" "$INSTALL_DIR/$BINARY_NAME"

echo -e "${GREEN}✅ Shipyard CLI installed successfully!${NC}"

# Install k3s if requested
if [ "$INSTALL_K3S" = "true" ]; then
  echo -e "${BLUE}🐳 Installing k3s...${NC}"
  
  # This file holds "yes" while the setup of k3s is not finished: running the script again continues it
  UNFINISHED=/etc/rancher/k3s/shipyard-setup-unfinished

  # Check if k3s is already installed
  if command -v k3s >/dev/null 2>&1 && [ "$(cat "$UNFINISHED" 2>/dev/null)" != yes ]; then
    echo -e "${YELLOW}⚠️  k3s is already installed: $(k3s --version | head -1)${NC}"
  else
    # Install k3s
    if [ "$OS" = "linux" ]; then
      echo -e "${YELLOW}📦 Downloading k3s installer...${NC}"
      fetch https://get.k3s.io "$TMP_DIR/k3s.sh"
      as_root mkdir -p "$(dirname "$UNFINISHED")"
      echo yes | as_root tee "$UNFINISHED" >/dev/null
      sh "$TMP_DIR/k3s.sh"
      
      # Wait for k3s to be ready
      echo -e "${YELLOW}⏳ Waiting for k3s to be ready...${NC}"
      as_root k3s kubectl wait --for=condition=ready node --all --timeout=60s 2>/dev/null || true
      
      # Set up kubeconfig for current user
      mkdir -p ~/.kube
      if [ -s ~/.kube/config ]; then
        BACKUP=~/.kube/config.before-k3s-$(date +%Y%m%d%H%M%S)
        cp -p ~/.kube/config "$BACKUP"
        echo -e "${YELLOW}📝 Kept your previous kubeconfig in $BACKUP${NC}"
      fi
      # A copy that only this user can read: it gives every right on the cluster. The original
      # stays readable by root only.
      touch ~/.kube/config
      chmod 600 ~/.kube/config
      # shellcheck disable=SC2024 # the copy belongs to this user
      as_root cat /etc/rancher/k3s/k3s.yaml > ~/.kube/config
      
      # Set KUBECONFIG environment variable permanently
      export KUBECONFIG=~/.kube/config
      
      # Detect shell and add to appropriate config file
      SHELL_NAME=$(basename "$SHELL")
      case "$SHELL_NAME" in
        bash)
          echo 'export KUBECONFIG=~/.kube/config' >> ~/.bashrc
          echo -e "${YELLOW}📝 Added KUBECONFIG to ~/.bashrc${NC}"
          ;;
        zsh)
          echo 'export KUBECONFIG=~/.kube/config' >> ~/.zshrc
          echo -e "${YELLOW}📝 Added KUBECONFIG to ~/.zshrc${NC}"
          ;;
        fish)
          mkdir -p ~/.config/fish
          echo 'set -gx KUBECONFIG ~/.kube/config' >> ~/.config/fish/config.fish
          echo -e "${YELLOW}📝 Added KUBECONFIG to ~/.config/fish/config.fish${NC}"
          ;;
        *)
          echo 'export KUBECONFIG=~/.kube/config' >> ~/.profile
          echo -e "${YELLOW}📝 Added KUBECONFIG to ~/.profile (generic shell: $SHELL_NAME)${NC}"
          ;;
      esac
      KUBECONFIG_ADDED=true
      
      # For current session, use the copied config
      export KUBECONFIG=~/.kube/config
      
      echo -e "${GREEN}✅ k3s installed and configured successfully!${NC}"
      echo -e "${BLUE}📋 k3s cluster info: $(k3s kubectl cluster-info | head -1)${NC}"
      
      # Install cert-manager for SSL certificates
      echo -e "${BLUE}🔐 Installing cert-manager for SSL certificates...${NC}"
      kubectl apply -f https://github.com/cert-manager/cert-manager/releases/download/v1.13.0/cert-manager.yaml
      
      # Wait for cert-manager to be ready
      echo -e "${YELLOW}⏳ Waiting for cert-manager to be ready...${NC}"
      kubectl wait --for=condition=ready pod -l app=cert-manager -n cert-manager --timeout=300s 2>/dev/null || true
      kubectl wait --for=condition=ready pod -l app=cainjector -n cert-manager --timeout=300s 2>/dev/null || true
      kubectl wait --for=condition=ready pod -l app=webhook -n cert-manager --timeout=300s 2>/dev/null || true
      
      # Let's Encrypt accepts accounts without an email
      if [ -z "$SSL_EMAIL" ] && { : < /dev/tty; } 2>/dev/null; then
        echo -e "${YELLOW}📧 Email for your Let's Encrypt account (optional, Enter to skip):${NC}"
        read -r -p "Email: " SSL_EMAIL < /dev/tty || true
      fi
      
      echo -e "${BLUE}📄 Creating Let's Encrypt ClusterIssuer...${NC}"
      cat > "$TMP_DIR/issuer.yaml" <<ISSUER_EOF
apiVersion: cert-manager.io/v1
kind: ClusterIssuer
metadata:
  name: letsencrypt-prod
spec:
  acme:
    server: https://acme-v02.api.letsencrypt.org/directory
    email: "${SSL_EMAIL}"
    privateKeySecretRef:
      name: letsencrypt-prod
    solvers:
    - http01:
        ingress:
          class: traefik
ISSUER_EOF
      # The webhook of cert-manager can refuse it for a while after its pod is ready
      for attempt in $(seq 1 24); do
        kubectl apply -f "$TMP_DIR/issuer.yaml" 2>"$TMP_DIR/issuer.log" && break
        if [ "$attempt" = 24 ]; then
          cat "$TMP_DIR/issuer.log" >&2
          fail "cert-manager does not accept the ClusterIssuer: your apps will have no HTTPS certificate. Run this script again to retry"
        fi
        sleep 5
      done
      
      echo no | as_root tee "$UNFINISHED" >/dev/null
      echo -e "${GREEN}✅ SSL stack (cert-manager + ClusterIssuer) installed successfully!${NC}"
    elif [ "$OS" = "darwin" ]; then
      echo -e "${YELLOW}🍎 On macOS, k3s must run in Docker. Installing k3d instead...${NC}"
      
      # Install k3d (k3s in docker)
      if command -v docker >/dev/null 2>&1; then
        curl -s https://raw.githubusercontent.com/k3d-io/k3d/main/install.sh | bash
        
        # Create a k3s cluster
        k3d cluster create shipyard --port "8080:80@loadbalancer" --port "8443:443@loadbalancer"
        
        echo -e "${GREEN}✅ k3d cluster 'shipyard' created successfully!${NC}"
        echo -e "${BLUE}📋 Access your cluster with: kubectl cluster-info${NC}"
      else
        echo -e "${RED}❌ Docker is required for k3s on macOS. Please install Docker first.${NC}"
        echo -e "${YELLOW}📚 Install Docker: https://docs.docker.com/desktop/mac/install/${NC}"
      fi
    fi
  fi
elif [ "$CLUSTER_FOUND" = "true" ]; then
  echo -e "${YELLOW}⏭️  ~/.kube/config already has a cluster, so k3s is not installed. To install it anyway, set INSTALL_K3S=true${NC}"
else
  echo -e "${YELLOW}⏭️  Skipping k3s installation${NC}"
fi

echo -e "${BLUE}📖 Get started with: shipyard --help${NC}"
echo -e "${BLUE}📚 Documentation: https://deltacorporate.github.io/shipyard/${NC}"

# Verify installation
if command -v shipyard >/dev/null 2>&1; then
  echo -e "${GREEN}🎉 Installation verified: $(shipyard --version)${NC}"
else
  echo -e "${YELLOW}⚠️  Please add $INSTALL_DIR to your PATH or restart your terminal${NC}"
fi

if [ "$KUBECONFIG_ADDED" = "true" ]; then
  echo ""
  echo -e "${BLUE}📝 To use kubectl immediately in this session:${NC}"
  echo -e "${YELLOW}   export KUBECONFIG=~/.kube/config${NC}"
  echo ""
  echo -e "${BLUE}📝 Or restart your terminal: your shell config has been updated for future sessions (${SHELL_NAME}).${NC}"
fi
}

main
