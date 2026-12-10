param(
    [int[]]$Indices = @(1..30),
    [ValidateRange(1,30)][int]$ExactSeconds = 15,
    [ValidateRange(0,1)][int]$Packing = 1,
    [ValidateSet(1,10)][int]$TimeUnitMinutes = 1,
    [ValidateRange(0,2147483647)][int]$Seed = 1,
    [ValidateRange(0,60)][int]$RefineSeconds = 0,
    [string]$IncumbentRunName = '',
    [ValidateRange(0,28)][int]$RepairDays = 0,
    [ValidateRange(1,30)][int]$RepairSeconds = 4,
    [ValidateRange(1,20)][int]$RepairWindows = 6,
    [ValidateSet('window','mask','weighted-mask','room-target')][string]$RepairMode = 'window',
    [ValidateRange(0,1)][int]$DailyPatterns = 0,
    [ValidateRange(0,180)][int]$UnifiedSeconds = 0,
    [switch]$Preview,
    [switch]$WindowRepair,
    [switch]$SparseFrozen,
    [switch]$FastPresolve,
    [switch]$CardinalityFocus,
    [switch]$FairGreedy,
    [switch]$ComfortAfterFairness,
    [switch]$MediumLastChance,
    [switch]$StrictNeighbor,
    [string]$RunName = 'batch30'
)

$ErrorActionPreference = 'Stop'
if ($RunName -notmatch '^[a-zA-Z0-9_-]+$') {
    throw 'RunName must contain only ASCII letters, numbers, underscores or hyphens'
}
if ($Indices.Count -eq 0 -or @($Indices | Where-Object { $_ -lt 1 -or $_ -gt 30 }).Count -gt 0) {
    throw 'Indices must be integers from 1 through 30'
}
if ($Preview -and ($IncumbentRunName -or $UnifiedSeconds -or $RefineSeconds -or $RepairDays)) {
    throw 'Preview benchmark is a fresh single adaptive preview run'
}
if ($WindowRepair -and -not $Preview) {
    throw 'WindowRepair requires Preview'
}
if ($SparseFrozen -and -not $Preview) {
    throw 'SparseFrozen requires Preview'
}
if ($FastPresolve -and -not $Preview) {
    throw 'FastPresolve requires Preview'
}
if ($CardinalityFocus -and -not $Preview) {
    throw 'CardinalityFocus requires Preview'
}
if ($FairGreedy -and (-not $Preview -or -not $CardinalityFocus)) {
    throw 'FairGreedy requires Preview and CardinalityFocus'
}
if ($ComfortAfterFairness -and (-not $Preview -or -not $CardinalityFocus -or -not $FairGreedy)) {
    throw 'ComfortAfterFairness requires Preview, CardinalityFocus and FairGreedy'
}
if ($MediumLastChance -and -not $Preview) {
    throw 'MediumLastChance requires Preview'
}
if ($StrictNeighbor -and (-not $Preview -or -not $CardinalityFocus)) {
    throw 'StrictNeighbor requires Preview and CardinalityFocus'
}
$backend = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$optimizer = (Resolve-Path $PSScriptRoot).Path
$incumbentDir = ''
if ($IncumbentRunName) {
    if ($IncumbentRunName -notmatch '^[a-zA-Z0-9_-]+$') { throw 'Unsafe incumbent run name' }
    $incumbentDir = (Resolve-Path (Join-Path $optimizer ('benchmark30_results\' + $IncumbentRunName))).Path
    foreach ($index in $Indices) {
        $name = 'course-{0:D2}.certificate.json' -f $index
        if (-not (Test-Path -LiteralPath (Join-Path $incumbentDir $name) -PathType Leaf)) {
            throw "Missing incumbent certificate: $name"
        }
    }
}
$out = Join-Path $optimizer ('benchmark30_results\' + $RunName)
if (Test-Path -LiteralPath $out) { throw "Result directory already exists: $out" }
$tmp = Join-Path $backend ('.tmp-cp30-' + $RunName)
if (Test-Path -LiteralPath $tmp) { throw "Temporary directory already exists: $tmp" }
New-Item -ItemType Directory -Path $out -Force | Out-Null
New-Item -ItemType Directory -Path $tmp | Out-Null

$originalGOOS = $env:GOOS
$originalGOARCH = $env:GOARCH
$originalCGO = $env:CGO_ENABLED
$rows = New-Object System.Collections.Generic.List[object]
$failures = New-Object System.Collections.Generic.List[string]
try {
    Push-Location $backend
    try {
        $env:GOOS = 'linux'
        $env:GOARCH = 'amd64'
        $env:CGO_ENABLED = '0'
        $binary = Join-Path $tmp 'cpsat-benchmark'
        & go test -c -o $binary ./cmd/api
        if ($LASTEXITCODE -ne 0) { throw 'Could not compile current Go benchmark for Linux' }
    }
    finally {
        $env:GOOS = $originalGOOS
        $env:GOARCH = $originalGOARCH
        $env:CGO_ENABLED = $originalCGO
        Pop-Location
    }

    $metadata = @{
        runName = $RunName
        cases = $Indices
        packing = $Packing
        timeUnitMinutes = $TimeUnitMinutes
        seed = $Seed
        exactBudgetSeconds = $ExactSeconds
        refineSeconds = $RefineSeconds
        incumbentRunName = $IncumbentRunName
        repairDays = $RepairDays
        repairSeconds = $RepairSeconds
        repairWindows = $RepairWindows
        repairMode = $RepairMode
        dailyPatterns = $DailyPatterns
        unifiedSeconds = $UnifiedSeconds
        preview = [bool]$Preview
        previewWindowRepair = [bool]$WindowRepair
        previewSparseFrozen = [bool]$SparseFrozen
        previewFastPresolve = [bool]$FastPresolve
        previewCardinalityFocus = [bool]$CardinalityFocus
        previewFairGreedy = [bool]$FairGreedy
        previewComfortAfterFairness = [bool]$ComfortAfterFairness
        previewMediumLastChance = [bool]$MediumLastChance
        previewStrictNeighbor = [bool]$StrictNeighbor
        cpus = 4
        memoryMiB = 512
        network = 'none'
        algorithm = $(if ($Preview) { 'adaptive-preview' } else { 'extended-quality' })
        previewBudgetSeconds = $(if ($Preview) { 20 } else { 0 })
        notes = 'Independent Go validation and jointAudit; per-case Docker isolation; no production database'
    }
    $metadata | ConvertTo-Json -Depth 8 | Set-Content -Encoding UTF8 (Join-Path $out 'settings.json')
    foreach ($index in $Indices) {
        $case = 'course-{0:D2}' -f $index
        Write-Output "START $case packing=$Packing seed=$Seed exact=${ExactSeconds}s"
        $args = @(
            'run', '--rm', '--cpus=4', '--memory=512m', '--memory-swap=512m', '--network=none',
            '--mount', ("type=bind,source=$binary,target=/app/cpsat-benchmark,readonly"),
            '--mount', ("type=bind,source=$optimizer,target=/app/optimizer,readonly"),
            '--mount', ("type=bind,source=$out,target=/app/results"),
            '-e', 'CLINIC_CP_30_CERTIFICATE_DIR=/app/results',
            '-e', "CLINIC_CP_30_CASE=$index",
            '-e', "CLINIC_CP_SEARCH_EXACT_SECONDS=$ExactSeconds",
            '-e', "CLINIC_CP_SEARCH_PACKING=$Packing",
            '-e', "CLINIC_CP_TIME_UNIT_MINUTES=$TimeUnitMinutes",
            '-e', "CLINIC_CP_SEARCH_SEED=$Seed",
            '-e', "CLINIC_CP_30_REFINE_SECONDS=$RefineSeconds",
            '-e', "CLINIC_CP_30_REPAIR_DAYS=$RepairDays",
            '-e', "CLINIC_CP_30_REPAIR_SECONDS=$RepairSeconds",
            '-e', "CLINIC_CP_30_REPAIR_WINDOWS=$RepairWindows",
            '-e', "CLINIC_CP_30_REPAIR_MODE=$RepairMode",
            '-e', "CLINIC_CP_SEARCH_DAILY_PATTERNS=$DailyPatterns",
            '-e', "CLINIC_CP_30_UNIFIED_SECONDS=$UnifiedSeconds",
            '-e', ("CLINIC_CP_30_PREVIEW=" + [int][bool]$Preview),
            '-e', ("CLINIC_CP_PREVIEW_WINDOW_REPAIR=" + [int][bool]$WindowRepair),
            '-e', ("CLINIC_CP_PREVIEW_SPARSE_FROZEN=" + [int][bool]$SparseFrozen),
            '-e', ("CLINIC_CP_PREVIEW_FAST_PRESOLVE=" + [int][bool]$FastPresolve),
            '-e', ("CLINIC_CP_PREVIEW_CARDINALITY_FOCUS=" + [int][bool]$CardinalityFocus),
            '-e', ("CLINIC_CP_PREVIEW_FAIR_GREEDY=" + [int][bool]$FairGreedy),
            '-e', ("CLINIC_CP_PREVIEW_COMFORT_AFTER_FAIRNESS=" + [int][bool]$ComfortAfterFairness),
            '-e', ("CLINIC_CP_PREVIEW_MEDIUM_LAST_CHANCE=" + [int][bool]$MediumLastChance),
            '-e', ("CLINIC_CP_PREVIEW_STRICT_NEIGHBOR=" + [int][bool]$StrictNeighbor),
            '-e', 'CLINIC_CP_WORKERS=4'
        )
        if ($incumbentDir) {
            $args += @('--mount', ("type=bind,source=$incumbentDir,target=/app/incumbent,readonly"),
                '-e', "CLINIC_CP_30_INCUMBENT=/app/incumbent/$case.certificate.json")
        }
        $timeout = [math]::Max(160 + $RepairWindows * ($RepairSeconds + 5), $UnifiedSeconds + 20)
        $args += @(
            'clinic-schedule-cpsat-packing:local', 'sh', '-c',
            ('./cpsat-benchmark -test.v -test.run=^TestCP30Benchmark$ -test.timeout=' + $timeout + 's; rc=$?; echo PEAK_BYTES; cat /sys/fs/cgroup/memory.peak; exit $rc')
        )
        $log = (& docker @args 2>&1) | Out-String
        $exit = $LASTEXITCODE
        $log | Set-Content -Encoding UTF8 (Join-Path $out ($case + '.log'))
        $line = [regex]::Match($log, '(?m)^BENCH30_JSON (\{[^\r\n]*\})\s*$')
        $peak = [regex]::Match($log, '(?m)^PEAK_BYTES\s*\r?\n(\d+)')
        if ($exit -ne 0 -or -not $line.Success -or -not $peak.Success) {
            Write-Output "FAILED $case code=$exit (see $case.log)"
            [void]$failures.Add($case)
            continue
        }
        $row = $line.Groups[1].Value | ConvertFrom-Json
        $row | Add-Member -NotePropertyName peakMiB -NotePropertyValue ([math]::Round(([double]$peak.Groups[1].Value) / 1048576, 2))
        $row | Add-Member -NotePropertyName validated -NotePropertyValue $true
        [void]$rows.Add($row)
        Write-Output ("DONE {0} patients={1} periods={2} placed={3}/{4} upper={5} unit={6}m time={7:N2}s peak={8:N1}MiB" -f $case,$row.patients,$row.periods,$row.placed,$row.demand,$row.upper,$row.timeUnitMinutes,$row.wallSeconds,$row.peakMiB)
    }
    ConvertTo-Json -InputObject @($rows.ToArray()) -Depth 8 | Set-Content -Encoding UTF8 (Join-Path $out 'results.json')
    if ($rows.Count -gt 0) {
        $rows.ToArray() | Select-Object case,patients,periods,stayDays,demand,load,fixture,staggerDays,absenceDays,externalBlocks,placed,missing,upper,provenShortage,unresolved,timeUnitMinutes,wallSeconds,meanGapMinutes,p90GapMinutes,totalGapMinutes,peakMiB,searchStatus,packing,seed,validated |
            Export-Csv -Path (Join-Path $out 'results.csv') -NoTypeInformation -Encoding UTF8
    }
    if ($failures.Count -gt 0) {
        $failures | Set-Content -Encoding UTF8 (Join-Path $out 'failures.txt')
        throw ('Benchmark had ' + $failures.Count + ' unsuccessful trials: ' + ($failures -join ', '))
    }
    Write-Output "ALL_CASES_PASS count=$($rows.Count) output=$out"
}
finally {
    if (Test-Path -LiteralPath $tmp) {
        $resolved = (Resolve-Path -LiteralPath $tmp).Path
        if (-not [string]::Equals($resolved, $tmp, [System.StringComparison]::OrdinalIgnoreCase)) {
            throw 'Temporary path verification failed'
        }
        Remove-Item -LiteralPath $tmp -Recurse -Force
    }
}
