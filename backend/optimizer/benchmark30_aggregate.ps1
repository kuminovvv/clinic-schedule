param(
    [string[]]$RunNames = @('full30_pack1_seed1', 'retry_pack0_seed2', 'retry_pack1_seed3', 'hinted_refine_pack1_seed4'),
    [string]$OutputName = 'final_best_refined',
    [string[]]$ProofLogs = @(),
    [string[]]$CombinedUpperRuns = @()
)

$ErrorActionPreference = 'Stop'
$root = Join-Path $PSScriptRoot 'benchmark30_results'
if ($OutputName -notmatch '^[a-zA-Z0-9_-]+$') { throw 'Unsafe output name' }
$out = Join-Path $root $OutputName
if (Test-Path -LiteralPath $out) { throw "Results already exist: $out" }
$groups = @{}
$trials = New-Object System.Collections.Generic.List[object]
foreach ($run in $RunNames) {
    $path = Join-Path (Join-Path $root $run) 'results.json'
    if (-not (Test-Path -LiteralPath $path)) { throw "Run not found: $path" }
    $rows = Get-Content -LiteralPath $path -Raw | ConvertFrom-Json
    foreach ($row in $rows) {
        if (-not $row.validated -or $row.placed -lt 0 -or $row.placed + $row.missing -ne $row.demand -or
            $row.placed -gt $row.upper -or $row.upper -gt $row.demand -or
            $row.provenShortage -ne $row.demand - $row.upper -or
            $row.unresolved -ne $row.upper - $row.placed) {
            throw "Invalid trial counts/validation: $run $($row.case)"
        }
        if (-not $groups.ContainsKey($row.case)) {
            $groups[$row.case] = New-Object System.Collections.Generic.List[object]
        } else {
            $first = $groups[$row.case][0]
            foreach ($field in @('patients','periods','stayDays','demand','load','fixture','staggerDays','absenceDays','externalBlocks')) {
                if ($first.$field -ne $row.$field) {
                    throw "Input/diagnostic changed between runs: $($row.case) $field"
                }
            }
            $hashes = @($groups[$row.case] | Where-Object { $_.inputSHA256 } | ForEach-Object { $_.inputSHA256 } | Select-Object -Unique)
            if ($row.inputSHA256 -and $hashes.Count -gt 0 -and $row.inputSHA256 -notin $hashes) {
                throw "Input fingerprint changed: $($row.case)"
            }
        }
        $row | Add-Member -NotePropertyName run -NotePropertyValue $run
        [void]$groups[$row.case].Add($row)
        [void]$trials.Add($row)
    }
}
$proofs = @{}
foreach ($log in $ProofLogs) {
    $path = Join-Path $root $log
    $lines = @(Get-Content -LiteralPath $path)
    if ('PASS' -notin $lines) { throw "Diagnostic did not finish successfully: $log" }
    $found = $false
    foreach ($line in $lines) {
        if ($line -notmatch '^(JOINT_BOUND|PATIENT_BOUND|GRID_PROOF|COMBINED_BOUND)_JSON (\{.*\})\s*$') { continue }
        $found = $true
        $kind = $Matches[1]
        $b = $Matches[2] | ConvertFrom-Json
        if (-not $groups.ContainsKey($b.case) -or $b.inputSHA256 -notmatch '^[0-9a-f]{64}$') {
            throw "Unknown proof input: $log"
        }
        $group = $groups[$b.case]
        if ($b.demand -ne $group[0].demand) { throw "Proof demand mismatch: $($b.case)" }
        foreach ($trial in $group) {
            if ($trial.inputSHA256 -and $trial.inputSHA256 -ne $b.inputSHA256) {
                throw "Proof fingerprint mismatch: $($b.case)"
            }
        }
        $bound = [int]$b.demand
        if ($kind -eq 'PATIENT_BOUND') {
            # Use only exact per-patient maxima, even if the aggregate is
            # PARTIAL. Unproved patients contribute their full demand.
            $seen = @{}
            $sumDemand = 0
            $bound = 0
            foreach ($p in $b.patients) {
                if ($seen.ContainsKey($p.patientNumber) -or $p.demand -lt 0) { throw "Invalid patient proof: $log" }
                $seen[$p.patientNumber] = $true
                $sumDemand += $p.demand
                if ($p.status -eq 'OPTIMAL') {
                    if ($null -eq $p.maximum -or $p.maximum -lt 0 -or $p.maximum -gt $p.demand) { throw "Invalid patient maximum: $log" }
                    $bound += $p.maximum
                } else { $bound += $p.demand }
            }
            if ($sumDemand -ne $b.demand -or $seen.Count -ne $group[0].patients) { throw "Patient proof total mismatch: $log" }
        } elseif ($kind -eq 'COMBINED_BOUND' -and $b.status -eq 'INFEASIBLE') {
            # The unrestricted necessary relaxation was tested at a minimum
            # target count. Infeasibility rules out that count and every
            # larger count; a local or timed-out decision is not evidence.
            if ($b.decisionStatus -ne 'INFEASIBLE' -or $null -eq $b.testedTarget -or
                    $b.testedTarget -lt 1 -or $b.testedTarget -gt $b.demand -or
                    $null -ne $b.maximum -or $null -ne $b.relaxationIncumbent -or
                    $null -eq $b.independentPatientUpper -or $null -eq $b.independentRoomUpper -or
                    $b.upper -ne [math]::Min([int]$b.testedTarget-1,[math]::Min([int]$b.independentPatientUpper,[int]$b.independentRoomUpper)) -or
                    $b.provenShortage -ne $b.demand - $b.upper) {
                throw "Invalid combined decision proof: $log"
            }
            $bound = [int]$b.upper
        } elseif ($b.status -eq 'OPTIMAL') {
            if ($null -eq $b.maximum) { throw "Missing exact maximum: $log" }
            $bound = [int]$b.maximum
            if ($kind -eq 'COMBINED_BOUND' -and ($b.maximum -ne $b.upper -or
                    $b.maximum -ne $b.relaxationIncumbent -or
                    $b.provenShortage -ne $b.demand - $bound)) {
                throw "Invalid exact combined proof: $log"
            }
        }
        if ($bound -lt 0 -or $bound -gt $b.demand) { throw "Invalid proof upper: $log" }
        if (-not $proofs.ContainsKey($b.case)) { $proofs[$b.case] = @() }
        foreach ($prior in $proofs[$b.case]) {
            if ($prior.inputSHA256 -ne $b.inputSHA256) { throw "Diagnostic fingerprint mismatch: $($b.case)" }
        }
        $proofs[$b.case] += [pscustomobject]@{kind=$kind; upper=$bound; inputSHA256=$b.inputSHA256; log=$log; status=$b.status}
    }
    if (-not $found) { throw "No recognized proof records: $log" }
}
$best = New-Object System.Collections.Generic.List[object]
for ($index = 1; $index -le 30; $index++) {
    $key = 'course-{0:D2}' -f $index
    if (-not $groups.ContainsKey($key)) { throw "Missing course: $key" }
    $winner = $groups[$key] | Sort-Object -Property @(
        @{Expression='placed';Descending=$true},
        @{Expression='totalGapMinutes';Descending=$false},
        @{Expression='wallSeconds';Descending=$false}
    ) | Select-Object -First 1
    # A timed-out independent room diagnostic may have a weaker upper
    # bound. Keep the strongest valid room bound across matching inputs.
    # Some incremental trials quote an already tightened combined upper,
    # rather than recomputing a room-only diagnostic. Require its separate
    # proof log and exclude that quoted bound from the room-only column.
    $roomRows = @($groups[$key] | Where-Object { $_.run -notin $CombinedUpperRuns })
    $roomUpper = [int]$winner.demand
    if ($roomRows.Count -gt 0) {
        $roomUpper = [int](($roomRows | Measure-Object upper -Minimum).Minimum)
    }
    foreach ($trial in $groups[$key]) {
        if ($trial.run -in $CombinedUpperRuns -and $trial.upper -lt $roomUpper) {
            if (-not $proofs.ContainsKey($key) -or
                @($proofs[$key] | Where-Object { $_.upper -le $trial.upper -and $_.inputSHA256 -eq $trial.inputSHA256 }).Count -eq 0) {
                throw "Combined bound lacks matching independent proof: $($trial.run) $key"
            }
        }
    }
    if ($winner.placed -gt $roomUpper) { throw "Validated schedule contradicts room diagnostic: $key" }
    $winner | Add-Member -NotePropertyName roomUpper -NotePropertyValue $roomUpper
    $winner.upper = $roomUpper
    $sources = @()
    if ($proofs.ContainsKey($key)) {
        $sources = @($proofs[$key] | Where-Object { $_.upper -lt $winner.roomUpper })
        foreach ($proof in $sources) {
            if ($proof.upper -lt $winner.placed) { throw "Validated schedule contradicts diagnostic: $key" }
            $winner.upper = [math]::Min([int]$winner.upper,[int]$proof.upper)
        }
    }
    $winner | Add-Member -NotePropertyName boundEvidence -NotePropertyValue $sources
    $winner.provenShortage = $winner.demand - $winner.upper
    $winner.unresolved = $winner.upper - $winner.placed
    [void]$best.Add($winner)
}
$bestRows = $best.ToArray()
$demand = ($bestRows | Measure-Object demand -Sum).Sum
$placed = ($bestRows | Measure-Object placed -Sum).Sum
$proven = ($bestRows | Measure-Object provenShortage -Sum).Sum
$unresolved = ($bestRows | Measure-Object unresolved -Sum).Sum
$initial = Get-Content -LiteralPath (Join-Path (Join-Path $root $RunNames[0]) 'results.json') -Raw | ConvertFrom-Json
$initialStats = $initial | Measure-Object wallSeconds -Sum -Average -Maximum
$bestStats = $bestRows | Measure-Object wallSeconds -Sum -Average -Maximum
$allStats = $trials.ToArray() | Measure-Object wallSeconds -Sum -Average -Maximum
$sortedTimes = @($initial | Sort-Object wallSeconds | ForEach-Object { $_.wallSeconds })
$median = ($sortedTimes[14] + $sortedTimes[15]) / 2
$p90 = $sortedTimes[26]
$summary = [ordered]@{
    courses = $bestRows.Count
    trials = $trials.Count
    demand = $demand
    placed = $placed
    missing = $demand - $placed
    provenShortage = $proven
    unresolved = $unresolved
    upper = $demand - $proven
    fullCourses = @($bestRows | Where-Object { $_.missing -eq 0 }).Count
    provenMaximumCourses = @($bestRows | Where-Object { $_.unresolved -eq 0 }).Count
    placementPercent = [math]::Round(100 * $placed / $demand, 2)
    upperPercent = [math]::Round(100 * $placed / ($demand - $proven), 2)
    firstPassTotalSeconds = [math]::Round($initialStats.Sum, 3)
    firstPassMeanSeconds = [math]::Round($initialStats.Average, 3)
    firstPassMedianSeconds = [math]::Round($median, 3)
    firstPassP90Seconds = [math]::Round($p90, 3)
    firstPassMaxSeconds = [math]::Round($initialStats.Maximum, 3)
    bestRunMeanSeconds = [math]::Round($bestStats.Average, 3)
    allTrialSolverAndValidationSeconds = [math]::Round($allStats.Sum, 3)
    maxObservedPeakMiB = [math]::Round(($trials.ToArray() | Measure-Object peakMiB -Maximum).Maximum, 2)
}
New-Item -ItemType Directory -Path $out | Out-Null
$bestRows | ConvertTo-Json -Depth 9 | Set-Content -Encoding UTF8 (Join-Path $out 'best.json')
$summary | ConvertTo-Json -Depth 7 | Set-Content -Encoding UTF8 (Join-Path $out 'summary.json')
$bestRows | Select-Object case,patients,periods,stayDays,fixture,load,staggerDays,absenceDays,externalBlocks,demand,placed,missing,roomUpper,upper,provenShortage,unresolved,wallSeconds,meanGapMinutes,p90GapMinutes,peakMiB,packing,seed,timeUnitMinutes,inputSHA256,run |
    Export-Csv -Path (Join-Path $out 'best.csv') -NoTypeInformation -Encoding UTF8

$culture = [Globalization.CultureInfo]::InvariantCulture
$md = New-Object System.Collections.Generic.List[string]
[void]$md.Add('# 30 reproducible synthetic courses — best independently audited result')
[void]$md.Add('')
[void]$md.Add('Each period is seven calendar days of patient stay. Demand is prescribed mandatory sessions. Clinical constraints remain unchanged. Source fixtures: standard and linked. Missing = proven shortage + unresolved. The upper bound is the minimum of independently proven room, joint and patient bounds supplied to aggregation. It does not itself guarantee attainability. Historical runs without a fingerprint are compared using the same deterministic fixture metadata.')
[void]$md.Add('')
[void]$md.Add('| Case | Patients | Periods | Load | Type | Absent days | Room blocks | Demand | Placed | Proven missing | Unresolved | Time s | Mean daily gap min |')
[void]$md.Add('|---|---:|---:|---|---|---:|---:|---:|---:|---:|---:|---:|---:|')
foreach ($row in $bestRows) {
    $seconds = ([double]$row.wallSeconds).ToString('0.00', $culture)
    $gap = ([double]$row.meanGapMinutes).ToString('0.0', $culture)
    [void]$md.Add("| $($row.case) | $($row.patients) | $($row.periods) | $($row.load) | $($row.fixture) | $($row.absenceDays) | $($row.externalBlocks) | $($row.demand) | $($row.placed) | $($row.provenShortage) | $($row.unresolved) | $seconds | $gap |")
}
[void]$md.Add('')
[void]$md.Add("**Total: $placed/$demand, shortage proven $proven, unresolved $unresolved.**")
[void]$md.Add("Full courses: $($summary.fullCourses)/30; upper bound attained: $($summary.provenMaximumCourses)/30.")
[void]$md.Add("Initial-pass mean/median/P90: $($summary.firstPassMeanSeconds)/$($summary.firstPassMedianSeconds)/$($summary.firstPassP90Seconds) s; $($summary.trials) validated trials spent $($summary.allTrialSolverAndValidationSeconds) solver-and-validation wall seconds in total.")
[void]$md.Add('')
[void]$md.Add('Selected-case time is from the trial that produced the chosen result, excluding earlier failed-to-improve attempts, Docker startup and CSV aggregation. See per-trial logs for solver statuses, comfort acceptance and phase timing.')
$md | Set-Content -Encoding UTF8 (Join-Path $out 'report.md')
Write-Output "AGGREGATE_JSON $($summary | ConvertTo-Json -Compress -Depth 5)"
Write-Output "REPORT $out"
