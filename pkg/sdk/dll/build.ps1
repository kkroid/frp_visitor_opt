#!/usr/bin/env pwsh
# Build script for FRP Client DLL
# 
# Usage: .\build.ps1 [-Platform <amd64|386|arm64>]

param(
    [ValidateSet("amd64", "386", "arm64")]
    [string]$Platform = "amd64"
)

$ErrorActionPreference = "Stop"

Write-Host "=== Building FRP Client DLL ===" -ForegroundColor Cyan
Write-Host ""

# Check Go installation
Write-Host "Checking Go installation..." -ForegroundColor Yellow
try {
    $goVersion = go version
    Write-Host "  ✓ $goVersion" -ForegroundColor Green
} catch {
    Write-Host "  ✗ Go is not installed" -ForegroundColor Red
    exit 1
}

# Check GCC installation
Write-Host "Checking GCC installation..." -ForegroundColor Yellow
$gccFound = $false

try {
    $null = gcc --version 2>$null
    if ($LASTEXITCODE -eq 0) {
        $gccFound = $true
        Write-Host "  ✓ GCC found in PATH" -ForegroundColor Green
    }
} catch {}

if (-not $gccFound) {
    # Try to find MSYS2
    $msys2Paths = @(
        "C:\msys64\mingw64\bin",
        "C:\msys32\mingw32\bin",
        "$env:USERPROFILE\msys64\mingw64\bin"
    )
    
    foreach ($path in $msys2Paths) {
        if (Test-Path "$path\gcc.exe") {
            Write-Host "  ✓ GCC found in MSYS2: $path" -ForegroundColor Green
            $env:PATH = "$path;" + $env:PATH
            $gccFound = $true
            break
        }
    }
}

if (-not $gccFound) {
    Write-Host "  ✗ GCC not found" -ForegroundColor Red
    Write-Host ""
    Write-Host "Please install MinGW-w64 GCC:" -ForegroundColor Yellow
    Write-Host "  - WinLibs: https://winlibs.com/" -ForegroundColor Cyan
    Write-Host "  - MSYS2: https://www.msys2.org/" -ForegroundColor Cyan
    exit 1
}

# Set build environment
Write-Host ""
Write-Host "Configuring build environment..." -ForegroundColor Yellow
$env:CGO_ENABLED = "1"
$env:GOOS = "windows"
$env:GOARCH = $Platform

$outputName = "frpc_$Platform.dll"
if ($Platform -eq "amd64") {
    $outputName = "frpc.dll"
}

Write-Host "  Platform: $Platform" -ForegroundColor Gray
Write-Host "  Output: $outputName" -ForegroundColor Gray

# Build
Write-Host ""
Write-Host "Building DLL..." -ForegroundColor Yellow

# Production build flags:
# -s -w: Strip debug information to reduce size
# -trimpath: Remove file system paths for reproducible builds
# -buildmode=c-shared: Build as C shared library (DLL)
$ldflags = "-s -w"

# Build in current directory (pkg/sdk/dll)
$buildCmd = "go build -buildmode=c-shared -ldflags=`"$ldflags`" -trimpath -o `"$outputName`" ."

try {
    Invoke-Expression $buildCmd
    if ($LASTEXITCODE -ne 0) {
        throw "Build failed with exit code $LASTEXITCODE"
    }
} catch {
    Write-Host ""
    Write-Host "✗ Build failed: $_" -ForegroundColor Red
    exit 1
}

Write-Host ""
Write-Host "=== Build Successful! ===" -ForegroundColor Green
Write-Host ""
Write-Host "Output files:" -ForegroundColor Cyan

$dllFile = Get-Item $outputName
$hFile = Get-Item ($outputName -replace '\.dll$', '.h')

Write-Host ("  {0,-20} {1,10:N0} bytes" -f $dllFile.Name, $dllFile.Length) -ForegroundColor White
Write-Host ("  {0,-20} {1,10:N0} bytes" -f $hFile.Name, $hFile.Length) -ForegroundColor White

Write-Host ""
Write-Host "Test the DLL:" -ForegroundColor Yellow
Write-Host "  See examples in pkg/sdk/dll/examples/" -ForegroundColor Gray
