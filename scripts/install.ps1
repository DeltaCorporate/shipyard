# Shipyard CLI Installer for Windows with k3s
# ASCII only: Windows PowerShell 5.1 misreads anything else in this file.
# Usage: Invoke-WebRequest -Uri "https://github.com/DeltaCorporate/shipyard/releases/latest/download/install.ps1" -OutFile "install.ps1"; .\install.ps1

$ErrorActionPreference = "Stop"

$REPO = "DeltaCorporate/shipyard"
$RELEASE_URL = if ($env:SHIPYARD_RELEASE_URL) { $env:SHIPYARD_RELEASE_URL } else { "https://github.com/$REPO/releases/latest/download" }
$INSTALL_DIR = "$env:USERPROFILE\bin"
$BINARY_NAME = "shipyard.exe"
$INSTALL_K3S = if ($env:INSTALL_K3S) { $env:INSTALL_K3S } else { "true" }

Write-Host "Installing Shipyard CLI with k3s..." -ForegroundColor Blue

# Detect architecture
if (![Environment]::Is64BitOperatingSystem) {
    Write-Host "Shipyard needs a 64-bit Windows" -ForegroundColor Red
    exit 1
}
$ARCH = "amd64"
if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { $ARCH = "arm64" }

$ASSET = "shipyard-windows-$ARCH.exe"
$BINARY_URL = "$RELEASE_URL/$ASSET"

Write-Host "Detected platform: windows-$ARCH" -ForegroundColor Yellow
Write-Host "Downloading from: $BINARY_URL" -ForegroundColor Yellow

# Create install directory
if (!(Test-Path $INSTALL_DIR)) {
    New-Item -ItemType Directory -Path $INSTALL_DIR -Force | Out-Null
}

$BINARY_PATH = Join-Path $INSTALL_DIR $BINARY_NAME
$TEMP_BINARY = Join-Path $INSTALL_DIR "shipyard-download.exe"
$TEMP_CHECKSUMS = Join-Path $INSTALL_DIR "shipyard-checksums.txt"

try {
    # Download the binary, and check it before it replaces the current one
    Invoke-WebRequest -Uri $BINARY_URL -OutFile $TEMP_BINARY -UseBasicParsing
    Invoke-WebRequest -Uri "$RELEASE_URL/checksums.txt" -OutFile $TEMP_CHECKSUMS -UseBasicParsing
    $expected = Get-Content $TEMP_CHECKSUMS | ForEach-Object {
        $fields = $_ -split '\s+'
        if ($fields.Count -ge 2 -and $fields[1].TrimStart('*') -eq $ASSET) { $fields[0] }
    }
    if (!$expected) {
        throw "the release has no checksum for $ASSET, nothing was installed"
    }
    if ((Get-FileHash -Algorithm SHA256 $TEMP_BINARY).Hash -ne $expected) {
        throw "the checksum of $ASSET is wrong: the download is damaged, nothing was installed"
    }
    Move-Item -Force $TEMP_BINARY $BINARY_PATH
    
    Write-Host "Shipyard CLI installed successfully!" -ForegroundColor Green
    
    # Install k3s if requested
    if ($INSTALL_K3S -eq "true") {
        Write-Host "Installing k3s on Windows..." -ForegroundColor Blue
        
        # Check if Docker Desktop is running
        $dockerRunning = $false
        try {
            docker info | Out-Null
            $dockerRunning = $LASTEXITCODE -eq 0
        } catch {
            $dockerRunning = $false
        }
        
        if ($dockerRunning) {
            # Check if k3d is already installed
            $k3dInstalled = $false
            try {
                k3d version | Out-Null
                $k3dInstalled = $true
                Write-Host "k3d is already installed" -ForegroundColor Yellow
            } catch {
                Write-Host "Installing k3d (k3s in Docker)..." -ForegroundColor Yellow
                
                # Download and install k3d
                $k3dUrl = "https://github.com/k3d-io/k3d/releases/latest/download/k3d-windows-amd64.exe"
                $k3dPath = Join-Path $INSTALL_DIR "k3d.exe"
                Invoke-WebRequest -Uri $k3dUrl -OutFile $k3dPath
                
                Write-Host "k3d installed successfully!" -ForegroundColor Green
                $k3dInstalled = $true
            }
            
            if ($k3dInstalled) {
                # Create k3s cluster
                Write-Host "Creating k3s cluster 'shipyard'..." -ForegroundColor Yellow
                & k3d cluster create shipyard --port "8080:80@loadbalancer" --port "8443:443@loadbalancer"
                if ($LASTEXITCODE -eq 0) {
                    Write-Host "k3d cluster 'shipyard' created successfully!" -ForegroundColor Green
                    Write-Host "Access your cluster with: kubectl cluster-info" -ForegroundColor Blue
                } else {
                    Write-Host "k3s cluster may already exist or Docker needs restart" -ForegroundColor Yellow
                }
            }
        } else {
            Write-Host "Docker Desktop is required for k3s on Windows." -ForegroundColor Red
            Write-Host "Please install Docker Desktop: https://docs.docker.com/desktop/windows/install/" -ForegroundColor Yellow
            Write-Host "After installing Docker, rerun this script to install k3s" -ForegroundColor Yellow
        }
    } else {
        Write-Host "Skipping k3s installation (set `$env:INSTALL_K3S=`"false`" to disable)" -ForegroundColor Yellow
    }
    
    Write-Host "Get started with: shipyard --help" -ForegroundColor Blue
    Write-Host "Documentation: https://deltacorporate.github.io/shipyard/" -ForegroundColor Blue
    
    # Add to PATH if not already there
    $currentPath = [Environment]::GetEnvironmentVariable("PATH", "User")
    if ($currentPath -notlike "*$INSTALL_DIR*") {
        [Environment]::SetEnvironmentVariable("PATH", "$currentPath;$INSTALL_DIR", "User")
        Write-Host "Added $INSTALL_DIR to your PATH. Please restart your terminal." -ForegroundColor Yellow
    }
    
    # Verify installation
    & $BINARY_PATH --version
    Write-Host "Installation verified!" -ForegroundColor Green
    
} catch {
    Write-Host "Failed to install Shipyard CLI: $_" -ForegroundColor Red
    exit 1
} finally {
    Remove-Item -Force -ErrorAction SilentlyContinue $TEMP_BINARY, $TEMP_CHECKSUMS
}
