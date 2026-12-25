# Installs or updates Bycatch on Windows, from the folder this file is in:
#
#   powershell -ExecutionPolicy Bypass -File .\install.ps1
#
# It copies one file, bycatch.exe, to .local\bin in your user folder (or to -Dir), and adds
# that folder to your own PATH if it is not there. Running a newer copy of it updates Bycatch.
# This file is plain ASCII, because Windows PowerShell 5.1 reads it in the system's code page.
param(
    [string]$Dir = (Join-Path $env:USERPROFILE '.local\bin'),
    [switch]$NoPath
)
$ErrorActionPreference = 'Stop'

function Fail([string]$why) {
    Write-Host "bycatch was not installed: $why" -ForegroundColor Red
    exit 1
}

# What a copy of Bycatch says its version is, or nothing if it does not start.
function Get-BycatchVersion([string]$path) {
    try { $line = & $path version 2>$null } catch { return $null }
    if ($LASTEXITCODE -ne 0 -or -not $line) { return $null }
    return ([string]@($line)[0]).Split(' ')[1]
}

function Test-InPath([string]$list, [string]$folder) {
    foreach ($p in $list.Split(';')) {
        if ($p -and [Environment]::ExpandEnvironmentVariables($p).TrimEnd('\') -ieq $folder.TrimEnd('\')) { return $true }
    }
    return $false
}

$from = Join-Path $PSScriptRoot 'bycatch.exe'
if (-not (Test-Path -LiteralPath $from)) {
    Fail 'there is no bycatch.exe beside install.ps1. Unpack the whole download and run it from there.'
}
$Dir = [IO.Path]::GetFullPath($Dir)
$target = Join-Path $Dir 'bycatch.exe'
$new = Join-Path $Dir "bycatch-new-$PID.exe"
$aside = Join-Path $Dir 'bycatch-old.exe'

New-Item -ItemType Directory -Force -Path $Dir | Out-Null
$old = $null
if (Test-Path -LiteralPath $target) { $old = Get-BycatchVersion $target }

# The new program is tried under another name first, so that a copy that does not start
# never takes the place of one that does.
Copy-Item -LiteralPath $from -Destination $new -Force
Unblock-File -LiteralPath $new
$now = Get-BycatchVersion $new
if (-not $now) {
    Remove-Item -LiteralPath $new -Force
    Fail 'the new program does not start here. Windows may have blocked it: Smart App Control does that to programs that are not signed yet. Tell us, please.'
}

# Windows does not let a running program be replaced, but it can be renamed.
if (Test-Path -LiteralPath $aside) { Remove-Item -LiteralPath $aside -Force -ErrorAction SilentlyContinue }
if (Test-Path -LiteralPath $target) {
    try { Move-Item -LiteralPath $target -Destination $aside -Force }
    catch {
        Remove-Item -LiteralPath $new -Force
        Fail "bycatch is in use. Close Claude Code and Codex, then run this again."
    }
}
Move-Item -LiteralPath $new -Destination $target
if (Test-Path -LiteralPath $aside) { Remove-Item -LiteralPath $aside -Force -ErrorAction SilentlyContinue }

if (-not $old) { Write-Host "bycatch $now is installed in $Dir." }
elseif ($old -eq $now) { Write-Host "bycatch $now was already installed in $Dir; it was put there again." }
else { Write-Host "bycatch is updated from $old to $now in $Dir." }

if (-not $NoPath) {
    # Read and written as it stands: the usual call would replace entries such as
    # %USERPROFILE%\bin by what they mean today.
    try {
        $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
        $mine = [string]$key.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
        $machine = [string][Environment]::GetEnvironmentVariable('Path', 'Machine')
        if (-not (Test-InPath $mine $Dir) -and -not (Test-InPath $machine $Dir)) {
            $all = $mine.TrimEnd(';')
            if ($all) { $all += ';' }
            $key.SetValue('Path', $all + $Dir, 'ExpandString')
            # Setting any variable this way tells running programs that the environment changed.
            [Environment]::SetEnvironmentVariable('BYCATCH_INSTALL_NOTICE', '1', 'User')
            [Environment]::SetEnvironmentVariable('BYCATCH_INSTALL_NOTICE', $null, 'User')
            Write-Host "$Dir was added to your PATH. Open a new terminal, and restart Claude Code or Codex."
        }
        $key.Close()
    }
    catch {
        # In the sandbox of an agent the registry is closed. Bycatch is installed all the same.
        Write-Host "One step is left: your PATH could not be changed from here. Add $Dir to it, or run this installer in a terminal of your own." -ForegroundColor Yellow
    }
}

$first = Get-Command bycatch -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
if ($first -and $first.Source -ine $target) {
    Write-Host "Careful: typing bycatch starts another program, $($first.Source). Remove that one, or put $Dir before it in your PATH." -ForegroundColor Yellow
}

# The hooks that Bycatch sets up are lines for a shell that Git for Windows brings along.
$bash = $false
$git = Get-Command git -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
if ($git) {
    $up = Split-Path (Split-Path $git.Source)
    foreach ($p in @("$up\bin\bash.exe", "$(Split-Path $up)\bin\bash.exe")) { if (Test-Path -LiteralPath $p) { $bash = $true } }
}
if (-not $bash -and -not (Test-Path "$env:ProgramFiles\Git\bin\bash.exe")) {
    Write-Host 'bycatch needs Git for Windows, which was not found: https://git-scm.com/downloads/win' -ForegroundColor Yellow
}
# The one-line install (get.ps1.tmpl) goes on with that itself.
if (-not $env:BYCATCH_INSTALL_PART) {
    Write-Host ''
    Write-Host 'Next, once for this computer: bycatch setup'
}
