param(
    [ValidateRange(1,15)][int[]]$Indices = (1..15),
    [ValidateSet(0,1)][int]$Packing = 1,
    [ValidateSet('adaptive','go')][string]$Mode = 'adaptive',
    [ValidateSet('v16-best-count','v20-balanced')][string]$Preset = 'v20-balanced',
    [string]$RunName = 'user15_first'
)

$ErrorActionPreference = 'Stop'
if ($RunName -notmatch '^[A-Za-z0-9_-]+$') { throw 'Unsafe RunName' }
if ($Indices.Count -eq 0) { throw 'No user scenarios selected' }
$backend = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$optimizer = (Resolve-Path $PSScriptRoot).Path
$root = Join-Path $optimizer 'user15_results'
if (-not (Test-Path -LiteralPath $root)) { New-Item -ItemType Directory -Path $root | Out-Null }
$output = Join-Path $root $RunName
$temporary = Join-Path $backend ('.tmp-user15-' + $RunName)
if (Test-Path -LiteralPath $output) { throw "Results already exist: $output" }
if (Test-Path -LiteralPath $temporary) { throw "Build directory already exists: $temporary" }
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
        $binary = Join-Path $temporary 'user15-benchmark'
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
        mode = 'synthetic user course preview (no database)'
        solver = $Mode
        preset = $Preset
        indices = $Indices
        packing = $Packing
        timeUnitMinutes = 10
        previewBudgetSeconds = 20
        cpus = 4
        memoryMiB = 512
        network = 'none'
        rules = 'Mandatory first, Go clinical validation, independent jointAudit, optional sessions only in gaps'
    } | ConvertTo-Json -Depth 6 | Set-Content -Encoding UTF8 (Join-Path $output 'settings.json')

    foreach ($index in $Indices) {
        $name = 'user-{0:D2}' -f $index
        Write-Output "START $name"
        $arguments = @(
            'run', '--rm', '--cpus=4', '--memory=512m', '--memory-swap=512m', '--network=none',
            '--mount', ("type=bind,source=$binary,target=/app/user15-benchmark,readonly"),
            '--mount', ("type=bind,source=$optimizer,target=/app/optimizer,readonly"),
            '--mount', ("type=bind,source=$output,target=/app/results"),
            '-e', ("CLINIC_USER15_CASE=" + $index),
            '-e', ("CLINIC_USER15_MODE=" + $Mode),
            '-e', 'CLINIC_USER15_RESULT_DIR=/app/results',
            '-e', ("CLINIC_CP_SEARCH_PACKING=" + $Packing),
            '-e', 'CLINIC_CP_SEARCH_SEED=1',
            '-e', 'CLINIC_CP_TIME_UNIT_MINUTES=10',
            '-e', 'CLINIC_CP_PREVIEW_SPARSE_FROZEN=1',
            '-e', 'CLINIC_CP_PREVIEW_FAST_PRESOLVE=1',
            '-e', 'CLINIC_CP_PREVIEW_CARDINALITY_FOCUS=1',
            '-e', ("CLINIC_CP_PREVIEW_FAIR_GREEDY=" + [int]($Preset -eq 'v20-balanced')),
            '-e', 'CLINIC_CP_PREVIEW_COMFORT_AFTER_FAIRNESS=0',
            '-e', 'CLINIC_CP_PREVIEW_MEDIUM_LAST_CHANCE=0',
            '-e', 'CLINIC_CP_PREVIEW_STRICT_NEIGHBOR=0',
            'clinic-schedule-cpsat-packing:local', 'sh', '-c',
            './user15-benchmark -test.run=^TestUser15AdaptivePreview$ -test.v -test.timeout=100s; code=$?; echo PEAK_BYTES; cat /sys/fs/cgroup/memory.peak; exit $code'
        )
        $log = (& docker @arguments 2>&1) | Out-String
        $exit = $LASTEXITCODE
        $log | Set-Content -Encoding UTF8 (Join-Path $output ($name + '.log'))
        $record = [regex]::Match($log, '(?m)^USER15_JSON (\{[^\r\n]*\})\s*$')
        $peak = [regex]::Match($log, '(?m)^PEAK_BYTES\s*\r?\n(\d+)')
        if ($exit -ne 0 -or -not $record.Success -or -not $peak.Success) {
            Write-Output "FAILED $name code=$exit (inspect $name.log)"
            [void]$failures.Add($name)
            continue
        }
        $row = $record.Groups[1].Value | ConvertFrom-Json
        $row | Add-Member -NotePropertyName peakMiB -NotePropertyValue ([math]::Round(([double]$peak.Groups[1].Value) / 1048576, 2))
        $row | Add-Member -NotePropertyName validated -NotePropertyValue $true
        [void]$rows.Add($row)
        Write-Output ("DONE {0} patients={1} mandatory={2}/{3} optional={4}/{5} worst={6:N1}% wall={7:N2}s peak={8:N1}MiB" -f $name,$row.patients,$row.placed,$row.demand,$row.optionalPlaced,$row.optionalRequested,$row.worstPatientPercent,$row.wallSeconds,$row.peakMiB)
    }
    ConvertTo-Json -InputObject @($rows.ToArray()) -Depth 10 | Set-Content -Encoding UTF8 (Join-Path $output 'results.json')
    if ($rows.Count -gt 0) {
        $rows.ToArray() | Select-Object case,title,patients,stayDays,procedureKinds,rooms,demand,placed,missing,protected,optionalRequested,optionalPlaced,absenceDays,externalBlocks,worstPatientPercent,waitingMinutes,wallSeconds,peakMiB,validated |
            Export-Csv -Path (Join-Path $output 'results.csv') -NoTypeInformation -Encoding UTF8
    }
    if ($failures.Count -gt 0) {
        $failures | Set-Content -Encoding UTF8 (Join-Path $output 'failures.txt')
        throw ('User simulations failed: ' + ($failures -join ', '))
    }
    Write-Output "ALL_USER_SCENARIOS_PASS count=$($rows.Count) output=$output"
}
finally {
    if (Test-Path -LiteralPath $temporary) {
        $path = (Resolve-Path -LiteralPath $temporary).Path
        if (-not [string]::Equals($path, $temporary, [System.StringComparison]::OrdinalIgnoreCase)) {
            throw 'Temporary path verification failed'
        }
        Remove-Item -LiteralPath $temporary -Recurse -Force
    }
}
