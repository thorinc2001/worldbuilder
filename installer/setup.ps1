$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$work = $null
$code = 1

function Step($n, $text) { Write-Host ''; Write-Host "[$n of 4] $text" -ForegroundColor Green }

function Download($url, $file, $size) {
    $q = [Net.HttpWebRequest]::Create($url)
    $q.UserAgent = 'WorldBuilderSetup'
    $q.Timeout = 60000
    $q.ReadWriteTimeout = 60000
    if ($q.Proxy) { $q.Proxy.Credentials = [Net.CredentialCache]::DefaultCredentials }
    $r = $q.GetResponse()
    try {
        $in = $r.GetResponseStream()
        $out = [IO.File]::Create($file)
        try {
            $buf = New-Object byte[] 262144
            $done = 0L; $shown = -1
            while (($n = $in.Read($buf, 0, $buf.Length)) -gt 0) {
                $out.Write($buf, 0, $n)
                $done += $n
                $pct = [int][Math]::Floor(100 * $done / $size)
                if ($pct -ge $shown + 5) { $shown = $pct; Write-Host "`r      $pct%  " -NoNewline }
            }
            Write-Host "`r      Downloaded"
        } finally { $out.Close() }
    } finally { $r.Close() }
}

function GetText($url) {
    $w = New-Object Net.WebClient
    $w.Headers.Add('User-Agent', 'WorldBuilderSetup')
    if ($w.Proxy) { $w.Proxy.Credentials = [Net.CredentialCache]::DefaultCredentials }
    $w.DownloadString($url)
}

function Sha256($file) {
    $h = [Security.Cryptography.SHA256]::Create()
    $s = [IO.File]::OpenRead($file)
    try { ([BitConverter]::ToString($h.ComputeHash($s)) -replace '-', '').ToLowerInvariant() } finally { $s.Close() }
}

try {
    Write-Host ''
    Write-Host 'World Builder Setup' -ForegroundColor White
    Write-Host 'Builds World Builder on this PC and installs it for the current Windows user.'
    Write-Host 'It needs the internet and about 1 GB of free space while it works.'

    if (-not [Environment]::Is64BitOperatingSystem) { throw 'World Builder needs a 64-bit version of Windows 10 or 11.' }
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    Add-Type -AssemblyName System.IO.Compression.FileSystem

    $installed = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'Programs\World Builder\World Builder.exe'
    while (@(Get-Process -Name 'World Builder' -ErrorAction SilentlyContinue).Count -gt 0) {
        Write-Host ''
        Write-Host 'World Builder is running. Close it (it stops your servers safely), then press Enter.' -ForegroundColor Yellow
        [void](Read-Host)
    }

    $work = Join-Path ([IO.Path]::GetTempPath()) ('WorldBuilderSetup-' + [Guid]::NewGuid().ToString('N').Substring(0, 8))
    [void][IO.Directory]::CreateDirectory($work)
    $free = (New-Object IO.DriveInfo ([IO.Path]::GetPathRoot($work))).AvailableFreeSpace
    if ($free -lt 1GB) { throw 'There is less than 1 GB free on the drive with your temporary files. Free up some space and try again.' }

    Step 1 'Unpacking the World Builder source code'
    $all = [IO.File]::ReadAllText($env:WS_SELF)
    $mark = '::' + 'WORLDBUILDER-SOURCE '
    $at = $all.LastIndexOf($mark)
    if ($at -lt 0) { throw 'This setup file is incomplete. Copy it again.' }
    $rest = $all.Substring($at + $mark.Length)
    $want = $rest.Substring(0, 64)
    $zip = Join-Path $work 'source.zip'
    try { [IO.File]::WriteAllBytes($zip, [Convert]::FromBase64String($rest.Substring(64))) } catch { throw 'This setup file is damaged. Copy it again.' }
    if ((Sha256 $zip) -ne $want) { throw 'This setup file is damaged. Copy it again.' }
    [IO.Compression.ZipFile]::ExtractToDirectory($zip, $work)

    Step 2 'Downloading the Go compiler from go.dev (about 80 MB)'
    $goSite = 'https://go.dev/dl/'
    try { $json = GetText ($goSite + '?mode=json') } catch { throw "go.dev can't be reached. Check the internet connection and try again. ($($_.Exception.Message))" }
    $releases = ConvertFrom-Json $json
    $go = $null
    foreach ($rel in $releases) {
        if (-not $rel.stable) { continue }
        foreach ($f in $rel.files) {
            if ($f.os -eq 'windows' -and $f.arch -eq 'amd64' -and $f.kind -eq 'archive') { $go = $f; break }
        }
        if ($go) { break }
    }
    if (-not $go -or $go.filename -notmatch '^go[0-9.]+\.windows-amd64\.zip$') { throw 'go.dev did not offer a compiler for Windows. Try again later.' }
    Write-Host "      $($go.version)"
    $goZip = Join-Path $work 'go.zip'
    Download ($goSite + $go.filename) $goZip ([long]$go.size)
    if ((Sha256 $goZip) -ne $go.sha256) { throw 'The compiler download was damaged. Run this setup again.' }
    Write-Host '      Checksum matches. Unpacking...'
    [IO.Compression.ZipFile]::ExtractToDirectory($goZip, $work)

    Step 3 'Building World Builder (this can take a few minutes)'
    # Everything the compiler writes stays in the temporary folder. The app's libraries
    # are included in this file, so the compiler itself downloads nothing.
    $env:GOROOT = Join-Path $work 'go'
    $env:GOPATH = Join-Path $work 'gopath'
    $env:GOCACHE = Join-Path $work 'gocache'
    $env:GOTMPDIR = $work
    $appdata = $env:APPDATA
    $env:APPDATA = Join-Path $work 'appdata'
    $env:GOENV = 'off'; $env:GOFLAGS = ''; $env:GOWORK = 'off'; $env:GOPROXY = 'off'; $env:GOTOOLCHAIN = 'local'
    $env:GOOS = 'windows'; $env:GOARCH = 'amd64'; $env:GOAMD64 = 'v1'; $env:CGO_ENABLED = '0'; $env:GOEXPERIMENT = ''
    $exe = Join-Path $work 'World Builder.exe'
    $si = New-Object Diagnostics.ProcessStartInfo
    $si.FileName = Join-Path $work 'go\bin\go.exe'
    $si.Arguments = 'build -trimpath -ldflags "-s -w -H windowsgui" -o "' + $exe + '" .'
    $si.WorkingDirectory = Join-Path $work 'worldbuilder'
    $si.UseShellExecute = $false
    $p = [Diagnostics.Process]::Start($si)
    $p.WaitForExit()
    if ($p.ExitCode -ne 0 -or -not [IO.File]::Exists($exe)) { throw 'The build failed. The lines above say why. If they mention "Access is denied" or a virus, your antivirus stopped it.' }
    Write-Host '      Built'

    Step 4 'Installing'
    $env:APPDATA = $appdata
    $si = New-Object Diagnostics.ProcessStartInfo
    $si.FileName = $exe
    $si.Arguments = '--install'
    $si.UseShellExecute = $false
    $p = [Diagnostics.Process]::Start($si)
    $p.WaitForExit()
    if ($p.ExitCode -ne 0 -or -not [IO.File]::Exists($installed)) { throw 'World Builder was built but could not be installed.' }

    Write-Host ''
    Write-Host 'Done! World Builder is in the Start menu and on the desktop.' -ForegroundColor Green
    $code = 0
} catch {
    Write-Host ''
    Write-Host ('Setup stopped: ' + $_.Exception.Message) -ForegroundColor Red
} finally {
    if ($work -and [IO.Directory]::Exists($work)) {
        Write-Host 'Removing temporary files...'
        for ($i = 0; $i -lt 5 -and [IO.Directory]::Exists($work); $i++) {
            try { [IO.Directory]::Delete($work, $true) } catch { Start-Sleep -Seconds 1 }
        }
        if ([IO.Directory]::Exists($work)) { Write-Host "Some temporary files are left in $work. You can delete that folder." -ForegroundColor Yellow }
    }
}
exit $code
