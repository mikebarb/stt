<#
.SYNOPSIS
    Writes the file names of every .mp3 in a directory to a text file.

.DESCRIPTION
    Scans -Path and writes one file name per line. A relative -OutputFile is
    resolved against the scanned directory, so the list travels with the
    source material. An existing output file is overwritten.

    All console output is written via [Console] directly rather than
    Write-Host / Write-Error. Those map to PowerShell's Information and Error
    streams, which $InformationPreference, $ErrorActionPreference, a
    dot-sourced profile or -ErrorAction SilentlyContinue can suppress. This
    script must never fail silently, so it does not use them.

.PARAMETER Path
    Directory to scan. Required.

.PARAMETER OutputFile
    Output file name, or absolute path. Defaults to 'mp3-filenames.txt' inside
    the scanned directory.

.PARAMETER Recurse
    Also scan subdirectories.

.PARAMETER FullPath
    Write full paths instead of bare file names.

.EXAMPLE
    .\Get-Mp3Names.ps1 -Path 'C:\Users\Barbara\labri_audio_files\stt\batch_run'
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory, Position = 0)]
    [string]$Path,

    [string]$OutputFile = 'mp3-filenames.txt',

    [switch]$Recurse,

    [switch]$FullPath
)

# Console-direct output helpers. Deliberately not Write-Host / Write-Error.
function Write-Line { param([string]$Text) [Console]::WriteLine($Text) }
function Write-Fail { param([string]$Text) [Console]::Error.WriteLine($Text) }

Write-Line 'Get-Mp3Names: starting'
Write-Line ("  Path   : {0}" -f $Path)
Write-Line ("  Exists : {0}" -f (Test-Path -LiteralPath $Path -PathType Container))

# Explicit check instead of ValidateScript, so the failure is reported from a
# place we control rather than from parameter binding.
if (-not (Test-Path -LiteralPath $Path -PathType Container)) {
    Write-Fail ("ERROR: directory not found: {0}" -f $Path)
    Write-Fail 'Nothing was written.'
    exit 1
}

# Absolute path, so a relative -OutputFile lands where we expect.
$root = (Resolve-Path -LiteralPath $Path).ProviderPath
Write-Line ("  Root   : {0}" -f $root)

# -Filter is fast but does legacy 8.3 matching, so the Where-Object guard
# confirms a real .mp3 extension. -eq is case-insensitive: .MP3 is included.
try {
    $gciParams = @{
        LiteralPath = $root
        Filter      = '*.mp3'
        File        = $true
        ErrorAction = 'Stop'
    }
    if ($Recurse) { $gciParams.Recurse = $true }

    $files = @(
        Get-ChildItem @gciParams |
            Where-Object { $_.Extension -eq '.mp3' } |
            Sort-Object -Property Name
    )
} catch {
    Write-Fail ("ERROR: scan failed: {0}" -f $_.Exception.Message)
    exit 1
}

Write-Line ("  Found  : {0} .mp3 file(s)" -f $files.Count)

$lines = if ($FullPath) { @($files.FullName) } else { @($files.Name) }

# Relative names are resolved against the scanned directory, not the CWD.
$outPath = if ([System.IO.Path]::IsPathRooted($OutputFile)) {
    $OutputFile
} else {
    Join-Path -Path $root -ChildPath $OutputFile
}
Write-Line ("  Output : {0}" -f $outPath)

# File.WriteAllLines writes UTF-8 without a BOM, which keeps the file clean
# for CSV comparison, spreadsheet import or another CLI tool downstream.
try {
    [System.IO.File]::WriteAllLines($outPath, [string[]]$lines)
} catch {
    Write-Fail ("ERROR: could not write {0}: {1}" -f $outPath, $_.Exception.Message)
    exit 1
}

Write-Line ("DONE: wrote {0} line(s) to {1}" -f $lines.Count, $outPath)
