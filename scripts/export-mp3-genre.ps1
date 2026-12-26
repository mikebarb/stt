# Exports the internal library genre held in each MP3's metadata to out\library-genres.csv.
# Used as ground truth when scoring sttpack tags against the existing catalogue.
param(
    [Parameter(Mandatory)][string]$Dir,
    [string]$Out = ''
)
$ErrorActionPreference = 'Stop'
if (-not (Test-Path -LiteralPath $Dir -PathType Container)) { throw "dir not found: $Dir" }
if (-not $Out) { $Out = Join-Path $Dir 'out\library-genres.csv' }
New-Item -ItemType Directory -Force (Split-Path $Out) | Out-Null

$shell = New-Object -ComObject Shell.Application
$folder = $shell.Namespace((Resolve-Path -LiteralPath $Dir).ProviderPath)
$col = $null
for ($i = 0; $i -lt 320; $i++) {
    if ($folder.GetDetailsOf($null, $i) -eq 'Genre') { $col = $i; break }
}
if ($null -eq $col) { throw 'Genre column not found in the shell namespace' }

$rows = foreach ($f in (Get-ChildItem -LiteralPath $Dir -Filter *.mp3 -File)) {
    $it = $folder.ParseName($f.Name)
    $g = if ($it) { [string]$folder.GetDetailsOf($it, $col) } else { '' }
    [PSCustomObject]@{ file = $f.Name; library_genre = $g.Trim() }
}
$rows | Export-Csv -LiteralPath $Out -NoTypeInformation -Encoding UTF8
"exported {0} row(s) to {1} (Genre column {2})" -f @($rows).Count, $Out, $col
