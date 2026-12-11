param(
    [Parameter(Mandatory=$true)][string]$RunName,
    [string]$PreviousName = 'adaptive_preview20_v2',
    [string]$UnifiedName = 'unified45_fresh',
    [string]$BaselineName = 'full30_pack1_seed1',
    [string]$BestName = 'final_best_unified_stage3_verified'
)
$ErrorActionPreference = 'Stop'
$root = Join-Path $PSScriptRoot 'benchmark30_results'
function ReadMatrix([string]$name, [string]$file) {
    if ($name -notmatch '^[a-zA-Z0-9_-]+$') { throw 'Invalid run name' }
    $rows = Get-Content -LiteralPath (Join-Path (Join-Path $root $name) $file) -Raw | ConvertFrom-Json
    if ($rows.Count -ne 30) { throw "Incomplete matrix: $name" }
    $byCase = @{}
    foreach ($r in $rows) {
        if ($byCase.ContainsKey($r.case) -or -not $r.validated -or $r.placed -lt 0 -or
            $r.placed + $r.missing -ne $r.demand -or $r.placed -gt $r.upper -or
            $r.upper -gt $r.demand) { throw "Invalid matrix row: $name $($r.case)" }
        $byCase[$r.case] = $r
    }
    return $byCase
}
$baseline = ReadMatrix $BaselineName 'results.json'
$unified = ReadMatrix $UnifiedName 'results.json'
$previous = ReadMatrix $PreviousName 'results.json'
$fresh = ReadMatrix $RunName 'results.json'
$best = ReadMatrix $BestName 'best.json'
$all = @($baseline,$unified,$previous,$fresh,$best)
$cases = @(for ($i=1;$i -le 30;$i++) { 'course-{0:D2}' -f $i })
$rows = @(foreach ($case in $cases) {
    $r = $fresh[$case]
    $w = $best[$case]
    if (-not $r.preview -or $r.inputSHA256 -notmatch '^[0-9a-f]{64}$' -or
        $r.preview.firstPlaced -gt $r.placed -or $r.preview.firstSeconds -gt $r.wallSeconds -or
        $r.preview.upper -ne $r.upper -or $r.upper -lt $w.placed -or $r.preview.solverResponses -gt $r.preview.solverCalls) {
        throw "Invalid fresh preview telemetry: $case"
    }
    foreach ($matrix in $all) {
        $p = $matrix[$case]
        if (-not $p) { throw "Missing case: $case" }
        foreach ($field in @('demand','patients','periods','stayDays','load','fixture','staggerDays','absenceDays','externalBlocks')) {
            if ($p.$field -ne $r.$field) { throw "Input mismatch: $case $field" }
        }
        if (($p.inputSHA256 -and $p.inputSHA256 -ne $r.inputSHA256) -or $p.placed -gt $w.upper) {
            throw "Fingerprint or independent bound mismatch: $case"
        }
    }
    [pscustomobject][ordered]@{
        case=$case; demand=$r.demand; historicalUpper=$w.upper
        baselinePlaced=$baseline[$case].placed; baselineSeconds=$baseline[$case].wallSeconds
        unifiedPlaced=$unified[$case].placed; unifiedSeconds=$unified[$case].wallSeconds
        previousPlaced=$previous[$case].placed; previousSeconds=$previous[$case].wallSeconds
        fallbackPlaced=$r.preview.fallbackPlaced; fallbackSeconds=$r.preview.fallbackSeconds
        goImprovedPlaced=$r.preview.goImprovedPlaced; goImproveSeconds=$r.preview.goImproveSeconds
        firstPlaced=$r.preview.firstPlaced; firstSeconds=$r.preview.firstSeconds
        previewPlaced=$r.placed; previewSeconds=$r.wallSeconds; previewUpper=$r.upper
        historicalBest=$w.placed; gapToUpper=$w.upper-$r.placed
        solverCalls=$r.preview.solverCalls; solverResponses=$r.preview.solverResponses
        roomBoundRows=$r.preview.roomBoundRows; peakMiB=$r.peakMiB
    }
})
function Stats($matrix, [string]$name) {
    $a = @($cases | ForEach-Object { $matrix[$_] })
    $times = @($a | ForEach-Object { [double]$_.wallSeconds } | Sort-Object)
    $m = $times | Measure-Object -Sum -Average -Maximum
    $placed = ($a | Measure-Object placed -Sum).Sum
    $upper = ($rows | Measure-Object historicalUpper -Sum).Sum
    return [ordered]@{
        name=$name; placed=$placed; unresolved=$upper-$placed
        fullCourses=@($a | Where-Object {$_.placed -eq $_.demand}).Count
        atHistoricalUpper=@($a | Where-Object {$_.placed -eq $best[$_.case].upper}).Count
        under10=@($a | Where-Object {$_.wallSeconds -le 10}).Count
        meanSeconds=[math]::Round($m.Average,3)
        medianSeconds=[math]::Round(($times[14]+$times[15])/2,3)
        p90Seconds=[math]::Round($times[26],3)
        maxSeconds=[math]::Round($m.Maximum,3)
        totalSeconds=[math]::Round($m.Sum,3)
        peakMiB=($a | Measure-Object peakMiB -Maximum).Maximum
    }
}
$summary = [ordered]@{
    demand=($rows | Measure-Object demand -Sum).Sum
    historicalUpper=($rows | Measure-Object historicalUpper -Sum).Sum
    historicalBest=($rows | Measure-Object historicalBest -Sum).Sum
    baseline=Stats $baseline $BaselineName
    unified=Stats $unified $UnifiedName
    previous=Stats $previous $PreviousName
    preview=Stats $fresh $RunName
    firstPlaced=($rows | Measure-Object firstPlaced -Sum).Sum
    firstMeanSeconds=[math]::Round(($rows | Measure-Object firstSeconds -Average).Average,3)
    fallbackPlaced=($rows | Measure-Object fallbackPlaced -Sum).Sum
    fallbackMeanSeconds=[math]::Round(($rows | Measure-Object fallbackSeconds -Average).Average,3)
    goImprovedPlaced=($rows | Measure-Object goImprovedPlaced -Sum).Sum
    solverCalls=($rows | Measure-Object solverCalls -Sum).Sum
    solverResponses=($rows | Measure-Object solverResponses -Sum).Sum
    roomBoundRows=($rows | Measure-Object roomBoundRows -Sum).Sum
}
$out = Join-Path (Join-Path $root $RunName) 'comparison'
if (Test-Path -LiteralPath $out) { throw "Comparison already exists: $out" }
New-Item -ItemType Directory -Path $out | Out-Null
$rows | Export-Csv -NoTypeInformation -Encoding UTF8 (Join-Path $out 'per-case.csv')
$summary | ConvertTo-Json -Depth 8 | Set-Content -Encoding UTF8 (Join-Path $out 'summary.json')
Write-Output "PREVIEW_COMPARISON_JSON $($summary | ConvertTo-Json -Depth 8 -Compress)"
