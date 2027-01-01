# Installs the agentbox command on Windows, or updates it:
#
#   irm https://agentbox.ashray.xyz/install.ps1 | iex
#
# It downloads one file from GitHub Releases, checks it against the checksums
# published with the release, puts it in %LOCALAPPDATA%\agentbox\bin and adds
# that folder to your PATH. It needs no administrator rights and doesn't touch
# saved profiles. Settings, all optional:
#
#   AGENTBOX_INSTALL_DIR   another folder, as a full path. Your PATH stays as it is
#   AGENTBOX_VERSION       a certain version, such as 0.4.0
#   AGENTBOX_RELEASES_URL  a fork's releases, such as https://github.com/you/agentbox/releases

# A function, so nothing is left behind in the session that runs this.
function Install-Agentbox {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'  # Windows PowerShell downloads far slower with it.
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $releases = 'https://github.com/amxv/agentbox/releases'
    if ($env:AGENTBOX_RELEASES_URL) { $releases = $env:AGENTBOX_RELEASES_URL.TrimEnd('/') }
    if ($releases -notmatch '^(https://|http://(127\.0\.0\.1|localhost):)') { throw 'AGENTBOX_RELEASES_URL must start with https://' }

    # The system's own processor, also when this PowerShell is emulated.
    $processor = (Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Environment').PROCESSOR_ARCHITECTURE
    if ($processor -notin 'AMD64', 'ARM64') { throw "There is no agentbox for this processor: $processor" }

    $folder = Join-Path $env:LOCALAPPDATA 'agentbox\bin'
    if ($env:AGENTBOX_INSTALL_DIR) { $folder = $env:AGENTBOX_INSTALL_DIR.TrimEnd('\') }
    if (-not [IO.Path]::IsPathRooted($folder)) { throw 'AGENTBOX_INSTALL_DIR must be a full path.' }
    $target = Join-Path $folder 'agentbox.exe'
    if (Test-Path -LiteralPath $target) {
        $content = [Text.Encoding]::ASCII.GetString([IO.File]::ReadAllBytes($target))
        if (-not $content.Contains('agentbox/internal/agentbox')) {
            throw "$target is a different program. Nothing was changed. Move it away, or set AGENTBOX_INSTALL_DIR to another folder."
        }
    }

    $version = $env:AGENTBOX_VERSION
    if (-not $version) {
        $request = [Net.WebRequest]::Create("$releases/latest")
        $request.Method = 'HEAD'
        $request.UserAgent = 'agentbox'
        $request.Timeout = 30000
        $response = $request.GetResponse()
        $version = $response.ResponseUri.AbsolutePath -replace '^.*/tag/agentbox-cli-v', ''
        $response.Close()
    }
    if ($version -notmatch '^\d+\.\d+\.\d+$') { throw "Found no agentbox release at $releases" }

    New-Item -ItemType Directory -Path $folder -Force | Out-Null
    # In the same folder, so that the last step is only a rename.
    $stage = Join-Path $folder ('.agentbox-install-' + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $stage | Out-Null
    try {
        $asset = "agentbox_windows_$($processor.ToLower()).exe"
        $download = "$releases/download/agentbox-cli-v$version"
        $sums = Join-Path $stage 'SHA256SUMS'
        $next = Join-Path $stage 'agentbox.exe'
        Write-Host "Downloading agentbox $version..."
        try { Invoke-WebRequest "$download/SHA256SUMS" -OutFile $sums -UseBasicParsing }
        catch { throw "Release $version has no checksums to check the download against. Nothing was changed." }
        $expected = @(Get-Content -LiteralPath $sums | ForEach-Object {
            $fields = @($_.Trim() -split '\s+')
            if ($fields.Count -eq 2 -and $fields[1].TrimStart('*') -ceq $asset) { $fields[0] }
        })
        if ($expected.Count -ne 1 -or $expected[0] -notmatch '^[0-9a-f]{64}$') {
            throw "Release $version has no checksum for $asset. Nothing was changed."
        }
        try { Invoke-WebRequest "$download/$asset" -OutFile $next -UseBasicParsing }
        catch { throw "Could not download $asset. Nothing was changed." }
        # Not Get-FileHash: Windows PowerShell doesn't find it when PowerShell 7 started it.
        $sha256 = [Security.Cryptography.SHA256]::Create()
        $actual = [BitConverter]::ToString($sha256.ComputeHash([IO.File]::ReadAllBytes($next))) -replace '-', ''
        if ($actual -ne $expected[0]) {
            throw "$asset does not match the checksum of release $version. Nothing was changed."
        }
        $found = try { & $next --version } catch { '' }
        if ($found -ne $version) { throw "agentbox $version does not run on this computer. Nothing was changed." }

        # Windows renames a program that is running, but doesn't overwrite it.
        Get-ChildItem -LiteralPath $folder -Filter '.agentbox-upgrade-*.old' -Force | Remove-Item -Force -ErrorAction SilentlyContinue
        $old = $null
        if (Test-Path -LiteralPath $target) {
            $old = Join-Path $folder ('.agentbox-upgrade-' + [guid]::NewGuid().ToString('N') + '.old')
            Move-Item -LiteralPath $target $old
        }
        try { Move-Item -LiteralPath $next $target }
        catch {
            if ($old) { Move-Item -LiteralPath $old $target }
            throw
        }
        if ($old) { Remove-Item -LiteralPath $old -Force -ErrorAction SilentlyContinue }
    }
    finally {
        Remove-Item -LiteralPath $stage -Recurse -Force -ErrorAction SilentlyContinue
    }
    Write-Host "Installed agentbox $version at $target"

    if (-not $env:AGENTBOX_INSTALL_DIR) {
        # Read and written without expanding it, so entries like %USERPROFILE%\bin stay that way.
        $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
        $path = [string]$key.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
        if (($path -split ';') -notcontains $folder) {
            $key.SetValue('Path', (@($folder) + @($path -split ';' | Where-Object { $_ }) -join ';'), 'ExpandString')
            # Setting any variable this way tells open programs to read the new PATH.
            [Environment]::SetEnvironmentVariable('AGENTBOX_INSTALLER_DONE', $null, 'User')
            Write-Host "Added $folder to your PATH. Terminals you open from now on find agentbox."
        }
        $key.Close()
        if (($env:Path -split ';')[0] -ne $folder) { $env:Path = "$folder;$env:Path" }
    }

    foreach ($entry in @($env:Path -split ';' | Where-Object { $_ } | Select-Object -Unique)) {
        # An entry may be malformed, or on a drive that is gone.
        $npm = try { [IO.Path]::Combine($entry, 'agentbox.cmd') } catch { '' }
        if ([IO.File]::Exists($npm)) {
            Write-Host ''
            Write-Host "The npm version is still at $npm. Remove it with:"
            Write-Host '  npm uninstall -g @amxv/agentbox'
        }
    }
}

Install-Agentbox
