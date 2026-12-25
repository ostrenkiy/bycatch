# Runs a hook of Bycatch with the program that is installed on this computer, on Windows. The
# hook reads this file and runs its text, so no execution policy has to allow scripts. It never
# fails: a hook of ours stops no session. Plain ASCII, for Windows PowerShell 5.1.
$program = (Get-Command bycatch -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1).Source
if (-not $program) { $program = Join-Path $HOME '.local\bin\bycatch.exe' }
if (Test-Path -LiteralPath $program) {
    & $program hook $args[0] --harness codex
    return
}

# No program yet. The start of a session says so, once a day.
if ($args[0] -ne 'session-start') { return }
$said = $null
if ($env:PLUGIN_DATA) {
    $said = Join-Path $env:PLUGIN_DATA 'said-no-program'
    $last = Get-Item -LiteralPath $said -ErrorAction SilentlyContinue
    if ($last -and $last.LastWriteTime -gt (Get-Date).AddDays(-1)) { return }
}
Get-Content -LiteralPath (Join-Path $env:PLUGIN_ROOT 'hooks\no-program.txt')
if ($said) {
    New-Item -ItemType Directory -Force -Path $env:PLUGIN_DATA -ErrorAction SilentlyContinue | Out-Null
    Set-Content -LiteralPath $said -Value '' -ErrorAction SilentlyContinue
}
