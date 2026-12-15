$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Push-Location -LiteralPath $root
try {
    $bin = Join-Path $root 'bin'
    [void][IO.Directory]::CreateDirectory($bin)
    $exe = Join-Path $bin 'lazy-mcp.exe'
    go mod verify
    if ($LASTEXITCODE) { throw 'go mod verify failed' }
    go build -trimpath -buildvcs=false -ldflags '-s -w' -o $exe .
    if ($LASTEXITCODE) { throw 'go build failed' }
    $version = & $exe version
    if ($LASTEXITCODE -or $version -notmatch '^\d+\.\d+\.\d+$') { throw 'Invalid version' }
    $platform = go env GOOS GOARCH
    if ($platform[0] -ne 'windows') { throw 'This packaging script targets native Windows builds' }
    $file = 'lazy-mcp-' + $version + '-' + ($platform -join '-') + '.zip'
    $zip = Join-Path $bin $file
    $notices = [Text.StringBuilder]::new()
    $goroot = go env GOROOT
    [void]$notices.AppendLine("Go runtime")
    [void]$notices.AppendLine([IO.File]::ReadAllText((Join-Path $goroot 'LICENSE')))
    $modules = go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' .
    if ($LASTEXITCODE) { throw 'go list failed' }
    foreach ($line in ($modules | Sort-Object -Unique)) {
        if (!$line) { continue }
        $name, $ver, $dir = $line -split ' ', 3
        [void]$notices.AppendLine("$name $ver")
        [void]$notices.AppendLine([IO.File]::ReadAllText((Join-Path $dir 'LICENSE')))
    }
    $encoding = [Text.UTF8Encoding]::new($false)
    $licenses = Join-Path $bin 'THIRD-PARTY-NOTICES.txt'
    [IO.File]::WriteAllText($licenses, $notices.ToString(), $encoding)
    Add-Type -AssemblyName System.IO.Compression
    $archive = [IO.Compression.ZipArchive]::new([IO.File]::Create($zip), [IO.Compression.ZipArchiveMode]::Create)
    try {
        foreach ($src in @($exe, (Join-Path $PSScriptRoot 'setup.cmd'), (Join-Path $root 'README.md'), $licenses)) {
            $entry = $archive.CreateEntry([IO.Path]::GetFileName($src), [IO.Compression.CompressionLevel]::Optimal)
            $entry.LastWriteTime = [DateTimeOffset]::new(2026, 1, 1, 0, 0, 0, [TimeSpan]::Zero)
            $stream = $entry.Open()
            try {
                $content = [IO.File]::ReadAllBytes($src)
                if ($entry.Name -eq 'setup.cmd') {
                    $content = $encoding.GetBytes([IO.File]::ReadAllText($src).Replace([Environment]::NewLine, [string][char]10).Replace([string][char]10, [Environment]::NewLine))
                }
                $stream.Write($content, 0, $content.Length)
            } finally { $stream.Dispose() }
        }
    } finally { $archive.Dispose() }
    $hash = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLowerInvariant()
    [IO.File]::WriteAllText("$zip.sha256", "$hash  $file" + [char]10, $encoding)
    Write-Output "$hash  $zip"
} finally { Pop-Location }
