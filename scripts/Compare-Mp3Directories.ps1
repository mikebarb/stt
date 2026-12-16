<#
.SYNOPSIS
    Compares the .mp3 files in two directories and writes a CSV report.

.DESCRIPTION
    Compares filenames only - no audio analysis, no ID3 parsing - and writes a
    one-row-per-file CSV suitable for Excel.

    -Path is authoritative: the set that should exist.
    -Reference is the copy being checked against it.

    Status values:
      Matched              - present both sides, casing identical
      CaseMismatch         - present both sides, casing differs
      Missing              - in -Path, absent from -Reference
      Orphaned             - in -Reference, absent from -Path
      DuplicateInSource    - same name twice under -Path
      DuplicateInReference - same name twice under -Reference

    ContentCheck values (paired files only, blank otherwise):
      SameSize    - sizes equal, contents not verified
      SizeDiffers - sizes differ
      HashSame    - -Hash given, whole-file hashes equal
      HashDiffers - -Hash given, whole-file hashes differ
      HashFailed  - -Hash given, a file could not be read

    Comparison is ordinal and case-sensitive by default because R2 object
    deletion is case-sensitive: 'test1.mp3' and 'Test1.mp3' are different
    objects. -IgnoreCase opts into Windows-style matching, but a casing
    difference is still reported as CaseMismatch rather than folded into
    Matched.

    Console output uses [Console] directly, never Write-Host or Write-Error,
    so no preference variable can suppress it. Errors are terminating, and the
    row totals are cross-checked against the file counts before the report is
    written, so a broken run cannot report success.

    The script never touches the network.

.PARAMETER Path
    Authoritative directory. Required.

.PARAMETER Reference
    Directory to compare against. Required.

.PARAMETER OutputFile
    Report name, or absolute path. Defaults to 'mp3-comparison.csv' inside
    -Path.

.PARAMETER OutputDir
    Directory to write the report into, overriding -OutputFile's relative
    resolution.

.PARAMETER Recurse
    Include subdirectories. Also switches the comparison key from bare filename
    to relative path, so 'Disc1\01.mp3' and 'Disc2\01.mp3' are not treated as
    the same file.

.PARAMETER NameOnly
    With -Recurse, key on the bare filename anyway. Use when you deliberately
    want to catch the same filename appearing in two subdirectories.

.PARAMETER IgnoreCase
    Treat names differing only in casing as the same name. A casing difference
    is still reported as CaseMismatch.

.PARAMETER Hash
    Also compare whole-file hashes for size-equal pairs. HashAlgorithm defaults
    to MD5: adequate for change detection and much faster than SHA256 over a
    large batch. This is a whole-file hash, not the audio-hash used by
    bulk-upload, so an ID3-only edit shows as HashDiffers - which is what you
    want before a metadata patch.

.EXAMPLE
    .\Compare-Mp3Directories.ps1 `
        -Path 'C:\Users\Barbara\labri_audio_files\stt\finalised' `
        -Reference 'C:\Users\Barbara\labri_audio_files\stt\batch_run'

.EXAMPLE
    .\Compare-Mp3Directories.ps1 -Path 'D:\new' -Reference 'D:\old' -Recurse -Hash
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory, Position = 0)]
    [string]$Path,

    [Parameter(Mandatory, Position = 1)]
    [string]$Reference,

    [string]$OutputFile = 'mp3-comparison.csv',

    [string]$OutputDir,

    [switch]$Recurse,

    [switch]$NameOnly,

    [switch]$IgnoreCase,

    [switch]$Hash,

    [ValidateSet('MD5', 'SHA1', 'SHA256')]
    [string]$HashAlgorithm = 'MD5'
)

# Non-terminating errors are how the previous version reported success on
# garbage. Every error here is terminating.
$ErrorActionPreference = 'Stop'

function Write-Line { param([string]$Text) [Console]::WriteLine($Text) }
function Write-Warn { param([string]$Text) [Console]::WriteLine("WARN: $Text") }
function Write-Fail { param([string]$Text) [Console]::Error.WriteLine("ERROR: $Text") }

# Root paths never end in a separator, so the relative-path substring below
# cannot produce a leading backslash. Drive roots (C:\) are left alone.
function Normalize-Root {
    param([string]$Root)
    if ($Root.Length -gt 3) { return $Root.TrimEnd('\', '/') }
    return $Root
}

# Comparison key. Default Dictionary<string,object> uses an ordinal comparer,
# so keys are case-sensitive without any custom comparer - the custom-comparer
# route is what broke the previous version.
function Get-Key {
    param([string]$Name)
    if ($IgnoreCase) { return $Name.ToLowerInvariant() }
    return $Name
}

# Unique key for the item: bare filename, or relative path under -Recurse.
function Get-ItemKey {
    param($Item)
    if ($KeyByRelativePath) { return Get-Key $Item.RelativePath }
    return Get-Key $Item.Name
}

# Exact-casing comparison, independent of -IgnoreCase. A casing difference is
# what makes an R2 delete miss its object, so it always gets its own status.
function Test-SameName {
    param($Src, $Ref)
    if ($KeyByRelativePath) { return ($Src.RelativePath -ceq $Ref.RelativePath) }
    return ($Src.Name -ceq $Ref.Name)
}

# Bucket lookup. Always returns an array, never $null - null buckets are what
# made the previous version skip both branches and fall through to pairing
# nothing against nothing.
function Get-Bucket {
    param($Index, [string]$Key)
    if ($Index.ContainsKey($Key)) { return $Index[$Key].ToArray() }
    return @()
}

function New-Row {
    param(
        [string]$Status,
        $Src,
        $Ref,
        [string]$Content = '',
        [string]$Note = ''
    )
    return [PSCustomObject]@{
        Status                = $Status
        FileName              = if ($Src) { $Src.Name } elseif ($Ref) { $Ref.Name } else { '' }
        SourceRelativePath    = if ($Src) { $Src.RelativePath } else { '' }
        ReferenceRelativePath = if ($Ref) { $Ref.RelativePath } else { '' }
        SourceSizeBytes       = if ($Src) { $Src.Size } else { '' }
        ReferenceSizeBytes    = if ($Ref) { $Ref.Size } else { '' }
        ContentCheck          = $Content
        Note                  = $Note
    }
}

function Get-ContentInfo {
    param($Src, $Ref)

    if ($Src.Size -ne $Ref.Size) {
        return [PSCustomObject]@{
            Content = 'SizeDiffers'
            Note    = ("{0} vs {1} bytes" -f $Src.Size, $Ref.Size)
        }
    }
    if (-not $Hash) {
        return [PSCustomObject]@{ Content = 'SameSize'; Note = '' }
    }

    try {
        $sh = (Get-FileHash -LiteralPath $Src.FullName -Algorithm $HashAlgorithm).Hash
        $rh = (Get-FileHash -LiteralPath $Ref.FullName -Algorithm $HashAlgorithm).Hash
        if ($sh -ceq $rh) {
            return [PSCustomObject]@{ Content = 'HashSame'; Note = '' }
        }
        return [PSCustomObject]@{
            Content = 'HashDiffers'
            Note    = ("{0} differs" -f $HashAlgorithm)
        }
    } catch {
        return [PSCustomObject]@{
            Content = 'HashFailed'
            Note    = $_.Exception.Message
        }
    }
}

$KeyByRelativePath = ($Recurse -and -not $NameOnly)

Write-Line 'Compare-Mp3Directories: starting'

if (-not (Test-Path -LiteralPath $Path -PathType Container)) {
    Write-Fail "source directory not found: $Path"
    exit 2
}
if (-not (Test-Path -LiteralPath $Reference -PathType Container)) {
    Write-Fail "reference directory not found: $Reference"
    exit 2
}

$srcRoot = Normalize-Root (Resolve-Path -LiteralPath $Path).ProviderPath
$refRoot = Normalize-Root (Resolve-Path -LiteralPath $Reference).ProviderPath

if ($srcRoot -ieq $refRoot) {
    Write-Warn 'source and reference resolve to the same directory; expect all Matched'
}

# --- inventory ---------------------------------------------------------

function Get-Mp3Inventory {
    param([string]$Root)

    $params = @{
        LiteralPath = $Root
        Filter      = '*.mp3'
        File        = $true
    }
    if ($Recurse) { $params.Recurse = $true }

    $sep = [System.IO.Path]::DirectorySeparatorChar
    $items = [System.Collections.Generic.List[object]]::new()

    # -Filter uses legacy 8.3 matching, so the extension is confirmed
    # explicitly. -eq is case-insensitive: .MP3 is included, with its real
    # casing preserved for the case-sensitivity checks.
    foreach ($f in (Get-ChildItem @params | Where-Object { $_.Extension -eq '.mp3' })) {
        $rel = $f.Name
        if ($f.FullName.Length -gt $Root.Length) {
            $rel = $f.FullName.Substring($Root.Length).TrimStart($sep, '/')
        }
        [void]$items.Add([PSCustomObject]@{
            Name         = $f.Name
            RelativePath = $rel
            FullName     = $f.FullName
            Size         = [int64]$f.Length
        })
    }
    return $items.ToArray()
}

try {
    $srcItems = @(Get-Mp3Inventory -Root $srcRoot)
    $refItems = @(Get-Mp3Inventory -Root $refRoot)
} catch {
    Write-Fail "enumeration failed: $($_.Exception.Message)"
    exit 2
}

Write-Line ("  Source   : {0} .mp3 file(s) in {1}" -f $srcItems.Count, $srcRoot)
Write-Line ("  Reference: {0} .mp3 file(s) in {1}" -f $refItems.Count, $refRoot)
Write-Line ("  Key      : {0}" -f $(if ($KeyByRelativePath) { 'relative path' } else { 'filename' }))
Write-Line ("  Case     : {0}" -f $(if ($IgnoreCase) { 'insensitive' } else { 'sensitive' }))

if ($srcItems.Count -eq 0 -and $refItems.Count -eq 0) {
    Write-Fail 'no .mp3 files found on either side'
    exit 2
}

# --- index -------------------------------------------------------------

$srcIndex = [System.Collections.Generic.Dictionary[string, object]]::new()
$refIndex = [System.Collections.Generic.Dictionary[string, object]]::new()

foreach ($i in $srcItems) {
    $k = Get-ItemKey $i
    if (-not $srcIndex.ContainsKey($k)) {
        $srcIndex[$k] = [System.Collections.Generic.List[object]]::new()
    }
    [void]$srcIndex[$k].Add($i)
}
foreach ($i in $refItems) {
    $k = Get-ItemKey $i
    if (-not $refIndex.ContainsKey($k)) {
        $refIndex[$k] = [System.Collections.Generic.List[object]]::new()
    }
    [void]$refIndex[$k].Add($i)
}

# Case-sensitive union, built key by key. Select-Object -Unique is
# case-insensitive, so it would silently merge names differing only in casing -
# the exact distinction this comparison exists to preserve.
$seen = [System.Collections.Generic.Dictionary[string, bool]]::new()
$unionKeys = [System.Collections.Generic.List[string]]::new()

foreach ($k in $srcIndex.Keys) {
    if ($seen.ContainsKey($k)) { continue }
    $seen[$k] = $true
    [void]$unionKeys.Add($k)
}
foreach ($k in $refIndex.Keys) {
    if ($seen.ContainsKey($k)) { continue }
    $seen[$k] = $true
    [void]$unionKeys.Add($k)
}

Write-Line ("  Unique   : {0} distinct key(s)" -f $unionKeys.Count)

# --- classify ----------------------------------------------------------

$rows = [System.Collections.Generic.List[object]]::new()
$srcOnly = [System.Collections.Generic.List[object]]::new()
$refOnly = [System.Collections.Generic.List[object]]::new()
$handled = 0

try {
    foreach ($key in $unionKeys) {
        $s = @(Get-Bucket -Index $srcIndex -Key $key)
        $r = @(Get-Bucket -Index $refIndex -Key $key)
        $handled++

        # Duplicates outrank matches: with two candidates on one side, any
        # pairing is arbitrary, so report the collision rather than invent a
        # match.
        if ($s.Count -gt 1 -or $r.Count -gt 1) {
            foreach ($one in $s) {
                [void]$rows.Add((New-Row -Status 'DuplicateInSource' -Src $one `
                    -Note ("{0} file(s) under source share this name" -f $s.Count)))
            }
            foreach ($one in $r) {
                [void]$rows.Add((New-Row -Status 'DuplicateInReference' -Ref $one `
                    -Note ("{0} file(s) under reference share this name" -f $r.Count)))
            }
            continue
        }

        if ($s.Count -eq 1 -and $r.Count -eq 1) {
            $ci = Get-ContentInfo -Src $s[0] -Ref $r[0]
            $sameCase = Test-SameName -Src $s[0] -Ref $r[0]

            if ($sameCase) {
                [void]$rows.Add((New-Row -Status 'Matched' -Src $s[0] -Ref $r[0] `
                    -Content $ci.Content -Note $ci.Note))
            }
            else {
                $note = ("casing differs ('{0}' vs '{1}'); an R2 delete would miss this object" -f
                         $s[0].Name, $r[0].Name)
                if ($ci.Note) { $note = "$note; $($ci.Note)" }
                [void]$rows.Add((New-Row -Status 'CaseMismatch' -Src $s[0] -Ref $r[0] `
                    -Content $ci.Content -Note $note))
            }
            continue
        }

        if ($s.Count -eq 1) { [void]$srcOnly.Add($s[0]); continue }
        if ($r.Count -eq 1) { [void]$refOnly.Add($r[0]); continue }

        # Neither side has anything: cannot happen, but if it does, fail loudly
        # rather than emit a blank row.
        Write-Fail ("internal error: key '{0}' has no files on either side" -f $key)
        exit 3
    }
} catch {
    Write-Fail ("classification failed: {0}" -f $_.Exception.Message)
    Write-Fail $_.InvocationInfo.PositionMessage
    exit 3
}

if ($handled -ne $unionKeys.Count) {
    Write-Fail ("internal error: classified {0} of {1} key(s)" -f $handled, $unionKeys.Count)
    exit 3
}

# --- reconcile casing-only near misses ---------------------------------

# In case-sensitive mode, 'Test1.mp3' on one side and 'test1.mp3' on the other
# are two separate keys, so they surface as Missing + Orphaned rather than one
# flagged pair. Fold each such pair into a single CaseMismatch row, which is
# the actionable form. Each reference file is consumed once, so a genuine
# orphan is never paired twice.
if ($srcOnly.Count -gt 0 -and $refOnly.Count -gt 0) {
    $pool = [System.Collections.Generic.Dictionary[string, object]]::new()
    foreach ($ro in $refOnly) {
        $rk = if ($KeyByRelativePath) { $ro.RelativePath } else { $ro.Name }
        $lk = $rk.ToLowerInvariant()
        if (-not $pool.ContainsKey($lk)) { $pool[$lk] = $ro }
    }

    foreach ($so in $srcOnly) {
        $sk = if ($KeyByRelativePath) { $so.RelativePath } else { $so.Name }
        $lk = $sk.ToLowerInvariant()

        $ro = $null
        if ($pool.ContainsKey($lk)) {
            $ro = $pool[$lk]
            [void]$pool.Remove($lk)
        }

        if (-not $ro) {
            [void]$rows.Add((New-Row -Status 'Missing' -Src $so `
                -Note 'no counterpart in reference'))
            continue
        }

        $ci = Get-ContentInfo -Src $so -Ref $ro
        $note = ("casing differs ('{0}' vs '{1}'); an R2 delete would miss this object" -f
                 $so.Name, $ro.Name)
        if ($ci.Note) { $note = "$note; $($ci.Note)" }
        [void]$rows.Add((New-Row -Status 'CaseMismatch' -Src $so -Ref $ro `
            -Content $ci.Content -Note $note))
    }

    foreach ($ro in $pool.Values) {
        [void]$rows.Add((New-Row -Status 'Orphaned' -Ref $ro `
            -Note 'no counterpart in source'))
    }
}
else {
    foreach ($so in $srcOnly) {
        [void]$rows.Add((New-Row -Status 'Missing' -Src $so -Note 'no counterpart in reference'))
    }
    foreach ($ro in $refOnly) {
        [void]$rows.Add((New-Row -Status 'Orphaned' -Ref $ro -Note 'no counterpart in source'))
    }
}

# --- sort --------------------------------------------------------------

$statusRank = @{
    'Missing'              = 1
    'Orphaned'             = 2
    'CaseMismatch'         = 3
    'DuplicateInSource'    = 4
    'DuplicateInReference' = 5
    'Matched'              = 6
}

$final = @($rows | Sort-Object `
    @{ Expression = { $statusRank[$_.Status] } },
    @{ Expression = { if ($_.ContentCheck -in 'SizeDiffers', 'HashDiffers', 'HashFailed') { 0 } else { 1 } } },
    @{ Expression = { $_.FileName } })

# --- self-check before writing anything --------------------------------

# The previous version wrote 256 blank 'Matched' rows and called it a match.
# These checks make that outcome impossible to report as success.
$blank = @($final | Where-Object { [string]::IsNullOrWhiteSpace($_.FileName) })
if ($blank.Count -gt 0) {
    Write-Fail ("internal error: {0} row(s) have no filename; refusing to write the report" -f $blank.Count)
    exit 3
}

$hasDup = @($final | Where-Object { $_.Status -like 'Duplicate*' }).Count -gt 0
if (-not $hasDup) {
    $srcSide = @($final | Where-Object { $_.Status -in 'Matched', 'CaseMismatch', 'Missing' }).Count
    $refSide = @($final | Where-Object { $_.Status -in 'Matched', 'CaseMismatch', 'Orphaned' }).Count

    if ($srcSide -ne $srcItems.Count) {
        Write-Fail ("internal error: source accounted {0} of {1} file(s)" -f $srcSide, $srcItems.Count)
        exit 3
    }
    if ($refSide -ne $refItems.Count) {
        Write-Fail ("internal error: reference accounted {0} of {1} file(s)" -f $refSide, $refItems.Count)
        exit 3
    }
}

# --- export ------------------------------------------------------------

$outDir = if ($OutputDir) { $OutputDir }
          elseif ([System.IO.Path]::IsPathRooted($OutputFile)) { [System.IO.Path]::GetDirectoryName($OutputFile) }
          else { $srcRoot }

if (-not (Test-Path -LiteralPath $outDir -PathType Container)) {
    Write-Fail "output directory not found: $outDir"
    exit 2
}

$outPath = if ([System.IO.Path]::IsPathRooted($OutputFile)) { $OutputFile }
           else { Join-Path -Path $outDir -ChildPath $OutputFile }

# Comma delimiter spelled out rather than left to locale. UTF-8 with BOM so
# Excel reads accented filenames correctly on a double-click.
try {
    $csv = @($final | ConvertTo-Csv -NoTypeInformation -Delimiter ',')
    $enc = New-Object System.Text.UTF8Encoding($true)
    [System.IO.File]::WriteAllLines($outPath, [string[]]$csv, $enc)
} catch {
    Write-Fail "could not write ${outPath}: $($_.Exception.Message)"
    exit 2
}

# --- summarise ---------------------------------------------------------

Write-Line ''
Write-Line '--- SUMMARY ---'
foreach ($g in ($final | Group-Object Status | Sort-Object { $statusRank[$_.Name] })) {
    Write-Line ("  {0,-22} {1}" -f $g.Name, $g.Count)
}

$contentBad = @($final | Where-Object { $_.ContentCheck -in 'SizeDiffers', 'HashDiffers', 'HashFailed' })
if ($contentBad.Count -gt 0) {
    Write-Line ("  {0,-22} {1}" -f 'ContentDiffers', $contentBad.Count)
}

Write-Line ("  {0,-22} {1}" -f 'Report', $outPath)
Write-Line ("  {0,-22} {1}" -f 'Total rows', $final.Count)

$problemStatuses = @('Missing', 'Orphaned', 'CaseMismatch',
                     'DuplicateInSource', 'DuplicateInReference')
$bad = @($final | Where-Object { $problemStatuses -contains $_.Status }).Count + $contentBad.Count

if ($bad -gt 0) {
    Write-Line ("DONE: {0} difference(s) found" -f $bad)
    exit 1
}

Write-Line 'DONE: directories agree'
exit 0
