#!/bin/bash
set -e

# Shipyard CLI Installer with k3s
# Usage: curl -sSL https://github.com/DeltaCorporate/shipyard/releases/latest/download/install.sh | bash
# Without k3s: curl -sSL <same address> | INSTALL_K3S=false bash

REPO="DeltaCorporate/shipyard"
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

echo -e "${BLUE}🚀 Installing Shipyard CLI...${NC}"

# Detect OS and architecture
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)

case $ARCH in
  x86_64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  armv7l) ARCH="arm" ;;
  *) echo -e "${RED}❌ Unsupported architecture: $ARCH${NC}"; exit 1 ;;
esac

case $OS in
  linux) PLATFORM="linux" ;;
  darwin) PLATFORM="darwin" ;;
  *) echo -e "${RED}❌ Unsupported OS: $OS${NC}"; exit 1 ;;
esac

BINARY_URL="https://github.com/${REPO}/releases/latest/download/shipyard-${PLATFORM}-${ARCH}"

echo -e "${YELLOW}📋 Detected platform: ${PLATFORM}-${ARCH}${NC}"
echo -e "${YELLOW}📦 Downloading from: ${BINARY_URL}${NC}"

# Create temp directory
TMP_DIR=$(mktemp -d)
trap 'rm -rf $TMP_DIR' EXIT

# Download binary
if command -v curl >/dev/null 2>&1; then
  curl -fsSL -o "$TMP_DIR/$BINARY_NAME" "$BINARY_URL"
elif command -v wget >/dev/null 2>&1; then
  wget -qO "$TMP_DIR/$BINARY_NAME" "$BINARY_URL"
else
  echo -e "${RED}❌ Neither curl nor wget found. Please install one of them.${NC}"
  exit 1
fi

# Check if download was successful
if [ ! -f "$TMP_DIR/$BINARY_NAME" ]; then
  echo -e "${RED}❌ Failed to download Shipyard CLI${NC}"
  exit 1
fi

# Make binary executable
chmod +x "$TMP_DIR/$BINARY_NAME"

# Install binary
if [ -w "$INSTALL_DIR" ]; then
  mv "$TMP_DIR/$BINARY_NAME" "$INSTALL_DIR/$BINARY_NAME"
else
  echo -e "${YELLOW}🔑 Installing to $INSTALL_DIR (requires sudo)${NC}"
  sudo mv "$TMP_DIR/$BINARY_NAME" "$INSTALL_DIR/$BINARY_NAME"
fi

echo -e "${GREEN}✅ Shipyard CLI installed successfully!${NC}"

# Install k3s if requested
if [ "$INSTALL_K3S" = "true" ]; then
  echo -e "${BLUE}🐳 Installing k3s...${NC}"
  
  # Check if k3s is already installed
  if command -v k3s >/dev/null 2>&1; then
    echo -e "${YELLOW}⚠️  k3s is already installed: $(k3s --version | head -1)${NC}"
  else
    # Install k3s
    if [ "$OS" = "linux" ]; then
      echo -e "${YELLOW}📦 Downloading k3s installer...${NC}"
      curl -sfL https://get.k3s.io | sh -
      
      # Wait for k3s to be ready
      echo -e "${YELLOW}⏳ Waiting for k3s to be ready...${NC}"
      sudo k3s kubectl wait --for=condition=ready node --all --timeout=60s 2>/dev/null || true
      
      # Set up kubeconfig for current user
      mkdir -p ~/.kube
      if [ -s ~/.kube/config ]; then
        BACKUP=~/.kube/config.before-k3s-$(date +%Y%m%d%H%M%S)
        cp -p ~/.kube/config "$BACKUP"
        echo -e "${YELLOW}📝 Kept your previous kubeconfig in $BACKUP${NC}"
      fi
      sudo cp /etc/rancher/k3s/k3s.yaml ~/.kube/config
      sudo chown $(id -u):$(id -g) ~/.kube/config
      
      # Also fix permissions on the original file
      sudo chmod 644 /etc/rancher/k3s/k3s.yaml
      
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
      
      # Wait a bit more for webhook to be fully available
      echo -e "${YELLOW}⏳ Waiting for cert-manager webhook to be available...${NC}"
      sleep 30
      
      # Create Let's Encrypt ClusterIssuer
      echo -e "${BLUE}📄 Creating Let's Encrypt ClusterIssuer...${NC}"
      echo -e "${YELLOW}📧 Please provide an email for Let's Encrypt certificates:${NC}"
      
      # Force stdin from terminal even when piped (curl | bash)
      if [ -t 0 ]; then
        # Normal interactive mode
        read -p "Email: " SSL_EMAIL
      else
        # Piped mode - try to read from terminal directly
        if [ -c /dev/tty ]; then
          echo -e "${YELLOW}📧 Enter your email for Let's Encrypt certificates:${NC}"
          read -p "Email: " SSL_EMAIL < /dev/tty
        else
          echo -e "${RED}❌ Cannot access terminal for input${NC}"
          echo -e "${YELLOW}📝 Please run the following command to configure Let's Encrypt:${NC}"
          echo ""
          echo "kubectl apply -f - <<EOF"
          echo "apiVersion: cert-manager.io/v1"
          echo "kind: ClusterIssuer"
          echo "metadata:"
          echo "  name: letsencrypt-prod"
          echo "spec:"
          echo "  acme:"
          echo "    server: https://acme-v02.api.letsencrypt.org/directory"
          echo "    email: YOUR_EMAIL@example.com  # Replace with your email"
          echo "    privateKeySecretRef:"
          echo "      name: letsencrypt-prod"
          echo "    solvers:"
          echo "    - http01:"
          echo "        ingress:"
          echo "          class: traefik"
          echo "EOF"
          SSL_EMAIL="REPLACE_WITH_YOUR_EMAIL"
          echo -e "${YELLOW}⚠️  Creating ClusterIssuer with placeholder email - manual configuration required${NC}"
        fi
      fi
      cat <<ISSUER_EOF | kubectl apply -f -
apiVersion: cert-manager.io/v1
kind: ClusterIssuer
metadata:
  name: letsencrypt-prod
spec:
  acme:
    server: https://acme-v02.api.letsencrypt.org/directory
    email: ${SSL_EMAIL}
    privateKeySecretRef:
      name: letsencrypt-prod
    solvers:
    - http01:
        ingress:
          class: traefik
ISSUER_EOF
      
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

# Shell-specific restart instructions
SHELL_NAME=$(basename "$SHELL")
echo ""
echo -e "${BLUE}📝 To use kubectl immediately in this session:${NC}"
echo -e "${YELLOW}   export KUBECONFIG=~/.kube/config${NC}"
echo ""
echo -e "${BLUE}📝 Or restart your terminal to load the new environment variables.${NC}"
echo -e "${BLUE}🔄 Your shell config has been updated for future sessions (${SHELL_NAME}).${NC}"
