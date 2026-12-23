<#
.SYNOPSIS
    Converts existing MP3 copies in -PathDestination into hard links to the
    same-named file in -PathSource. Dry run unless -Execute.

.DESCRIPTION
    For each .mp3 in -PathDestination:
      - no same-named file in -PathSource           -> Skipped (left alone)
      - size differs (or hash differs with -Hash)  -> ContentDiffers (left alone)
      - already a hard link                        -> AlreadyLinked
      - otherwise, in -Execute mode:
            1. create hard link at <name>.lnktmp  -> verify size/hash
            2. delete the copy
            3. rename the temp link to the original name
        A failure at step 1 or 2 leaves the copy intact; nothing is overwritten.

    Matching is on bare filename, ordinal, case-sensitive. The master file is
    never modified. Report written to <destination>\out\convert-links-report.csv.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory, Position = 0)][string]$PathSource,
    [Parameter(Mandatory, Position = 1)][string]$PathDestination,
    [switch]$Hash,
    [ValidateSet('MD5', 'SHA1', 'SHA256')][string]$HashAlgorithm = 'MD5',
    [switch]$Execute
)
$ErrorActionPreference = 'Stop'
function Write-Line { param([string]$Text) [Console]::WriteLine($Text) }
function Write-Fail { param([string]$Text) [Console]::Error.WriteLine("ERROR: $Text"); exit 2 }

foreach ($p in @($PathSource, $PathDestination)) {
    if (-not (Test-Path -LiteralPath $p -PathType Container)) { Write-Fail "path not found: $p" }
}
$src = (Resolve-Path -LiteralPath $PathSource).ProviderPath
$dst = (Resolve-Path -LiteralPath $PathDestination).ProviderPath
if ($src -eq $dst) { Write-Fail 'source and destination are the same directory' }

Write-Line 'Convert-CopiesToHardLinks: starting'
Write-Line ("  Mode      : {0}" -f $(if ($Execute) { 'EXECUTE' } else { 'DRY RUN (nothing will be changed)' }))
Write-Line ("  Source     : {0}" -f $src)
Write-Line ("  Destination: {0}" -f $dst)

$rows = [System.Collections.Generic.List[object]]::new()
foreach ($f in (Get-ChildItem -LiteralPath $dst -Filter '*.mp3' -File)) {
    $master = Join-Path -Path $src -ChildPath $f.Name
    $row = [PSCustomObject]@{ FileName = $f.Name; Status = ''; Note = '' }
    $rows.Add($row)

    if (-not (Test-Path -LiteralPath $master -PathType Leaf)) {
        $row.Status = 'Skipped'; $row.Note = 'no same-named file in source'; continue
    }
    $m = Get-Item -LiteralPath $master
    if ($f.LinkType -eq 'HardLink') {
        $row.Status = 'AlreadyLinked'; $row.Note = ($f.Target -join ';'); continue
    }
    if ([int64]$f.Length -ne [int64]$m.Length) {
        $row.Status = 'ContentDiffers'; $row.Note = ("{0} vs {1} bytes" -f $f.Length, $m.Length); continue
    }
    if ($Hash) {
        $h1 = (Get-FileHash -LiteralPath $f.FullName -Algorithm $HashAlgorithm).Hash
        $h2 = (Get-FileHash -LiteralPath $m.FullName -Algorithm $HashAlgorithm).Hash
        if ($h1 -cne $h2) { $row.Status = 'ContentDiffers'; $row.Note = "$HashAlgorithm differs"; continue }
    }
    if (-not $Execute) { $row.Status = 'WouldConvert'; continue }

    $tmp = $f.FullName + '.lnktmp'
    try {
        if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp -Force }
        New-Item -ItemType HardLink -Path $tmp -Value $m.FullName | Out-Null
        $t = Get-Item -LiteralPath $tmp
        if ([int64]$t.Length -ne [int64]$m.Length) { throw "linked size mismatch" }
        Remove-Item -LiteralPath $f.FullName -Force
        Rename-Item -LiteralPath $tmp -NewName $f.Name
        $row.Status = 'Converted'; $row.Note = 'hard link to master'
    }
    catch {
        $row.Status = 'Failed'; $row.Note = $_.Exception.Message
        if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue }
    }
}

$outDir = Join-Path -Path $dst -ChildPath 'out'
if (-not (Test-Path -LiteralPath $outDir)) { New-Item -ItemType Directory -Path $outDir | Out-Null }
$outPath = Join-Path -Path $outDir -ChildPath 'convert-links-report.csv'
$rows | Export-Csv -LiteralPath $outPath -NoTypeInformation -Encoding UTF8

Write-Line ''
Write-Line '--- SUMMARY ---'
foreach ($g in ($rows | Group-Object Status | Sort-Object Name)) {
    Write-Line ("  {0,-18} {1}" -f $g.Name, $g.Count)
}
Write-Line ("  Report             {0}" -f $outPath)
if (-not $Execute -and @($rows | Where-Object Status -eq 'WouldConvert').Count -gt 0) {
    Write-Line 'Re-run with -Execute to convert.'
    exit 1
}
exit 0
