param(
    [Parameter(Mandatory=$true)][string]$RunName,
    [Parameter(Mandatory=$true)][string]$BestName,
    [string]$BaselineName = 'full30_pack1_seed1'
)
$ErrorActionPreference = 'Stop'
$root = Join-Path $PSScriptRoot 'benchmark30_results'
foreach ($name in @($RunName,$BestName,$BaselineName)) {
    if ($name -notmatch '^[a-zA-Z0-9_-]+$') { throw 'Invalid run name' }
}
$dir = Join-Path $root $RunName
$settings = Get-Content -LiteralPath (Join-Path $dir 'settings.json') -Raw | ConvertFrom-Json
if ($settings.incumbentRunName -or $settings.unifiedSeconds -le 0) { throw 'Expected a fresh unified run' }
$rows = Get-Content -LiteralPath (Join-Path $dir 'results.json') -Raw | ConvertFrom-Json
$old = Get-Content -LiteralPath (Join-Path (Join-Path $root $BaselineName) 'results.json') -Raw | ConvertFrom-Json
$best = Get-Content -LiteralPath (Join-Path (Join-Path $root $BestName) 'best.json') -Raw | ConvertFrom-Json
if ($rows.Count -ne 30 -or $old.Count -ne 30 -or $best.Count -ne 30) { throw 'Incomplete course matrix' }
$comparisons = @(foreach ($row in ($rows | Sort-Object case)) {
    $base = @($old | Where-Object { $_.case -eq $row.case })
    $winner = @($best | Where-Object { $_.case -eq $row.case })
    if ($base.Count -ne 1 -or $winner.Count -ne 1) { throw "Duplicate or missing case: $($row.case)" }
    $base = $base[0]; $winner = $winner[0]
    foreach ($field in @('demand','patients','periods','stayDays','load','fixture','staggerDays','absenceDays','externalBlocks')) {
        if ($row.$field -ne $base.$field -or $row.$field -ne $winner.$field) { throw "Mismatched input $($row.case) $field" }
    }
    if (($winner.inputSHA256 -and $winner.inputSHA256 -ne $row.inputSHA256) -or
        ($base.inputSHA256 -and $base.inputSHA256 -ne $row.inputSHA256) -or
        $row.inputSHA256 -notmatch '^[0-9a-f]{64}$' -or
        -not $row.validated -or -not $row.unified -or
        $row.unified.budgetSeconds -ne $settings.unifiedSeconds -or
        $row.unified.firstPassSeconds -le 0 -or $row.unified.firstPassSeconds -gt $row.wallSeconds -or
        $row.unified.firstPassPlaced -lt 0 -or $row.unified.firstPassPlaced -gt $row.placed -or
        $winner.upper -lt $row.placed -or $winner.placed -lt $row.placed) { throw "Invalid result $($row.case)" }
    [pscustomobject][ordered]@{
        case=$row.case
        demand=$row.demand
        upper=$winner.upper
        baselinePlaced=$base.placed
        baselineSeconds=$base.wallSeconds
        firstPlaced=$row.unified.firstPassPlaced
        firstSeconds=$row.unified.firstPassSeconds
        finalPlaced=$row.placed
        finalSeconds=$row.wallSeconds
        bestPlaced=$winner.placed
        unresolved=$winner.upper-$row.placed
        gapToBest=$winner.placed-$row.placed
        peakMiB=$row.peakMiB
    }
})
if (@($comparisons | Select-Object -ExpandProperty case -Unique).Count -ne 30) { throw 'Duplicate case' }
function Timing($field) {
    $times = @($comparisons | ForEach-Object { [double]$_.$field } | Sort-Object)
    $m = $times | Measure-Object -Sum -Average -Maximum
    return [ordered]@{
        sum=[math]::Round($m.Sum,3)
        mean=[math]::Round($m.Average,3)
        median=[math]::Round(($times[14]+$times[15])/2,3)
        p90=[math]::Round($times[26],3)
        maximum=[math]::Round($m.Maximum,3)
    }
}
$summary = [ordered]@{
    courses=30
    demand=($comparisons | Measure-Object demand -Sum).Sum
    upper=($comparisons | Measure-Object upper -Sum).Sum
    baselinePlaced=($comparisons | Measure-Object baselinePlaced -Sum).Sum
    firstPlaced=($comparisons | Measure-Object firstPlaced -Sum).Sum
    finalPlaced=($comparisons | Measure-Object finalPlaced -Sum).Sum
    bestPlaced=($comparisons | Measure-Object bestPlaced -Sum).Sum
    finalUnresolved=($comparisons | Measure-Object unresolved -Sum).Sum
    baselineAtUpper=@($comparisons | Where-Object {$_.baselinePlaced -eq $_.upper}).Count
    firstAtUpper=@($comparisons | Where-Object {$_.firstPlaced -eq $_.upper}).Count
    finalAtUpper=@($comparisons | Where-Object {$_.finalPlaced -eq $_.upper}).Count
    finalUnder10=@($comparisons | Where-Object {$_.finalSeconds -le 10}).Count
    firstUnder10=@($comparisons | Where-Object {$_.firstSeconds -le 10}).Count
    finalMatchesBest=@($comparisons | Where-Object {$_.gapToBest -eq 0}).Count
    maxPeakMiB=($comparisons | Measure-Object peakMiB -Maximum).Maximum
    baselineTiming=Timing 'baselineSeconds'
    firstTiming=Timing 'firstSeconds'
    finalTiming=Timing 'finalSeconds'
}
$report = Join-Path $dir 'comparison'
if (Test-Path -LiteralPath $report) { throw "Report already exists: $report" }
New-Item -ItemType Directory -Path $report | Out-Null
$comparisons | Export-Csv -Path (Join-Path $report 'per-case.csv') -Encoding UTF8 -NoTypeInformation
$summary | ConvertTo-Json -Depth 6 | Set-Content -Encoding UTF8 (Join-Path $report 'summary.json')
$md = New-Object System.Collections.Generic.List[string]
[void]$md.Add('# Fresh unified search comparison')
[void]$md.Add('')
[void]$md.Add('The fresh unified run starts without saved incumbents. Its first phase ends before joint proofs, extended recovery and final comfort. The old baseline timing includes its entire search and comfort. The final columns are the comparable complete-run measurements; resource sharing and differing search budgets limit isolated speed conclusions.')
[void]$md.Add('')
[void]$md.Add('| Case | Demand | Proven upper | Old placed | Old s | First placed | First s | Final placed | Final s | Best placed |')
[void]$md.Add('|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|')
$culture = [Globalization.CultureInfo]::InvariantCulture
foreach ($r in $comparisons) {
    $a=([double]$r.baselineSeconds).ToString('0.00',$culture)
    $b=([double]$r.firstSeconds).ToString('0.00',$culture)
    $c=([double]$r.finalSeconds).ToString('0.00',$culture)
    [void]$md.Add("| $($r.case) | $($r.demand) | $($r.upper) | $($r.baselinePlaced) | $a | $($r.firstPlaced) | $b | $($r.finalPlaced) | $c | $($r.bestPlaced) |")
}
[void]$md.Add('')
[void]$md.Add("Placed: baseline $($summary.baselinePlaced), unified first $($summary.firstPlaced), unified final $($summary.finalPlaced), best historical $($summary.bestPlaced). Proven upper $($summary.upper).")
[void]$md.Add("Mean seconds: baseline $($summary.baselineTiming.mean), unified first $($summary.firstTiming.mean), unified final $($summary.finalTiming.mean).")
$md | Set-Content -Encoding UTF8 (Join-Path $report 'report.md')
Write-Output "UNIFIED_COMPARISON_JSON $($summary | ConvertTo-Json -Depth 6 -Compress)"
