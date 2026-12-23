<#
.PRACTICAL USE CASE
& .\scripts\Sync-Mp3Directories.ps1 `
-PathSource 'C:\Users\Barbara\labri_audio_files' `
-PathExceptions 'C:\Users\Barbara\labri_audio_files\stt\finalised', 'C:\Users\Barbara\labri_audio_files\stt\batch_transcribed'  `
-PathDestination 'C:\Users\Barbara\labri_audio_files\stt\batch_run' `
-CopyLimit 20 (-Copy when ready to copy) 

"Exit code: $LASTEXITCODE"
.SYNOPSIS
    Reconciles a source tree against exclusions and a destination, then
    optionally copies whatever remains, up to an optional per-run limit.

.DESCRIPTION
    Pipeline, applied in this order:

      1. Master list - every matching file under -PathSource.
      2. Exclusions  - entries sharing a filename with any file under
                       -PathExceptions are removed.
      3. Destination - entries already present under -PathDestination are
                       removed, and their content is compared so a stale copy
                       is visible.
      4. Copy limit  - when -CopyLimit is given, only the first N survivors are
                       actioned this run; the rest are marked Deferred.

    Survivors form the work list. It is written to a CSV. With -Copy the
    survivors are copied to the destination; without it the run is a dry run
    and nothing on disk changes. -CopyLimit applies in both modes, so the dry
    run report has the same shape as the real one.

    Matching key:
      flat - bare filename      (default when not recursing)
      tree - path relative to its -PathSource root (default with -Recurse)
    -Flat and -PreserveStructure override the default and are mutually
    exclusive.

    IMPORTANT: tree keys from a parent -PathSource never match a nested
    -PathDestination, because the same file has a different relative path from
    each root. When the destination sits inside the source, pass -Flat.

    -PathExceptions is always matched on filename, because that is what the
    exclusion list means: "these names are already handled elsewhere". It
    follows that excluding a directory excludes those names anywhere in the
    source, not just in that subtree. Exception directories are scanned
    non-recursively unless -Recurse is given.

    Matching is ordinal and case-sensitive by default, because R2 object
    deletion is case-sensitive. -IgnoreCase folds casing, but a casing-only
    difference is still reported as CaseMismatchIn*, and a
    CaseMismatchInDestination entry is never copied: Windows would overwrite
    the differently-cased file, silently renaming the object and
    desynchronising the R2 key.

    The destination is never modified except by adding files. Nothing is
    deleted and nothing is overwritten. A file is copied only when its key is
    absent from the destination; every other case is reported for a human
    decision.

    Console output uses [Console] directly, never Write-Host or Write-Error, so
    no preference variable can suppress it. Errors are terminating, and row
    totals are reconciled against the file counts before the report is
    written, so a broken run cannot report success.

    The script never touches the network.

.PARAMETER PathSource
    One or more directories holding the candidate files. Required. Read
    non-recursively unless -Recurse is given.

.PARAMETER PathExceptions
    Directories (or individual files) whose filenames are removed from the
    master list. A file already handled elsewhere belongs here.

.PARAMETER PathDestination
    The directory being brought up to date. Created by -Copy if absent. May not
    be the same directory as any -PathSource.

.PARAMETER CopyLimit
    Action at most N files this run. Survivors beyond N are marked Deferred and
    picked up by a later run. Must be 1 or greater; omit for no limit.

.PARAMETER OutputFile
    Report name, or absolute path. Defaults to 'file-sync-report.csv' in
    -PathDestination, or in the first -PathSource when the destination does not
    exist yet.

.PARAMETER OutputDir
    Report directory, overriding the relative resolution of -OutputFile.

.PARAMETER Extension
    Extensions to include, with or without the dot. Default '.mp3'. Use '*' to
    include every file.

.PARAMETER Copy
    Perform the copy. Omitted means dry run.

.PARAMETER Recurse
    Scan subdirectories of source, exceptions and destination.

.PARAMETER Flat
    Key on bare filename even when recursing.

.PARAMETER PreserveStructure
    Key on relative path even when not recursing, and mirror that structure
    into the destination.

.PARAMETER IgnoreCase
    Treat names differing only in casing as the same name.

.PARAMETER Hash
    Also compare whole-file hashes for size-equal destination pairs.
    HashAlgorithm defaults to MD5: adequate for change detection and much
    faster than SHA256 over a large batch. This is a whole-file hash, so an
    ID3-only edit shows as HashDiffers.

.EXAMPLE
    # Dry run, flat keys, 20 files max this run
    .\Sync-Mp3Directories.ps1 `
        -PathSource 'C:\Users\Barbara\labri_audio_files\stt\finalised' `
        -PathDestination 'C:\Users\Barbara\labri_audio_files\stt\batch_run' `
        -CopyLimit 20

.EXAMPLE
    # Execute, verifying size and hash after each copy
    .\Sync-Mp3Directories.ps1 `
        -PathSource 'C:\...\finalised' `
        -PathDestination 'C:\...\batch_run' `
        -Copy -CopyLimit 20 -Hash

.EXAMPLE
    # Several exception directories, mixed in with a single file
    .\Sync-Mp3Directories.ps1 `
        -PathSource 'D:\staging' `
        -PathExceptions 'D:\published','D:\archive','D:\staging\odd-one.mp3' `
        -PathDestination 'D:\live' `
        -CopyLimit 50
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory, Position = 0)]
    [string[]]$PathSource,

    [string[]]$PathExceptions = @(),

    [Parameter(Mandatory, Position = 1)]
    [string]$PathDestination,

    [ValidateRange(0, [int]::MaxValue)]
    [int]$CopyLimit = 0,

    [string]$OutputFile = 'file-sync-report.csv',

    [string]$OutputDir,

    [string[]]$Extension = @('.mp3'),

    [switch]$Copy,

    [switch]$Recurse,

    [switch]$Flat,

    [switch]$PreserveStructure,

    [switch]$IgnoreCase,

    [switch]$Hash,

    [switch]$HardLink,

    [ValidateSet('MD5', 'SHA1', 'SHA256')]
    [string]$HashAlgorithm = 'MD5'
)

# Non-terminating errors once let a broken run report success. Every error here
# is terminating.
$ErrorActionPreference = 'Stop'

function Write-Line { param([string]$Text) [Console]::WriteLine($Text) }
function Write-Warn { param([string]$Text) [Console]::WriteLine("WARN: $Text") }
function Write-Fail { param([string]$Text) [Console]::Error.WriteLine("ERROR: $Text") }

# Drive roots keep their trailing separator; everything else loses it, so the
# relative-path substring below cannot produce a leading backslash.
function Normalize-Root {
    param([string]$Root)
    if ($Root.Length -gt 3) { return $Root.TrimEnd('\', '/') }
    return $Root
}

# Absolute path, tolerating a destination that does not exist yet.
function Get-FullPathSafe {
    param([string]$Target, [switch]$AllowMissing)

    if (Test-Path -LiteralPath $Target) {
        $resolved = (Resolve-Path -LiteralPath $Target).ProviderPath
    }
    elseif ($AllowMissing) {
        # Join-Path concatenates blindly: with a rooted -ChildPath it produces
        # 'C:\cwd\C:\other', and the second colon makes GetFullPath throw.
        # A rooted target is already absolute and needs no base.
        if ([System.IO.Path]::IsPathRooted($Target)) {
            $resolved = [System.IO.Path]::GetFullPath($Target)
        }
        else {
            $base = (Get-Location).ProviderPath
            $resolved = [System.IO.Path]::GetFullPath((Join-Path -Path $base -ChildPath $Target))
        }
    }
    else {
        throw "path not found: $Target"
    }

    return Normalize-Root $resolved
}


# Extension test is case-insensitive - extensions are conventionally loopy -
# while the real casing of the filename is preserved everywhere else.
function Test-ExtensionMatch {
    param([System.IO.FileInfo]$File)
    foreach ($e in $Extension) {
        if ($e -eq '*' -or $e -ieq 'all') { return $true }
        $want = if ($e.StartsWith('.')) { $e } else { '.' + $e }
        if ($File.Extension -ieq $want) { return $true }
    }
    return $false
}

# Comparison key. Default Dictionary comparer is ordinal, so keys are
# case-sensitive without a custom comparer - the custom-comparer route is what
# broke an earlier version of this toolchain.
function Get-Key {
    param([string]$Value)
    if ($IgnoreCase) { return $Value.ToLowerInvariant() }
    return $Value
}

# Key used for master/destination matching. Exception matching always uses the
# bare filename and never this.
function Get-MatchKey {
    param($Item)
    if ($Structure -eq 'tree') { return Get-Key $Item.RelativePath }
    return Get-Key $Item.Name
}

function Get-Bucket {
    param($Index, [string]$Key)
    if ($Index.ContainsKey($Key)) { return $Index[$Key].ToArray() }
    return @()
}

function Get-ContentCheck {
    param($A, $B)

    if ($A.Size -ne $B.Size) {
        return [PSCustomObject]@{
            Content = 'SizeDiffers'
            Note    = ("{0} vs {1} bytes" -f $A.Size, $B.Size)
        }
    }
    if (-not $Hash) {
        return [PSCustomObject]@{ Content = 'SameSize'; Note = '' }
    }
    try {
        $ha = (Get-FileHash -LiteralPath $A.FullName -Algorithm $HashAlgorithm).Hash
        $hb = (Get-FileHash -LiteralPath $B.FullName -Algorithm $HashAlgorithm).Hash
        if ($ha -ceq $hb) {
            return [PSCustomObject]@{ Content = 'HashSame'; Note = '' }
        }
        return [PSCustomObject]@{
            Content = 'HashDiffers'
            Note    = ("{0} differs" -f $HashAlgorithm)
        }
    }
    catch {
        return [PSCustomObject]@{
            Content = 'HashFailed'
            Note    = $_.Exception.Message
        }
    }
}

function New-ReportRow {
    param(
        [string]$Status,
        $Item,
        [string]$DestinationPath = '',
        $DestinationItem = $null,
        [string]$Content = '',
        [string]$Note = ''
    )
    return [PSCustomObject]@{
        Status               = $Status
        FileName             = $Item.Name
        RelativePath         = $Item.RelativePath
        SourceRoot           = $Item.Root
        SourceFullPath       = $Item.FullName
        SourceSizeBytes      = $Item.Size
        DestinationPath      = $DestinationPath
        DestinationSizeBytes = if ($DestinationItem) { $DestinationItem.Size } else { '' }
        ContentCheck         = $Content
        Note                 = $Note
    }
}

# --- options -----------------------------------------------------------

if ($Flat -and $PreserveStructure) {
    Write-Fail '-Flat and -PreserveStructure are mutually exclusive'
    exit 2
}

$Structure = if ($PreserveStructure) { 'tree' }
             elseif ($Flat) { 'flat' }
             elseif ($Recurse) { 'tree' }
             else { 'flat' }

Write-Line 'Sync-Mp3Directories: starting'
$modeText = if ($Copy -and $HardLink) { 'HARD LINK' }
            elseif ($Copy)            { 'COPY' }
            elseif ($HardLink)        { 'DRY RUN (hard link; nothing will be written)' }
            else                      { 'DRY RUN (nothing will be written)' }
Write-Line ("  Mode      : {0}" -f $modeText)
Write-Line ("  Key       : {0}" -f $Structure)
Write-Line ("  Case      : {0}" -f $(if ($IgnoreCase) { 'insensitive' } else { 'sensitive' }))
Write-Line ("  Extensions: {0}" -f ($Extension -join ', '))
Write-Line ("  CopyLimit : {0}" -f $(if ($CopyLimit -gt 0) { $CopyLimit } else { 'none' }))

# --- resolve paths -----------------------------------------------------

$srcRoots = [System.Collections.Generic.List[string]]::new()
foreach ($p in $PathSource) {
    if (-not (Test-Path -LiteralPath $p -PathType Container)) {
        Write-Fail "source directory not found: $p"
        exit 2
    }
    $r = Normalize-Root (Resolve-Path -LiteralPath $p).ProviderPath
    if (-not $srcRoots.Contains($r)) { [void]$srcRoots.Add($r) }
}
if ($srcRoots.Count -eq 0) {
    Write-Fail 'no usable -PathSource directory supplied'
    exit 2
}

# A destination that exists as a file can never be a sync target.
if ((Test-Path -LiteralPath $PathDestination) -and
    -not (Test-Path -LiteralPath $PathDestination -PathType Container)) {
    Write-Fail "-PathDestination is a file, not a directory: $PathDestination"
    exit 2
}

$dstExists = Test-Path -LiteralPath $PathDestination -PathType Container
try {
    $dstRoot = Get-FullPathSafe -Target $PathDestination -AllowMissing
}
catch {
    Write-Fail $_.Exception.Message
    exit 2
}

# Same directory is circular and blocked. A destination nested inside a source
# is allowed but warned about, with the remedy named: tree keys cannot match
# across two different roots, so a nested destination needs -Flat.
$sep = [System.IO.Path]::DirectorySeparatorChar
foreach ($s in $srcRoots) {
    if ($dstRoot.Equals($s, [System.StringComparison]::OrdinalIgnoreCase)) {
        Write-Fail "-PathDestination is the same directory as -PathSource '$s'; refusing to run"
        exit 2
    }
    $prefix = if ($s.EndsWith($sep)) { $s } else { $s + $sep }
    if ($dstRoot.StartsWith($prefix, [System.StringComparison]::OrdinalIgnoreCase)) {
        Write-Warn "-PathDestination is inside -PathSource '$s'."
        if ($Structure -eq 'tree') {
            Write-Warn 'With -Recurse, tree keys differ between the two roots, so destination'
            Write-Warn 'files will NOT be recognised. Add -Flat, or point -PathSource at a leaf.'
        }
        else {
            Write-Warn 'Files there appear in the master list; they classify as AlreadyInDestination.'
        }
    }
}

Write-Line ("  Source     : {0} directory/ies" -f $srcRoots.Count)
foreach ($s in $srcRoots) { Write-Line ("               {0}" -f $s) }
Write-Line ("  Destination: {0}{1}" -f $dstRoot, $(if ($dstExists) { '' } else { ' (does not exist yet)' }))

# --- inventory ---------------------------------------------------------

# Non-recursive unless -Recurse. This is why -PathSource pointing at a parent
# folder finds nothing when the files live in subdirectories.
function Get-FileInventory {
    param([string]$Root)

    $params = @{ LiteralPath = $Root; File = $true }
    if ($Recurse) { $params.Recurse = $true }

    $localSep = [System.IO.Path]::DirectorySeparatorChar
    $items = [System.Collections.Generic.List[object]]::new()

    foreach ($f in (Get-ChildItem @params)) {
        if (-not (Test-ExtensionMatch -File $f)) { continue }

        # Relative path is the tree key and also what locates a file in the
        # report. Computed by substring because .NET Framework 4.x, which
        # Windows PowerShell 5.1 runs on, has no Path.GetRelativePath.
        $rel = $f.Name
        if ($f.FullName.Length -gt $Root.Length) {
            $rel = $f.FullName.Substring($Root.Length).TrimStart($localSep, '/')
        }
        [void]$items.Add([PSCustomObject]@{
            Root         = $Root
            Name         = $f.Name
            RelativePath = $rel
            FullName     = $f.FullName
            Size         = [int64]$f.Length
        })
    }
    return $items.ToArray()
}

try {
    $master = [System.Collections.Generic.List[object]]::new()
    foreach ($s in $srcRoots) {
        foreach ($i in (Get-FileInventory -Root $s)) { [void]$master.Add($i) }
    }
}
catch {
    Write-Fail "source enumeration failed: $($_.Exception.Message)"
    exit 2
}

Write-Line ("  Master     : {0} candidate file(s){1}" -f $master.Count,
    $(if ($Recurse) { '' } else { ' (top level only - add -Recurse to descend)' }))

if ($master.Count -eq 0) {
    Write-Fail 'no matching files found under -PathSource'
    exit 2
}

# Exception filenames. Keyed on filename only, by requirement: the list says
# "this name is already handled elsewhere", not "this path is".
$excKeys = [System.Collections.Generic.Dictionary[string, object]]::new()
$excInputs = 0

foreach ($e in $PathExceptions) {
    if (-not (Test-Path -LiteralPath $e)) {
        Write-Fail "exception path not found: $e"
        exit 2
    }

    if (Test-Path -LiteralPath $e -PathType Leaf) {
        $excInputs++
        $leaf = Get-Item -LiteralPath $e
        # The key must be resolved before indexing: '[Get-Key $x]' is a parse
        # error, because a bare command is not a valid index expression.
        $k = Get-Key $leaf.Name
        if (-not $excKeys.ContainsKey($k)) { $excKeys[$k] = $leaf.Name }
        continue
    }

    $excRoot = Normalize-Root (Resolve-Path -LiteralPath $e).ProviderPath
    foreach ($f in (Get-FileInventory -Root $excRoot)) {
        $k = Get-Key $f.Name
        if (-not $excKeys.ContainsKey($k)) { $excKeys[$k] = $f.Name }
    }
    $excInputs++
}
Write-Line ("  Exceptions : {0} name(s) from {1} input(s)" -f $excKeys.Count, $excInputs)

# Destination index. Stores items, not just keys, because casing and size are
# needed to describe a match.
$dstIndex = [System.Collections.Generic.Dictionary[string, object]]::new()
if ($dstExists) {
    try {
        foreach ($i in (Get-FileInventory -Root $dstRoot)) {
            $k = Get-MatchKey $i
            if (-not $dstIndex.ContainsKey($k)) {
                $dstIndex[$k] = [System.Collections.Generic.List[object]]::new()
            }
            [void]$dstIndex[$k].Add($i)
        }
    }
    catch {
        Write-Fail "destination enumeration failed: $($_.Exception.Message)"
        exit 2
    }
}

$dstCount = 0
foreach ($bucket in $dstIndex.Values) { $dstCount += $bucket.Count }
Write-Line ("  In dest    : {0} file(s)" -f $dstCount)

# Case-insensitive lookup, built once and only consulted in case-sensitive mode
# to catch near-misses that would otherwise look like "safe to copy".
$dstLower = [System.Collections.Generic.Dictionary[string, object]]::new()
$excLower = [System.Collections.Generic.Dictionary[string, object]]::new()
if (-not $IgnoreCase) {
    foreach ($k in $excKeys.Keys) {
        $lk = $k.ToLowerInvariant()
        if (-not $excLower.ContainsKey($lk)) { $excLower[$lk] = $excKeys[$k] }
    }
    foreach ($k in $dstIndex.Keys) {
        $lk = $k.ToLowerInvariant()
        if (-not $dstLower.ContainsKey($lk)) { $dstLower[$lk] = $k }
    }
}

# --- classify ----------------------------------------------------------

$rows = [System.Collections.Generic.List[object]]::new()

function Get-PlannedDestination {
    param($Item)
    if ($Structure -eq 'tree') {
        return (Join-Path -Path $dstRoot -ChildPath $Item.RelativePath)
    }
    return (Join-Path -Path $dstRoot -ChildPath $Item.Name)
}

try {
    # Group by match key first: a key shared by two source files cannot be
    # resolved by copying one of them, so the collision is reported instead of
    # guessed at.
    $byKey = [System.Collections.Generic.Dictionary[string, object]]::new()
    foreach ($m in $master) {
        $k = Get-MatchKey $m
        if (-not $byKey.ContainsKey($k)) {
            $byKey[$k] = [System.Collections.Generic.List[object]]::new()
        }
        [void]$byKey[$k].Add($m)
    }

    foreach ($m in $master) {
        # Exclusions first: a name handled elsewhere is out of scope before any
        # destination reasoning applies.
        $excKey = Get-Key $m.Name
        if ($excKeys.ContainsKey($excKey)) {
            [void]$rows.Add((New-ReportRow -Status 'ExcludedByException' -Item $m `
                -Note ("already handled: '{0}'" -f $excKeys[$excKey])))
            continue
        }

        if (-not $IgnoreCase) {
            $mLower = $m.Name.ToLowerInvariant()
            if ($excLower.ContainsKey($mLower)) {
                [void]$rows.Add((New-ReportRow -Status 'CaseMismatchInException' -Item $m `
                    -Note ("excluded name differs only in casing: '{0}' vs '{1}'" -f
                           $m.Name, $excLower[$mLower])))
                continue
            }
        }

        $key = Get-MatchKey $m
        $group = @(Get-Bucket -Index $byKey -Key $key)
        if ($group.Count -gt 1) {
            [void]$rows.Add((New-ReportRow -Status 'SkippedCollision' -Item $m `
                -Note ("{0} source file(s) share the key '{1}'; resolve manually" -f $group.Count, $key)))
            continue
        }

        if ($dstIndex.ContainsKey($key)) {
            $bucket = @(Get-Bucket -Index $dstIndex -Key $key)

            if ($bucket.Count -gt 1) {
                [void]$rows.Add((New-ReportRow -Status 'DuplicateInDestination' -Item $m `
                    -DestinationPath $bucket[0].FullName `
                    -Note ("{0} destination file(s) share the key '{1}'; ambiguous" -f $bucket.Count, $key)))
                continue
            }

            $d = $bucket[0]
            $ci = Get-ContentCheck -A $m -B $d
            [void]$rows.Add((New-ReportRow -Status 'AlreadyInDestination' -Item $m `
                -DestinationPath $d.FullName -DestinationItem $d `
                -Content $ci.Content -Note $ci.Note))
            continue
        }

        if (-not $IgnoreCase -and $dstLower.ContainsKey($key.ToLowerInvariant())) {
            $nearKey = $dstLower[$key.ToLowerInvariant()]
            $near = @(Get-Bucket -Index $dstIndex -Key $nearKey)
            $nearPath = if ($near.Count -gt 0) { $near[0].FullName } else { '' }
            $nearName = if ($near.Count -gt 0) { $near[0].Name } else { $nearKey }
            [void]$rows.Add((New-ReportRow -Status 'CaseMismatchInDestination' -Item $m `
                -DestinationPath $nearPath `
                -Note ("destination has '{0}'; copying would overwrite it on Windows and desynchronise the R2 key" -f $nearName)))
            continue
        }

        [void]$rows.Add((New-ReportRow -Status 'WouldCopy' -Item $m `
            -DestinationPath (Get-PlannedDestination -Item $m) `
            -Note $(if ($Copy) { '' } else { 'dry run' })))
    }
}
catch {
    Write-Fail ("classification failed: {0}" -f $_.Exception.Message)
    Write-Fail $_.InvocationInfo.PositionMessage
    exit 3
}

# Every master entry produces exactly one row. If that does not hold, the
# classification is incomplete and the report must not be trusted.
if ($rows.Count -ne $master.Count) {
    Write-Fail ("internal error: {0} row(s) for {1} master file(s)" -f $rows.Count, $master.Count)
    exit 3
}

# --- apply the copy limit ----------------------------------------------

# Selection is sorted, not enumeration-ordered, so the same input always yields
# the same N files. Everything past the limit becomes Deferred: still absent
# from the destination, so the next run picks it up with no state to carry.
$candidates = @($rows | Where-Object { $_.Status -eq 'WouldCopy' } |
    Sort-Object @{ Expression = { $_.RelativePath } }, @{ Expression = { $_.FileName } })

$selected = @()
if ($CopyLimit -gt 0 -and $candidates.Count -gt $CopyLimit) {
    $selected = @($candidates[0..($CopyLimit - 1)])
    foreach ($r in @($candidates[$CopyLimit..($candidates.Count - 1)])) {
        $r.Status = 'Deferred'
        $r.Note = ("copy limit {0} reached; re-run to continue" -f $CopyLimit)
    }
}
else {
    $selected = $candidates
}

if ($CopyLimit -gt 0) {
    Write-Line ("  Selected   : {0} of {1} survivor(s) via -CopyLimit" -f
        $selected.Count, $candidates.Count)
}

# --- copy --------------------------------------------------------------

if ($Copy) {
    $pending = @($selected)

    if ($pending.Count -gt 0) {
        if (-not (Test-Path -LiteralPath $dstRoot -PathType Container)) {
            try {
                New-Item -ItemType Directory -Path $dstRoot -Force | Out-Null
                Write-Line ("  Created destination: {0}" -f $dstRoot)
            }
            catch {
                Write-Fail "could not create ${dstRoot}: $($_.Exception.Message)"
                exit 2
            }
        }

        Write-Line ''
        Write-Line ("{0} {1} file(s)..." -f $(if ($HardLink) { 'Hard-linking' } else { 'Copying' }), $pending.Count)

        $n = 0
        $step = [Math]::Max(1, [int][Math]::Ceiling($pending.Count / 10))
        $okStatus   = if ($HardLink) { 'Linked' } else { 'Copied' }
        $failStatus = if ($HardLink) { 'LinkFailed' } else { 'CopyFailed' }
        $opWord     = if ($HardLink) { 'link' } else { 'copy' }

        foreach ($row in $pending) {
            $n++

            try {
                $target = $row.DestinationPath
                $targetDir = [System.IO.Path]::GetDirectoryName($target)
                if ($targetDir -and -not (Test-Path -LiteralPath $targetDir -PathType Container)) {
                    New-Item -ItemType Directory -Path $targetDir -Force | Out-Null
                }

                if ($HardLink) {
                    New-Item -ItemType HardLink -Path $target -Value $row.SourceFullPath | Out-Null
                }
                else {
                    Copy-Item -LiteralPath $row.SourceFullPath -Destination $target -Force
                }

                # Verify against the source rather than trusting the operation.
                $copied = Get-Item -LiteralPath $target
                $check = ''
                if ([int64]$copied.Length -ne [int64]$row.SourceSizeBytes) {
                    $check = "size mismatch after $opWord ({0} vs {1} bytes)" -f $copied.Length, $row.SourceSizeBytes
                }
                elseif ($Hash) {
                    $hSrc = (Get-FileHash -LiteralPath $row.SourceFullPath -Algorithm $HashAlgorithm).Hash
                    $hDst = (Get-FileHash -LiteralPath $target -Algorithm $HashAlgorithm).Hash
                    if ($hSrc -cne $hDst) { $check = "$HashAlgorithm mismatch after $opWord" }
                }

                if ($check) {
                    $row.Status = $failStatus
                    $row.Note = $check
                    $row.DestinationSizeBytes = [int64]$copied.Length
                }
                else {
                    $row.Status = $okStatus
                    $row.DestinationSizeBytes = [int64]$copied.Length
                    $row.Note = if ($HardLink) { 'hard link to master' } else { '' }
                }
            }
            catch {
                $row.Status = $failStatus
                $row.Note = $_.Exception.Message
            }

            if ($n % $step -eq 0 -or $n -eq $pending.Count) {
                Write-Line ("  {0,4}/{1}  {2}  [{3}]" -f $n, $pending.Count, $row.FileName, $row.Status)
            }
        }
    }
    else {
        Write-Line 'Nothing to copy.'
    }
}

# --- sort --------------------------------------------------------------

$statusRank = [ordered]@{
    'CaseMismatchInDestination' = 1
    'CaseMismatchInException'   = 2
    'SkippedCollision'          = 3
    'DuplicateInDestination'    = 4
    'CopyFailed'                = 5
    'LinkFailed'                = 6
    'WouldCopy'                 = 7
    'Copied'                    = 8
    'Linked'                    = 9
    'Deferred'                  = 10
    'AlreadyInDestination'      = 11
    'ExcludedByException'       = 12
}

function Get-Rank {
    param([string]$Status)
    $r = $statusRank[$Status]
    if ($null -eq $r) { return 99 }
    return $r
}

$final = @($rows | Sort-Object `
    @{ Expression = { Get-Rank $_.Status } },
    @{ Expression = { if ($_.ContentCheck -in 'SizeDiffers', 'HashDiffers', 'HashFailed') { 0 } else { 1 } } },
    @{ Expression = { $_.FileName } })

# --- self-check --------------------------------------------------------

$blank = @($final | Where-Object { [string]::IsNullOrWhiteSpace($_.FileName) })
if ($blank.Count -gt 0) {
    Write-Fail ("internal error: {0} row(s) have no filename; refusing to write the report" -f $blank.Count)
    exit 3
}

# --- export -------------------------------------------------------------

$dstReady = Test-Path -LiteralPath $dstRoot -PathType Container
$outDir = if ($OutputDir) { $OutputDir }
          elseif ([System.IO.Path]::IsPathRooted($OutputFile)) { [System.IO.Path]::GetDirectoryName($OutputFile) }
          elseif ($dstReady) { Join-Path -Path $dstRoot -ChildPath 'out' }
          else { $srcRoots[0] }

if (-not (Test-Path -LiteralPath $outDir -PathType Container)) {
    if ($dstReady -and -not $OutputDir -and -not [System.IO.Path]::IsPathRooted($OutputFile)) {
        New-Item -ItemType Directory -Path $outDir -Force | Out-Null
    }
    else {
        Write-Fail "output directory not found: $outDir"
        exit 2
    }
}

$outPath = if ([System.IO.Path]::IsPathRooted($OutputFile)) { $OutputFile }
           else { Join-Path -Path $outDir -ChildPath $OutputFile }

try {
    $csv = @($final | ConvertTo-Csv -NoTypeInformation -Delimiter ',')
    $enc = New-Object System.Text.UTF8Encoding($true)
    [System.IO.File]::WriteAllLines($outPath, [string[]]$csv, $enc)
}
catch {
    Write-Fail "could not write ${outPath}: $($_.Exception.Message)"
    exit 2
}

# --- summarise ---------------------------------------------------------

Write-Line ''
Write-Line '--- SUMMARY ---'
foreach ($g in ($final | Group-Object Status | Sort-Object { Get-Rank $_.Name })) {
    Write-Line ("  {0,-26} {1}" -f $g.Name, $g.Count)
}

$stale = @($final | Where-Object {
    $_.Status -eq 'AlreadyInDestination' -and
    $_.ContentCheck -in 'SizeDiffers', 'HashDiffers', 'HashFailed'
})
if ($stale.Count -gt 0) {
    Write-Line ("  {0,-26} {1}" -f 'DestinationContentDiffers', $stale.Count)
}

Write-Line ("  {0,-26} {1}" -f 'Report', $outPath)
Write-Line ("  {0,-26} {1}" -f 'Total rows', $final.Count)

$problemStatuses = @('CaseMismatchInDestination', 'CaseMismatchInException',
                     'SkippedCollision', 'DuplicateInDestination')
$problems = @($final | Where-Object { $problemStatuses -contains $_.Status }).Count + $stale.Count
$failed    = @($final | Where-Object { $_.Status -in 'CopyFailed', 'LinkFailed' }).Count
$copiedNow = @($final | Where-Object { $_.Status -in 'Copied', 'Linked' }).Count
$wouldNow  = @($final | Where-Object { $_.Status -eq 'WouldCopy' }).Count
$deferredCount = @($final | Where-Object { $_.Status -eq 'Deferred' }).Count
$verb      = if ($HardLink) { 'linked' } else { 'copied' }
$failNoun  = if ($HardLink) { 'link' } else { 'copy' }

Write-Line ''
if ($failed -gt 0) {
    $msg = "DONE: {0} {1} failure(s); {2} problem(s) for review" -f $failed, $failNoun, $problems
    if ($deferredCount -gt 0) { $msg += ("; {0} deferred by -CopyLimit" -f $deferredCount) }
    Write-Line $msg
    exit 4
}
if (-not $Copy) {
    if ($wouldNow -gt 0 -or $deferredCount -gt 0) {
        Write-Line ("DRY RUN: {0} file(s) would be {1}; {2} deferred; {3} problem(s) for review" -f
            $wouldNow, $verb, $deferredCount, $problems)
        Write-Line 'Re-run with -Copy to execute.'
        exit 1
    }
    Write-Line ("DRY RUN: nothing to process; {0} problem(s) for review" -f $problems)
    exit $(if ($problems -gt 0) { 1 } else { 0 })
}
if ($problems -gt 0) {
    $msg = "DONE: {0} file(s) {1}; {2} problem(s) require a decision" -f $copiedNow, $verb, $problems
    if ($deferredCount -gt 0) { $msg += ("; {0} deferred by -CopyLimit" -f $deferredCount) }
    Write-Line $msg
    exit 1
}
if ($deferredCount -gt 0) {
    Write-Line ("DONE: {0} file(s) {1}; {2} deferred by -CopyLimit - re-run to continue" -f
        $copiedNow, $verb, $deferredCount)
    exit 1
}
Write-Line ("DONE: destination is up to date ({0} file(s) {1})" -f $copiedNow, $verb)
exit 0
