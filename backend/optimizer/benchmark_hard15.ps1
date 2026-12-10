param(
    [ValidateRange(1,50)][int[]]$Indices = (1..15),
    [switch]$Bounded50,
    [switch]$HistoricalFixedDayQuality,
    [ValidateSet('legacy','peak','peak-overload')][string]$Profile = 'legacy',
    [ValidateSet(0,1)][int]$Packing = 1,
    [ValidateSet(20,30,60,120)][int]$BudgetSeconds = 20,
    [ValidateSet(0,20,60,120)][int]$ResearchBudgetSeconds = 0,
    [ValidateSet(0,1024,2048)][int]$ResearchMemoryMiB = 0,
    [ValidateSet(0,1)][int]$ShortTrial = 0,
    [ValidateSet(0,1)][int]$ExtraCount = 0,
    [ValidateSet(0,1)][int]$LinkedSearch = 0,
    [ValidateSet(0,1)][int]$ResidualComfort = 0,
    [ValidateSet(0,1)][int]$ExactCover = 0,
    [ValidateSet(0,1)][int]$ExactGrid = 0,
    [ValidateSet(0,1)][int]$SegmentDateTime = 0,
    [ValidateSet(0,1)][int]$SegmentActivate = 0,
    [ValidateSet(0,1)][int]$SegmentCompulsory = 0,
    [ValidateSet(0,1,2)][int]$SegmentReuse = 0,
    [ValidateSet(2,3,4)][int]$SegmentWorkers = 4,
    [ValidateSet(0,1)][int]$SegmentAdaptiveWorkers = 0,
    [ValidateSet(0,1)][int]$SegmentPartial = 0,
    [ValidateSet(0,1)][int]$SegmentMaxPartial = 0,
    [ValidateSet(0,1)][int]$SegmentPartialTarget = 0,
    [ValidateSet(0,1)][int]$SegmentPartialCountTarget = 0,
    [ValidateSet(0,1)][int]$SegmentCountProbe = 0,
    [ValidateSet(0,1)][int]$SegmentTrace = 0,
    [ValidateSet(0,1)][int]$SegmentFairTiebreak = 0,
    [ValidateSet(0,1)][int]$SegmentCheckpoint = 0,
    [ValidateSet(0,1,2)][int]$SegmentMemory = 0,
    [ValidateSet(0,1)][int]$SegmentProfile = 0,
    [ValidateRange(1,2147483647)][int]$SegmentSeed = 1,
    [ValidateSet(0,1)][int]$WindowRepair = 0,
    [ValidateSet(0,1)][int]$WindowRepairNeighbors = 0,
    [ValidateSet(0,1)][int]$AdaptiveRefinement = 0,
    [ValidateSet('release','release-quick','release-lp','combined')][string]$OverloadPortfolio = 'release',
    [ValidateSet('off','control','release','quick','lp-lite','release-quick','release-lp','quick-lp','combined')][string]$SegmentPortfolio = 'off',
    [ValidateSet(0,1)][int]$SegmentFixed = 0,
    [ValidateSet(0,1)][int]$SegmentLinkedFixed = 0,
    [ValidateSet(0,1)][int]$FixedNearFull = 0,
    [ValidateSet(0,1)][int]$LinkedProtected = 0,
    [ValidateSet(0,1,2,3,4)][int]$NearFull = 0,
    [ValidateSet(0,1)][int]$DayQuality = 0,
    [ValidateSet(0,1)][int]$FixedDayQuality = 0,
    [ValidateSet(0,1)][int]$FinalComfort = 0,
    [ValidateSet(0,1)][int]$Independent = 0,
    [ValidateSet(0,1,2)][int]$HybridExact = 0,
    [ValidateSet(2,3,4)][int]$HybridWorkers = 4,
    [string]$RunName = 'hard15_v16_first',
    [string]$BuildStagingRoot = '',
    [switch]$PreflightOnly
)

$ErrorActionPreference = 'Stop'
if ($Profile -eq 'peak') {
    # PEAK is the named, frozen historical v16-best-count profile. Only an
    # explicit Bounded50 synthetic research budget extends the 20s deadline;
    # all model/profile settings and normal defaults remain unchanged.
    $Packing = 1
    $BudgetSeconds = if ($ResearchBudgetSeconds -ne 0) { $ResearchBudgetSeconds } else { 20 }
    $ShortTrial = 1
    $ExtraCount = 1
    $LinkedSearch = 0
    $ResidualComfort = 1
    $ExactCover = 0
    $ExactGrid = 0
    $SegmentDateTime = 1
    $SegmentActivate = 1
    $SegmentCompulsory = 1
    $SegmentReuse = 2
    $SegmentWorkers = 4
    $SegmentAdaptiveWorkers = 0
    $SegmentPartial = 1
    $SegmentMaxPartial = 0
    $SegmentPartialTarget = 0
    $SegmentPartialCountTarget = 0
    $SegmentCheckpoint = 1
    $SegmentMemory = 2
    $SegmentProfile = 1
    $SegmentPortfolio = 'off'
    $SegmentFixed = 1
    $SegmentLinkedFixed = 1
    $FixedNearFull = 1
    $NearFull = 2
    $DayQuality = 1
    $FixedDayQuality = 1
    $FinalComfort = 0
    $HybridExact = 0
    if ($Bounded50) { $HistoricalFixedDayQuality = $true }
}
elseif ($Profile -eq 'peak-overload') {
    if (!$Bounded50) { throw 'PEAK-OVERLOAD is an isolated Bounded50 profile; pass -Bounded50' }
    if (@($Indices | Where-Object { $_ -le 25 }).Count -gt 0) { throw 'PEAK-OVERLOAD requires only Bounded50 overload indices 26..50' }
    # Companion to PEAK for overprescribed courses. Keep the full-feasibility
    # PEAK profile untouched; MaxPartial adds cardinality-first search and
    # patient coverage as a secondary objective for partial schedules.
    $Packing = 1
    $BudgetSeconds = if ($ResearchBudgetSeconds -ne 0) { $ResearchBudgetSeconds } else { 20 }
    $ShortTrial = 1
    $ExtraCount = 1
    $LinkedSearch = 0
    $ResidualComfort = 1
    $ExactCover = 0
    $ExactGrid = 0
    $SegmentDateTime = 1
    $SegmentActivate = 1
    $SegmentCompulsory = 1
    $SegmentReuse = 2
    $SegmentWorkers = 4
    $SegmentAdaptiveWorkers = 0
    $SegmentPartial = 1
    $SegmentMaxPartial = 1
    # Preserve explicit opt-in target modes for isolated overload trials.
    # Both parameters default to zero; PEAK remains frozen above.
    $SegmentCheckpoint = 1
    $SegmentMemory = 2
    $SegmentProfile = 1
    $SegmentPortfolio = $OverloadPortfolio
    $SegmentFixed = 1
    $SegmentLinkedFixed = 1
    $FixedNearFull = 1
    $NearFull = 2
    $DayQuality = 1
    $FixedDayQuality = 1
    $FinalComfort = 0
    $HybridExact = 0
    $HistoricalFixedDayQuality = $false
}
if ($ResearchBudgetSeconds -ne 0 -and (!$Bounded50 -or $Profile -notin @('peak','peak-overload'))) { throw 'ResearchBudgetSeconds requires an isolated Bounded50 PEAK or PEAK-OVERLOAD profile' }
if ($ResearchMemoryMiB -ne 0 -and $ResearchBudgetSeconds -eq 0) { throw 'ResearchMemoryMiB requires ResearchBudgetSeconds opt-in' }
if (!$Bounded50 -and @($Indices | Where-Object {$_ -gt 15 }).Count -gt 0) { throw 'Original suites require indices 1..15' }
$boundedReleaseProfile = $SegmentPortfolio -in @('release','release-quick','release-lp','combined') -and $SegmentAdaptiveWorkers -eq 0
$boundedAdaptiveProfile = $SegmentPortfolio -eq 'off' -and $SegmentAdaptiveWorkers -eq 1
$boundedReducedProfile = $SegmentPortfolio -eq 'off' -and $SegmentAdaptiveWorkers -eq 0 -and $SegmentWorkers -eq 3
if ($Bounded50 -and ($Independent -ne 0 -or $LinkedProtected -ne 0 -or $ShortTrial -ne 1 -or (!(($boundedReleaseProfile -or $boundedAdaptiveProfile -or $boundedReducedProfile) -or $HistoricalFixedDayQuality)) -or $FinalComfort -ne 0 -or ($SegmentWorkers -ne 4 -and !$boundedReducedProfile) -or ($BudgetSeconds -ne 20 -and $BudgetSeconds -ne $ResearchBudgetSeconds))) { throw 'Bounded50 requires 20s or an isolated research budget via ResearchBudgetSeconds' }
if ($HistoricalFixedDayQuality -and (!$Bounded50 -or $SegmentPortfolio -ne 'off' -or $SegmentMaxPartial -ne 0 -or $SegmentPartialTarget -ne 0 -or $SegmentPartialCountTarget -ne 0 -or $SegmentAdaptiveWorkers -ne 0 -or $HybridExact -ne 0 -or $SegmentMemory -ne 2 -or $SegmentReuse -ne 2 -or $SegmentActivate -ne 1 -or $SegmentCompulsory -ne 1 -or $SegmentPartial -ne 1 -or $SegmentCheckpoint -ne 1 -or $SegmentFixed -ne 1 -or $SegmentLinkedFixed -ne 1 -or $FixedNearFull -ne 1 -or $NearFull -ne 2 -or $DayQuality -ne 1 -or $FixedDayQuality -ne 1 -or $ExtraCount -ne 1 -or $ResidualComfort -ne 1 -or $SegmentProfile -ne 1 -or $Packing -ne 1 -or $LinkedSearch -ne 0 -or $ExactCover -ne 0 -or $ExactGrid -ne 0)) { throw 'HistoricalFixedDayQuality requires the original recorded configuration with no later experimental modes' }
if ($SegmentMaxPartial -eq 1 -and (!$Bounded50 -or (!(($boundedReleaseProfile) -or ($boundedAdaptiveProfile) -or ($boundedReducedProfile))) -or $SegmentPartial -ne 1 -or $SegmentCheckpoint -ne 1)) { throw 'SegmentMaxPartial requires Bounded50 ReleaseRound, adaptive-worker or three-worker profile with partial recovery and checkpoint' }
if ($boundedAdaptiveProfile -and ($SegmentMaxPartial -ne 1 -or $SegmentPartialTarget -ne 0 -or $SegmentPartialCountTarget -ne 0 -or $SegmentPartial -ne 1 -or $SegmentCheckpoint -ne 1 -or $SegmentMemory -ne 2 -or $SegmentReuse -ne 2 -or $SegmentProfile -ne 1 -or $HybridExact -ne 0)) { throw 'Adaptive-worker Bounded50 profile is isolated to MaxPartial without target-first modes' }
if ($boundedReducedProfile -and ($SegmentMaxPartial -ne 1 -or $SegmentPartialTarget -ne 0 -or $SegmentPartialCountTarget -ne 0 -or $SegmentPartial -ne 1 -or $SegmentCheckpoint -ne 1 -or $SegmentMemory -ne 2 -or $SegmentReuse -ne 2 -or $SegmentProfile -ne 1 -or $HybridExact -ne 0)) { throw 'Three-worker Bounded50 profile is isolated to MaxPartial without target-first modes' }
if ($SegmentPartialTarget -eq 1 -and $SegmentMaxPartial -ne 1) { throw 'SegmentPartialTarget requires SegmentMaxPartial' }
if ($SegmentPartialCountTarget -eq 1 -and $SegmentMaxPartial -ne 1) { throw 'SegmentPartialCountTarget requires SegmentMaxPartial' }
if ($SegmentPartialTarget -eq 1 -and $SegmentPartialCountTarget -eq 1) { throw 'Choose either SegmentPartialTarget or SegmentPartialCountTarget' }
if ($SegmentCountProbe -eq 1 -and ($Profile -ne 'peak-overload' -or !$Bounded50 -or $SegmentPartialCountTarget -ne 1 -or $ShortTrial -ne 1)) { throw 'SegmentCountProbe requires isolated Bounded50 PEAK-OVERLOAD with SegmentPartialCountTarget=1' }
if ($SegmentTrace -eq 1 -and $SegmentCountProbe -ne 1) { throw 'SegmentTrace requires SegmentCountProbe=1' }
if ($SegmentFairTiebreak -eq 1 -and $SegmentCountProbe -ne 1) { throw 'SegmentFairTiebreak requires SegmentCountProbe=1' }
if ($ShortTrial -eq 1 -and (($BudgetSeconds -ne 20 -and $BudgetSeconds -ne $ResearchBudgetSeconds) -or $SegmentDateTime -ne 1)) { throw 'ShortTrial requires 20s or explicitly opted-in Bounded50 research budget and SegmentDateTime=1' }
if ($WindowRepairNeighbors -eq 1 -and ($WindowRepair -ne 1 -or $ShortTrial -ne 1)) { throw 'WindowRepairNeighbors requires opt-in WindowRepair and ShortTrial' }
if ($LinkedProtected -eq 1 -and ($Independent -eq 1 -or @($Indices | Where-Object {$_ -gt 9}).Count -gt 0)) { throw 'LinkedProtected requires indices 1..9 and Independent=0' }
if ($SegmentLinkedFixed -eq 1 -and $SegmentFixed -ne 1) { throw 'SegmentLinkedFixed requires SegmentFixed=1' }
if ($FixedNearFull -eq 1 -and ($ShortTrial -ne 1 -or $SegmentLinkedFixed -ne 1 -or $NearFull -ne 2)) { throw 'FixedNearFull requires ShortTrial=1, SegmentLinkedFixed=1, NearFull=2' }
if ($FixedDayQuality -eq 1 -and ($ShortTrial -ne 1 -or $SegmentLinkedFixed -ne 1 -or $DayQuality -ne 1)) { throw 'FixedDayQuality requires ShortTrial=1, SegmentLinkedFixed=1, DayQuality=1' }
if ($FinalComfort -eq 1 -and ($ShortTrial -ne 1 -or $SegmentPortfolio -ne 'release' -or $DayQuality -ne 1 -or $FixedDayQuality -ne 1)) { throw 'FinalComfort requires the isolated release short trial with day quality' }
if ($SegmentAdaptiveWorkers -eq 1 -and ($ShortTrial -ne 1 -or $SegmentMemory -ne 2 -or $SegmentWorkers -ne 4 -or $HybridExact -ne 0 -or $SegmentProfile -ne 1)) { throw 'SegmentAdaptiveWorkers requires ShortTrial=1, SegmentMemory=2, SegmentWorkers=4, HybridExact=0, SegmentProfile=1' }
if ($SegmentPortfolio -ne 'off' -and ($ShortTrial -ne 1 -or $SegmentMemory -ne 2 -or $SegmentWorkers -ne 4 -or $SegmentReuse -ne 2 -or $HybridExact -ne 0 -or $SegmentProfile -ne 1 -or $SegmentAdaptiveWorkers -ne 0)) { throw 'SegmentPortfolio requires four-worker isolated short trial with memory=2, reuse=2 and profile=1' }
if ($RunName -notmatch '^[A-Za-z0-9_-]+$') { throw 'Unsafe RunName' }
if ($Indices.Count -eq 0) { throw 'No user scenarios selected' }
$backend = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$optimizer = (Resolve-Path $PSScriptRoot).Path
$root = Join-Path $optimizer 'hard15_results'
$output = Join-Path $root $RunName
$containerMemoryMiB = if ($ResearchMemoryMiB -gt 0) { $ResearchMemoryMiB } else { 512 }

# Keep the final test binary on the same external drive as Go's configured
# temporary build directory when available. Results always stay in the repo.
$goSettings = & go env -json GOCACHE GOTMPDIR GOMODCACHE
if ($LASTEXITCODE -ne 0) { throw 'Cannot resolve Go build paths' }
$goPaths = ($goSettings -join "`n") | ConvertFrom-Json
if (-not $BuildStagingRoot) {
    $BuildStagingRoot = if ($goPaths.GOTMPDIR) { Join-Path $goPaths.GOTMPDIR 'hard15-staging' } else { $backend }
}
if ($BuildStagingRoot -notmatch '^[A-Za-z]:[\\/]') { throw 'BuildStagingRoot must be an absolute local drive path' }
$BuildStagingRoot = [IO.Path]::GetFullPath($BuildStagingRoot)
$temporary = Join-Path $BuildStagingRoot ('.tmp-hard15-' + $RunName)

function Assert-FreeSpace([string]$Path, [long]$Minimum, [string]$Purpose) {
    if ($Path -notmatch '^[A-Za-z]:[\\/]') { throw "Cannot check local disk for ${Purpose}: $Path" }
    $drive = New-Object System.IO.DriveInfo ([IO.Path]::GetPathRoot($Path))
    if (-not $drive.IsReady -or $drive.AvailableFreeSpace -lt $Minimum) {
        throw ("Insufficient free space for {0} on {1}: need {2:N1} GiB, available {3:N2} GiB" -f $Purpose,$drive.Name,($Minimum/1GB),($drive.AvailableFreeSpace/1GB))
    }
}
function Assert-BenchmarkSpace {
    Assert-FreeSpace ($env:SystemDrive + '\') 5GB 'Windows system reserve'
    Assert-FreeSpace $output 1GB 'benchmark results'
    Assert-FreeSpace $BuildStagingRoot 4GB 'benchmark staging'
    Assert-FreeSpace $goPaths.GOCACHE 4GB 'Go build cache'
    $goTemp = if ($goPaths.GOTMPDIR) { $goPaths.GOTMPDIR } else { [IO.Path]::GetTempPath() }
    Assert-FreeSpace $goTemp 4GB 'Go temporary files'
    Assert-FreeSpace $goPaths.GOMODCACHE 1GB 'Go module cache'
}
Write-Output "BUILD_STAGING $temporary"
Write-Output "RESULTS $output"
Assert-BenchmarkSpace
if (Test-Path -LiteralPath $output) { throw "Results already exist: $output" }
if (Test-Path -LiteralPath $temporary) { throw "Build directory already exists: $temporary" }
if ($PreflightOnly) { Write-Output 'PREFLIGHT_PASS'; return }
if (-not (Test-Path -LiteralPath $root)) { New-Item -ItemType Directory -Path $root | Out-Null }
if (-not (Test-Path -LiteralPath $BuildStagingRoot)) { New-Item -ItemType Directory -Path $BuildStagingRoot | Out-Null }
$stagingItem = Get-Item -LiteralPath $BuildStagingRoot
if (-not $stagingItem.PSIsContainer -or ($stagingItem.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Build staging root must be a regular directory' }
New-Item -ItemType Directory -Path $output | Out-Null
New-Item -ItemType Directory -Path $temporary | Out-Null
$savedGOOS = $env:GOOS
$savedGOARCH = $env:GOARCH
$savedCGO = $env:CGO_ENABLED
$rows = New-Object System.Collections.Generic.List[object]
$failures = New-Object System.Collections.Generic.List[string]
try {
    Push-Location $backend
    try {
        $env:GOOS = 'linux'
        $env:GOARCH = 'amd64'
        $env:CGO_ENABLED = '0'
        $binary = Join-Path $temporary 'planted15-benchmark'
        & go test -c -o $binary ./cmd/api
        if ($LASTEXITCODE -ne 0) { throw 'Cannot build Go scenario tests for Linux' }
    }
    finally {
        $env:GOOS = $savedGOOS
        $env:GOARCH = $savedGOARCH
        $env:CGO_ENABLED = $savedCGO
        Pop-Location
    }

    @{
        runName = $RunName
        profile = if ($Profile -eq 'peak') { 'PEAK' } elseif ($Profile -eq 'peak-overload') { 'PEAK-OVERLOAD' } else { 'legacy' }
        mode = if ($Bounded50) { 'Bounded50 exact cardinality targets, blind synthetic input, no database' } else { 'hard constructively proven fully feasible synthetic courses, no database' }
        bounded50 = [bool]$Bounded50
        historicalFixedDayQuality = [bool]$HistoricalFixedDayQuality
        solver = 'adaptive'
        preset = 'v16-best-count'
        indices = $Indices
        packing = $Packing
        timeUnitMinutes = 10
        previewBudgetSeconds = $BudgetSeconds
        researchBudgetSeconds = $ResearchBudgetSeconds
        researchMemoryMiB = $ResearchMemoryMiB
        shortTrial = $ShortTrial
        extraCount = $ExtraCount
        linkedSearch = $LinkedSearch
        residualComfort = $ResidualComfort
        exactCover = $ExactCover
        exactGrid = $ExactGrid
        segmentDateTime = $SegmentDateTime
        segmentActivate = $SegmentActivate
        segmentCompulsory = $SegmentCompulsory
        segmentReuse = $SegmentReuse
        segmentWorkers = $SegmentWorkers
        segmentAdaptiveWorkers = $SegmentAdaptiveWorkers
        segmentPartial = $SegmentPartial
        segmentMaxPartial = $SegmentMaxPartial
        segmentPartialTarget = $SegmentPartialTarget
        segmentPartialCountTarget = $SegmentPartialCountTarget
        segmentCountProbe = $SegmentCountProbe
        segmentTrace = $SegmentTrace
        segmentFairTiebreak = $SegmentFairTiebreak
        segmentCheckpoint = $SegmentCheckpoint
        segmentMemory = $SegmentMemory
        segmentProfile = $SegmentProfile
        segmentSeed = $SegmentSeed
        windowRepair = $WindowRepair
        windowRepairNeighbors = $WindowRepairNeighbors
        adaptiveRefinement = $AdaptiveRefinement
        overloadPortfolio = $OverloadPortfolio
        segmentPortfolio = $SegmentPortfolio
        segmentReleaseRound = [int]($SegmentPortfolio -in @('release','release-quick','release-lp','combined'))
        segmentFixed = $SegmentFixed
        segmentLinkedFixed = $SegmentLinkedFixed
        fixedNearFull = $FixedNearFull
        linkedProtected = $LinkedProtected
        nearFull = $NearFull
        dayQuality = $DayQuality
        fixedDayQuality = $FixedDayQuality
        finalComfort = $FinalComfort
        independent = $Independent
        hybridExact = $HybridExact
        hybridWorkers = $HybridWorkers
        cpus = 4
        memoryMiB = $containerMemoryMiB
        network = 'none'
        buildStagingRoot = $BuildStagingRoot
        rules = 'Mandatory first, Go clinical validation, independent jointAudit, optional sessions only in gaps'
    } | ConvertTo-Json -Depth 6 | Set-Content -Encoding UTF8 (Join-Path $output 'settings.json')

    foreach ($index in $Indices) {
        Assert-BenchmarkSpace
        if ($Bounded50) {
            $freeKiB = [long](Get-CimInstance Win32_OperatingSystem).FreePhysicalMemory
            # The Windows Go compiler can temporarily lower free RAM after
            # the initial preflight. Do not bypass the guard: research runs
            # may only retry until the same 3,500,000 KiB threshold passes.
            if ($ResearchBudgetSeconds -ne 0) {
                for ($attempt = 0; $freeKiB -lt 3500000 -and $attempt -lt 24; $attempt++) {
                    Start-Sleep -Milliseconds 750
                    $freeKiB = [long](Get-CimInstance Win32_OperatingSystem).FreePhysicalMemory
                }
            }
            if ($freeKiB -lt 3500000) { throw 'Insufficient free host RAM for next case' }
        }
        $name = if ($Bounded50) { if ($index -le 25) { 'bounded50-full-{0:D2}' -f $index } else { 'bounded50-error-{0:D2}' -f ($index-25) } } elseif ($LinkedProtected -eq 1) { 'linked-protected-{0:D2}' -f $index } elseif ($Independent -eq 1) { 'independent-{0:D2}' -f $index } else { 'hard-{0:D2}' -f $index }
        $test = if ($Bounded50) { 'TestBounded50Preview' } else { 'TestPlanted15Preview' }
        Write-Output "START $name"
        $arguments = @(
            'run', '--rm', '--cpus=4', ('--memory=' + $containerMemoryMiB + 'm'), ('--memory-swap=' + $containerMemoryMiB + 'm'), '--network=none',
            '--mount', ("type=bind,source=$binary,target=/app/planted15-benchmark,readonly"),
            '--mount', ("type=bind,source=$optimizer,target=/app/optimizer,readonly"),
            '--mount', ("type=bind,source=$output,target=/app/results"),
            '-e', ("CLINIC_PLANTED15_CASE=" + $index),
            '-e', 'CLINIC_PLANTED15_HARD=1',
            '-e', ("CLINIC_PLANTED15_INDEPENDENT=" + $Independent),
            '-e', ("CLINIC_PLANTED15_LINKED_PROTECTED=" + $LinkedProtected),
            '-e', ("CLINIC_PLANTED15_PREVIEW_BUDGET_SECONDS=" + $BudgetSeconds),
            '-e', ("CLINIC_PLANTED15_SHORT_TRIAL=" + $ShortTrial),
            '-e', 'CLINIC_PLANTED15_RESULT_DIR=/app/results',
            '-e', ("CLINIC_BOUNDED50_CASE=" + $(if($Bounded50){$name}else{''})),
            '-e', ("CLINIC_CP_BOUNDED50_RESEARCH_BUDGET=" + $(if($ResearchBudgetSeconds -ne 0){$ResearchBudgetSeconds}else{''})),
            '-e', 'CLINIC_BOUNDED50_INPUT_DIR=/app/optimizer/bounded50_reference_v2',
            '-e', 'CLINIC_BOUNDED50_RESULT_DIR=/app/results',
            '-e', ("CLINIC_CP_SEARCH_PACKING=" + $Packing),
            '-e', 'CLINIC_CP_SEARCH_SEED=1',
            '-e', 'CLINIC_CP_TIME_UNIT_MINUTES=10',
            '-e', 'CLINIC_CP_PREVIEW_SPARSE_FROZEN=1',
            '-e', 'CLINIC_CP_PREVIEW_FAST_PRESOLVE=1',
            '-e', 'CLINIC_CP_PREVIEW_CARDINALITY_FOCUS=1',
            '-e', ("CLINIC_CP_PREVIEW_EXTRA_COUNT=" + $ExtraCount),
            '-e', ("CLINIC_CP_PREVIEW_LINKED_SEARCH=" + $LinkedSearch),
            '-e', ("CLINIC_CP_PREVIEW_RESIDUAL_COMFORT=" + $ResidualComfort),
            '-e', ("CLINIC_CP_PREVIEW_EXACT_COVER=" + $ExactCover),
            '-e', ("CLINIC_CP_PREVIEW_EXACT_GRID=" + $ExactGrid),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_DATE_TIME=" + $SegmentDateTime),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_ACTIVATE=" + $SegmentActivate),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_COMPULSORY=" + $SegmentCompulsory),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_REUSE=" + $SegmentReuse),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_WORKERS=" + $SegmentWorkers),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS=" + $SegmentAdaptiveWorkers),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_PARTIAL=" + $SegmentPartial),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_MAX_PARTIAL=" + $SegmentMaxPartial),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_PARTIAL_TARGET=" + $SegmentPartialTarget),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_PARTIAL_COUNT_TARGET=" + $SegmentPartialCountTarget),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_COUNT_PROBE=" + $SegmentCountProbe),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_TRACE=" + $SegmentTrace),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_FAIR_TIEBREAK=" + $SegmentFairTiebreak),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_CHECKPOINT=" + $SegmentCheckpoint),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_MEMORY=" + $SegmentMemory),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_PROFILE=" + $SegmentProfile),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_SEED=" + $SegmentSeed),
            '-e', ("CLINIC_CP_PREVIEW_WINDOW_REPAIR=" + $WindowRepair),
            '-e', ("CLINIC_CP_PREVIEW_REPAIR_NEIGHBORS=" + $WindowRepairNeighbors),
            '-e', ("CLINIC_CP_PREVIEW_REFINEMENT=" + $AdaptiveRefinement),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_PORTFOLIO=" + $SegmentPortfolio),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND=" + [int]($SegmentPortfolio -in @('release','release-quick','release-lp','combined'))),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_FIXED=" + $SegmentFixed),
            '-e', ("CLINIC_CP_PREVIEW_SEGMENT_LINKED_FIXED=" + $SegmentLinkedFixed),
            '-e', ("CLINIC_CP_PREVIEW_FIXED_NEAR_FULL=" + $FixedNearFull),
            '-e', ("CLINIC_CP_PREVIEW_NEAR_FULL=" + $NearFull),
            '-e', ("CLINIC_CP_PREVIEW_DAY_QUALITY=" + $DayQuality),
            '-e', ("CLINIC_CP_PREVIEW_FIXED_DAY_QUALITY=" + $FixedDayQuality),
            '-e', ("CLINIC_CP_PREVIEW_FINAL_COMFORT=" + $FinalComfort),
            '-e', ("CLINIC_CP_PREVIEW_HYBRID_EXACT=" + $HybridExact),
            '-e', ("CLINIC_CP_PREVIEW_HYBRID_WORKERS=" + $HybridWorkers),
            '-e', 'CLINIC_CP_PREVIEW_FAIR_GREEDY=0',
            '-e', 'CLINIC_CP_PREVIEW_COMFORT_AFTER_FAIRNESS=0',
            '-e', 'CLINIC_CP_PREVIEW_MEDIUM_LAST_CHANCE=0',
            '-e', 'CLINIC_CP_PREVIEW_STRICT_NEIGHBOR=0',
            'clinic-schedule-cpsat-packing:local', 'sh', '-c',
            ('./planted15-benchmark -test.run=^' + $test + '$ -test.v -test.timeout=' + ([math]::Max(100, $BudgetSeconds + 45)) + 's; code=$?; echo PEAK_BYTES; cat /sys/fs/cgroup/memory.peak; echo MEMORY_EVENTS; cat /sys/fs/cgroup/memory.events; exit $code')
        )
        $log = (& docker @arguments 2>&1) | Out-String
        $exit = $LASTEXITCODE
        $log | Set-Content -Encoding UTF8 (Join-Path $output ($name + '.log'))
        $prefix = if ($Bounded50) { 'BOUNDED50_JSON' } else { 'PLANTED15_JSON' }
        $record = [regex]::Match($log, ('(?m)^' + $prefix + ' (\{[^\r\n]*\})\s*$'))
        $peak = [regex]::Match($log, '(?m)^PEAK_BYTES\s*\r?\n(\d+)')
        if ($exit -ne 0 -or -not $record.Success -or -not $peak.Success) {
            Write-Output "FAILED $name code=$exit (inspect $name.log)"
            [void]$failures.Add($name)
            continue
        }
        $row = $record.Groups[1].Value | ConvertFrom-Json
        $row | Add-Member -NotePropertyName peakMiB -NotePropertyValue ([math]::Round(([double]$peak.Groups[1].Value) / 1048576, 2))
        foreach ($event in @('max','oom','oom_kill')) {
            $match = [regex]::Match($log, ('(?m)^' + $event + '\s+(\d+)\s*$'))
            if ($match.Success) { $row | Add-Member -NotePropertyName ('memory_' + $event) -NotePropertyValue ([long]$match.Groups[1].Value) }
        }
        $row | Add-Member -NotePropertyName validated -NotePropertyValue $true
        [void]$rows.Add($row)
        Write-Output ("DONE {0} patients={1} mandatory={2}/{3} missing={4} worst={5:N1}% wall={6:N2}s peak={7:N1}MiB" -f $name,$row.patients,$row.placed,$row.mandatory,$row.missing,$row.worstPatientPercent,$row.wallSeconds,$row.peakMiB)
        if ($Bounded50) { Write-Output ("BOUND {0} attained={1}/{2} avoidable={3} unavoidable={4}" -f $name,$row.placed,$row.upperBound,$row.avoidableMissing,$row.unavoidableMissing) }
    }
    ConvertTo-Json -InputObject @($rows.ToArray()) -Depth 10 | Set-Content -Encoding UTF8 (Join-Path $output 'results.json')
    if ($rows.Count -gt 0) {
        $rows.ToArray() | Select-Object case,title,patients,days,kinds,rooms,mandatory,placed,missing,upperBound,avoidableMissing,unavoidableMissing,protected,optionalRequested,absences,busy,worstPatientPercent,waitingMinutes,wallSeconds,peakMiB,validated |
            Export-Csv -Path (Join-Path $output 'results.csv') -NoTypeInformation -Encoding UTF8
    }
    if ($failures.Count -gt 0) {
        $failures | Set-Content -Encoding UTF8 (Join-Path $output 'failures.txt')
        throw ('Planted reference simulations failed: ' + ($failures -join ', '))
    }
    Write-Output "ALL_HARD_SCENARIOS_PASS count=$($rows.Count) output=$output"
}
finally {
    if (Test-Path -LiteralPath $temporary) {
        $item = Get-Item -LiteralPath $temporary
        if (-not $item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Temporary directory type verification failed' }
        $path = (Resolve-Path -LiteralPath $temporary).Path
        if (-not [string]::Equals($path, $temporary, [System.StringComparison]::OrdinalIgnoreCase)) {
            throw 'Temporary path verification failed'
        }
        Remove-Item -LiteralPath $temporary -Recurse -Force
    }
}
