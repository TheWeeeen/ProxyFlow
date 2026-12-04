param(
    [string]$Go = 'go',
    [string]$Version = '0.1.0-dev',
    [string]$Output = 'dist',
    [string]$WebViewBootstrapper,
    [string]$WebModules = 'web/node_modules',
    [string[]]$Platform = @('windows/amd64','windows/arm64','linux/amd64','linux/arm64','darwin/amd64','darwin/arm64')
)
$ErrorActionPreference = 'Stop'
$project = Split-Path -Parent $PSScriptRoot
$oldOS = $env:GOOS
$oldArch = $env:GOARCH
$oldCGO = $env:CGO_ENABLED
Push-Location -LiteralPath $project
function Write-ThirdPartyLicenses([string]$destination, [string[]]$packages) {
    $modules = & $Go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}|{{.Dir}}{{end}}{{end}}' @packages
    if ($LASTEXITCODE -ne 0) { throw 'Could not list dependencies' }
    $files = foreach ($line in ($modules | Where-Object { $_ } | Sort-Object -Unique)) {
        $name, $directory = $line.Split('|', 2)
        foreach ($file in (Get-ChildItem -LiteralPath $directory -File | Where-Object Name -Match '^(LICENSE|LICENCE|COPYING|NOTICE)(\..+)?$')) {
            "===== $name / $($file.Name) ====="
            Get-Content -LiteralPath $file.FullName -Raw
        }
    }
    $goRoot = & $Go env GOROOT
    if ($LASTEXITCODE -ne 0) { throw 'Could not find Go toolchain license' }
    $content = @('Mihomo is installed separately and is not in this archive.', '===== Go standard library =====')
    $content += Get-Content -LiteralPath (Join-Path $goRoot LICENSE) -Raw
    $content += $files
    if ($packages -contains './cmd/proxyflow-desktop') {
        $content += 'Microsoft Edge WebView2 Evergreen Bootstrapper and Runtime terms: https://developer.microsoft.com/legal/microsoft-edge-webview2/'
        $content += 'Microsoft distribution documentation: https://learn.microsoft.com/microsoft-edge/webview2/concepts/distribution'
    }
    foreach ($module in @('react','react-dom','scheduler')) {
        $content += "===== $module ====="
        $content += Get-Content -LiteralPath (Join-Path $WebModules "$module/LICENSE") -Raw
    }
    $content | Set-Content -LiteralPath $destination -Encoding utf8
}
try {
    if ($Version -notmatch '^[0-9]+\.[0-9]+\.[0-9]+(?:[-.][A-Za-z0-9.-]+)?$') { throw 'Invalid version' }
    if (-not (Test-Path -LiteralPath 'web/dist/index.html')) { throw 'Run npm ci and npm run build in web first' }
    $outputPath = (New-Item -ItemType Directory -Path $Output -Force).FullName
    $checksums = foreach ($target in $Platform) {
        if ($target -notmatch '^(windows|linux|darwin)/(amd64|arm64)$') { throw "Unsupported platform $target" }
        $env:GOOS, $env:GOARCH = $target.Split('/')
        $env:CGO_ENABLED = '0'
        $package = "proxyflow-$Version-$env:GOOS-$env:GOARCH"
        $stage = (New-Item -ItemType Directory -Path (Join-Path $outputPath $package) -Force).FullName
        $desktop = $target -eq 'windows/amd64'
        $executable = if ($desktop) { 'proxyflow-cli.exe' } elseif ($env:GOOS -eq 'windows') { 'proxyflow.exe' } else { 'proxyflow' }
        $packageFiles = @($executable,'README.md','README.ru.md','ARCHITECTURE.md','CHANGELOG.md','LICENSE','SECURITY.md','THIRD_PARTY.md','THIRD_PARTY_LICENSES.txt')
        $goPackages = @('./cmd/proxyflow')
        if ($desktop) {
            $bootstrapHash = '32b9a5803be0d338b20f3faf9bd0932bead82320158c03d3807eddca081494b4'
            $bootstrapDestination = Join-Path $stage 'WebView2Setup.exe'
            if ($WebViewBootstrapper) {
                Copy-Item -LiteralPath $WebViewBootstrapper -Destination $bootstrapDestination -Force
            } else {
                Invoke-WebRequest -Uri 'https://msedge.sf.dl.delivery.mp.microsoft.com/filestreamingservice/files/9b528ab8-af1b-4197-aff0-5f4ef619d36e/MicrosoftEdgeWebview2Setup.exe' -OutFile $bootstrapDestination
            }
            if ((Get-FileHash -LiteralPath $bootstrapDestination -Algorithm SHA256).Hash -ne $bootstrapHash) { throw 'WebView2 setup digest mismatch' }
            & $Go build -trimpath -ldflags '-s -w -H windowsgui' -o (Join-Path $stage 'ProxyFlow.exe') ./cmd/proxyflow-desktop
            if ($LASTEXITCODE -ne 0) { throw 'Windows desktop build failed' }
            $packageFiles += @('ProxyFlow.exe','WebView2Setup.exe')
            $goPackages += './cmd/proxyflow-desktop'
        }
        & $Go build -trimpath -ldflags "-s -w -X main.version=$Version" -o (Join-Path $stage $executable) ./cmd/proxyflow
        if ($LASTEXITCODE -ne 0) { throw "Build failed on $target" }
        foreach ($file in @('README.md','README.ru.md','ARCHITECTURE.md','CHANGELOG.md','LICENSE','SECURITY.md','THIRD_PARTY.md')) { Copy-Item -LiteralPath $file -Destination $stage }
        Write-ThirdPartyLicenses (Join-Path $stage 'THIRD_PARTY_LICENSES.txt') $goPackages
        if ($env:GOOS -eq 'windows') {
            $archive = Join-Path $outputPath "$package.zip"
            $archiveEntries = @($packageFiles | ForEach-Object { Join-Path $stage $_ })
            Compress-Archive -LiteralPath $archiveEntries -DestinationPath $archive -Force
        } else {
            $archive = Join-Path $outputPath "$package.tar.gz"
            $archiveStream = [System.IO.File]::Create($archive)
            try {
                $gzip = [System.IO.Compression.GZipStream]::new($archiveStream, [System.IO.Compression.CompressionLevel]::Optimal, $true)
                try {
                    $writer = [System.Formats.Tar.TarWriter]::new($gzip, [System.Formats.Tar.TarEntryFormat]::Ustar, $true)
                    try {
                        foreach ($file in $packageFiles) {
                            $entry = [System.Formats.Tar.UstarTarEntry]::new([System.Formats.Tar.TarEntryType]::RegularFile, "$package/$file")
                            $entry.Mode = if ($file -eq $executable) { [System.IO.UnixFileMode]493 } else { [System.IO.UnixFileMode]420 }
                            $entry.DataStream = [System.IO.File]::OpenRead((Join-Path $stage $file))
                            try { $writer.WriteEntry($entry) } finally { $entry.DataStream.Dispose() }
                        }
                    } finally { $writer.Dispose() }
                } finally { $gzip.Dispose() }
            } finally { $archiveStream.Dispose() }
        }
        $digest = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()
        "$digest  $(Split-Path -Leaf $archive)"
    }
    $checksums | Set-Content -LiteralPath (Join-Path $outputPath SHA256SUMS) -Encoding ascii
    Get-Content -LiteralPath (Join-Path $outputPath SHA256SUMS)
} finally {
    $env:GOOS = $oldOS
    $env:GOARCH = $oldArch
    $env:CGO_ENABLED = $oldCGO
    Pop-Location
}
