param(
    [int[]]$Indices = @(1..30),
    [ValidateRange(1,60)][int]$CPSATSeconds = 60,
    [ValidateRange(512,4096)][int]$MemoryMiB = 1024,
    [ValidateRange(1,16)][int]$CPUs = 4,
    [string]$Image = 'clinic-schedule-cpsat-packing:local',
    [string]$RunName = 'fast_cpsat60_20261210'
)

$ErrorActionPreference = 'Stop'
if ($RunName -notmatch '^[a-zA-Z0-9_-]+$') { throw 'RunName must contain only ASCII letters, numbers, underscores or hyphens' }
if ($Indices.Count -eq 0 -or @($Indices | Where-Object { $_ -lt 1 -or $_ -gt 30 }).Count -gt 0) {
    throw 'Indices must be integers from 1 through 30'
}

$backend = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$optimizer = (Resolve-Path $PSScriptRoot).Path
$out = Join-Path $optimizer ('benchmark30_results\' + $RunName)
$tmp = Join-Path $backend ('.tmp-fast-cpsat30-' + $RunName)
if (Test-Path -LiteralPath $out) { throw "Result directory already exists: $out" }
if (Test-Path -LiteralPath $tmp) { throw "Temporary directory already exists: $tmp" }
docker image inspect $Image --format '{{.Id}}' | Out-Null
if ($LASTEXITCODE -ne 0) { throw "Docker image not found: $Image" }

function Assert-HostMemory {
    $freeKiB = (Get-CimInstance Win32_OperatingSystem).FreePhysicalMemory
    if ($freeKiB -lt 3500000) {
        throw "RAM_GUARD_BLOCK: free physical memory is $freeKiB KiB; at least 3500000 KiB is required"
    }
}

Assert-HostMemory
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

    $imageId = (& docker image inspect $Image --format '{{.Id}}').Trim()
    $commit = (& git rev-parse HEAD).Trim()
    $metadata = [ordered]@{
        runName = $RunName
        cases = $Indices
        algorithm = 'fast-then-cpsat-soft-hint'
        fastPath = 'createCourseScheduleFastAttempt + finishMandatoryCourseSearch'
        cpSatBudgetSeconds = $CPSATSeconds
        cpSatWorkers = 4
        cpus = $CPUs
        memoryMiB = $MemoryMiB
        network = 'none'
        database = 'none'
        image = $Image
        imageId = $imageId
        sourceCommit = $commit
        syntheticOnly = $true
        notes = 'Fast and CP-SAT candidates are independently audited; fast appointments are CP-SAT hints, never fixed bookings; selected output is cardinality/coverage/fairness/comfort ordered.'
    }
    $metadata | ConvertTo-Json -Depth 8 | Set-Content -Encoding UTF8 (Join-Path $out 'settings.json')

    foreach ($index in $Indices) {
        Assert-HostMemory
        $case = 'course-{0:D2}' -f $index
        Write-Output "START $case cpSatBudget=${CPSATSeconds}s memory=${MemoryMiB}MiB"
        $testTimeout = $CPSATSeconds + 90
        $dockerArgs = @(
            'run', '--rm', "--cpus=$CPUs", "--memory=${MemoryMiB}m", "--memory-swap=${MemoryMiB}m", '--network=none',
            '--mount', ("type=bind,source=$binary,target=/app/cpsat-benchmark,readonly"),
            '--mount', ("type=bind,source=$optimizer,target=/app/optimizer,readonly"),
            '--mount', ("type=bind,source=$out,target=/app/results"),
            '-e', 'CLINIC_CP_30_CERTIFICATE_DIR=/app/results',
            '-e', "CLINIC_CP_30_CASE=$index",
            '-e', "CLINIC_CP_30_CPSAT_SECONDS=$CPSATSeconds",
            '-e', 'CLINIC_CP_WORKERS=4',
            '-e', 'CLINIC_CP_SEARCH_PACKING=1',
            '-e', 'CLINIC_CP_SEARCH_SEED=1',
            $Image, 'sh', '-c',
            ('./cpsat-benchmark -test.v -test.run=^TestCP30FastCPHybrid$ -test.timeout=' + $testTimeout + 's; rc=$?; echo PEAK_BYTES; cat /sys/fs/cgroup/memory.peak; exit $rc')
        )
        $log = (& docker @dockerArgs 2>&1) | Out-String
        $exit = $LASTEXITCODE
        $log | Set-Content -Encoding UTF8 (Join-Path $out ($case + '.log'))
        $line = [regex]::Match($log, '(?m)^BENCH30_HYBRID_JSON (\{[^\r\n]*\})\s*$')
        $peak = [regex]::Match($log, '(?m)^PEAK_BYTES\s*\r?\n(\d+)')
        if ($exit -ne 0 -or -not $line.Success -or -not $peak.Success) {
            Write-Output "FAILED $case code=$exit (see $case.log)"
            [void]$failures.Add($case)
            continue
        }
        $row = $line.Groups[1].Value | ConvertFrom-Json
        $row | Add-Member -NotePropertyName peakMiB -NotePropertyValue ([math]::Round(([double]$peak.Groups[1].Value) / 1048576, 2))
        $row | Add-Member -NotePropertyName validated -NotePropertyValue $true
        if ($row.fastPlaced + $row.fastMissing -ne $row.demand -or
            $row.selectedPlaced + $row.selectedMissing -ne $row.demand -or
            $row.selectedPlaced -gt $row.upper -or
            -not $row.inputSHA256 -or $row.inputSHA256 -notmatch '^[0-9a-f]{64}$') {
            Write-Output "FAILED $case invalid counts/fingerprint (see $case.log)"
            [void]$failures.Add($case)
            continue
        }
        [void]$rows.Add($row)
        Write-Output ("DONE {0} demand={1} fast={2} cpsat={3} selected={4} upper={5} cpStatus={6} time={7:N1}s peak={8:N1}MiB" -f $case,$row.demand,$row.fastPlaced,$row.cpSatPlaced,$row.selectedPlaced,$row.upper,$row.cpSatStatus,$row.wallSeconds,$row.peakMiB)
    }

    $items = @($rows.ToArray())
    ConvertTo-Json -InputObject $items -Depth 8 | Set-Content -Encoding UTF8 (Join-Path $out 'results.json')
    if ($items.Count -gt 0) {
        $items | Select-Object case,patients,periods,stayDays,demand,load,fixture,absenceDays,externalBlocks,fastPlaced,fastWallSeconds,cpSatAccepted,cpSatPlaced,cpSatStatus,cpSatWallSeconds,cpSatModelSeconds,cpSatSolveSeconds,selectedOptimizer,selectedPlaced,upper,unresolved,fastWorstPatientPercent,cpSatWorstPatientPercent,selectedWorstPatientPercent,fastMeanGapMinutes,cpSatMeanGapMinutes,selectedMeanGapMinutes,wallSeconds,peakMiB,validated |
            Export-Csv -Path (Join-Path $out 'results.csv') -NoTypeInformation -Encoding UTF8

        $fastTimes = @($items | ForEach-Object { [double]$_.fastWallSeconds } | Sort-Object)
        $cpRows = @($items | Where-Object { $_.cpSatAccepted })
        $cpTimes = @($cpRows | ForEach-Object { [double]$_.cpSatWallSeconds } | Sort-Object)
        $allTimes = @($items | ForEach-Object { [double]$_.wallSeconds } | Sort-Object)
        function Get-TimingStats($values) {
            if ($values.Count -eq 0) { return $null }
            $measure = $values | Measure-Object -Sum -Average -Maximum
            $p90Index = [math]::Min($values.Count - 1, [math]::Ceiling($values.Count * 0.90) - 1)
            $median = if ($values.Count % 2 -eq 0) { ($values[[int]($values.Count / 2 - 1)] + $values[[int]($values.Count / 2)]) / 2 } else { $values[[int][math]::Floor($values.Count / 2)] }
            return [ordered]@{ sum=[math]::Round($measure.Sum,2); mean=[math]::Round($measure.Average,2); median=[math]::Round($median,2); p90=[math]::Round($values[$p90Index],2); max=[math]::Round($measure.Maximum,2) }
        }
        $summary = [ordered]@{
            courses=$items.Count
            demand=($items | Measure-Object demand -Sum).Sum
            fastPlaced=($items | Measure-Object fastPlaced -Sum).Sum
            cpSatPlaced=($cpRows | Measure-Object cpSatPlaced -Sum).Sum
            selectedPlaced=($items | Measure-Object selectedPlaced -Sum).Sum
            upper=($items | Measure-Object upper -Sum).Sum
            fastFullCourses=@($items | Where-Object { $_.fastPlaced -eq $_.demand }).Count
            selectedFullCourses=@($items | Where-Object { $_.selectedPlaced -eq $_.demand }).Count
            fastAtUpper=@($items | Where-Object { $_.fastPlaced -eq $_.upper }).Count
            selectedAtUpper=@($items | Where-Object { $_.selectedPlaced -eq $_.upper }).Count
            cpSatAccepted=$cpRows.Count
            cpSatImprovedCases=@($items | Where-Object { $_.cpSatAccepted -and $_.cpSatPlaced -gt $_.fastPlaced }).Count
            cpSatEqualCases=@($items | Where-Object { $_.cpSatAccepted -and $_.cpSatPlaced -eq $_.fastPlaced }).Count
            cpSatLowerCases=@($items | Where-Object { $_.cpSatAccepted -and $_.cpSatPlaced -lt $_.fastPlaced }).Count
            selectedByCpSat=@($items | Where-Object { $_.selectedOptimizer -eq 'fast+cp-sat' }).Count
            meanFastWorstPatientPercent=[math]::Round((($items | Measure-Object fastWorstPatientPercent -Average).Average),2)
            meanSelectedWorstPatientPercent=[math]::Round((($items | Measure-Object selectedWorstPatientPercent -Average).Average),2)
            maxPeakMiB=($items | Measure-Object peakMiB -Maximum).Maximum
            fastTiming=Get-TimingStats $fastTimes
            cpSatTiming=Get-TimingStats $cpTimes
            totalTiming=Get-TimingStats $allTimes
            allSelectedAudited=(@($items | Where-Object { -not $_.validated }).Count -eq 0)
        }
        $summary | ConvertTo-Json -Depth 8 | Set-Content -Encoding UTF8 (Join-Path $out 'summary.json')
        $culture = [Globalization.CultureInfo]::InvariantCulture
        $md = New-Object System.Collections.Generic.List[string]
        [void]$md.Add('# Fast vs Fast + CP-SAT: 30 synthetic courses')
        [void]$md.Add('')
        [void]$md.Add("CP-SAT budget: $CPSATSeconds seconds per course; $CPUs CPU; $MemoryMiB MiB; network and database disabled.")
        [void]$md.Add('')
        [void]$md.Add('| Course | Patients | Demand | Fast | CP-SAT | Selected | Upper | Fast s | CP-SAT s | Peak MiB |')
        [void]$md.Add('|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|')
        foreach ($r in ($items | Sort-Object case)) {
            $fastTime = ([double]$r.fastWallSeconds).ToString('0.00',$culture)
            $cpTime = ([double]$r.cpSatWallSeconds).ToString('0.00',$culture)
            $cpValue = if ($r.cpSatAccepted) { [string]$r.cpSatPlaced } else { 'n/a' }
            [void]$md.Add("| $($r.case) | $($r.patients) | $($r.demand) | $($r.fastPlaced) | $cpValue | $($r.selectedPlaced) | $($r.upper) | $fastTime | $cpTime | $($r.peakMiB) |")
        }
        [void]$md.Add('')
        [void]$md.Add("Placed: fast $($summary.fastPlaced); CP-SAT accepted $($summary.cpSatPlaced); selected $($summary.selectedPlaced); proven room upper $($summary.upper).")
        [void]$md.Add("CP-SAT improved $($summary.cpSatImprovedCases) courses, tied $($summary.cpSatEqualCases), returned a lower valid count on $($summary.cpSatLowerCases); selected CP-SAT on $($summary.selectedByCpSat) courses.")
        [void]$md.Add("Full courses: fast $($summary.fastFullCourses)/$($summary.courses); selected $($summary.selectedFullCourses)/$($summary.courses). Selected candidates independently audited: $($summary.allSelectedAudited).")
        [void]$md.Add("Mean time: fast $($summary.fastTiming.mean)s; CP-SAT $($summary.cpSatTiming.mean)s; total paired run $($summary.totalTiming.mean)s. Peak memory $($summary.maxPeakMiB) MiB.")
        $md | Set-Content -Encoding UTF8 (Join-Path $out 'report.md')
        Write-Output "FAST_CPSAT30_SUMMARY $($summary | ConvertTo-Json -Depth 8 -Compress)"
    }
    if ($failures.Count -gt 0) {
        $failures | Set-Content -Encoding UTF8 (Join-Path $out 'failures.txt')
        throw ('Benchmark had ' + $failures.Count + ' unsuccessful trials: ' + ($failures -join ', '))
    }
    if ($items.Count -ne $Indices.Count) { throw "Incomplete benchmark: expected $($Indices.Count), got $($items.Count)" }
    Write-Output "ALL_CASES_PASS count=$($items.Count) output=$out"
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
