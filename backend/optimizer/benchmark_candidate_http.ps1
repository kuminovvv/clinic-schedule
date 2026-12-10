param([string]$RunName = 'candidate_http_integration1', [switch]$LiveOnly, [switch]$SeriesOnly, [switch]$SelectOnly, [switch]$StandaloneRC, [switch]$ReleaseRound, [switch]$MergeAMO, [switch]$CompactLinks, [switch]$CompactFrequency, [ValidateSet('off','control','quick','lp-lite','combined')][string]$Portfolio='off')
$ErrorActionPreference = 'Stop'
if ($RunName -notmatch '^[a-z0-9_-]+$') { throw 'Unsafe RunName' }
if ($LiveOnly -and $SeriesOnly) { throw 'Select only one test group' }
if ($SelectOnly -and ($LiveOnly -or $SeriesOnly -or $ReleaseRound -or $MergeAMO -or $CompactLinks -or $CompactFrequency -or $Portfolio -ne 'off')) { throw 'SelectOnly requires an isolated default-profile test' }
if ($StandaloneRC -and !$SelectOnly) { throw 'StandaloneRC requires SelectOnly and the disposable database fixture' }
if ($ReleaseRound -and !$SeriesOnly) { throw 'ReleaseRound requires SeriesOnly' }
if ($MergeAMO -and (!$SeriesOnly -or $ReleaseRound)) { throw 'MergeAMO requires SeriesOnly without ReleaseRound' }
if ($CompactLinks -and (!$SeriesOnly -or $ReleaseRound -or $MergeAMO)) { throw 'CompactLinks requires isolated SeriesOnly' }
if ($CompactFrequency -and (!$SeriesOnly -or $ReleaseRound -or $MergeAMO -or $CompactLinks)) { throw 'CompactFrequency requires isolated SeriesOnly' }
if ($Portfolio -ne 'off' -and (!$SeriesOnly -or $MergeAMO -or $CompactLinks -or $CompactFrequency -or ([bool]$ReleaseRound -ne ($Portfolio -eq 'combined')))) { throw 'Portfolio requires isolated SeriesOnly; combined requires ReleaseRound' }
$backend=(Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$optimizer=(Resolve-Path $PSScriptRoot).Path
$output=Join-Path $optimizer "hard15_results/$RunName"
$running=@(docker ps -q)
if ($LASTEXITCODE -ne 0 -or $running.Count) { throw 'Docker unavailable or other containers running' }
if ([long](Get-CimInstance Win32_OperatingSystem).FreePhysicalMemory -lt 3500000) { throw 'Insufficient host memory for API + disposable PostgreSQL' }
& (Join-Path $optimizer 'benchmark_hard15.ps1') -PreflightOnly -RunName $RunName
$goTemp=(& go env GOTMPDIR | Out-String).Trim()
if ($LASTEXITCODE -ne 0 -or !$goTemp) { throw 'External Go staging required' }
$root=Join-Path $goTemp 'hard15-staging'
$item=Get-Item -LiteralPath $root
if (!$item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) { throw 'Invalid staging root' }
$temporary=Join-Path $root ('.tmp-hard15-'+$RunName)
if ((Test-Path -LiteralPath $temporary) -or (Test-Path -LiteralPath $output)) { throw 'Run paths already exist' }
$networkName='clinic-candidate-http-'+$RunName
$dbName='clinic-candidate-db-'+$RunName
$networkID=$null;$dbID=$null
$savedGOOS=$env:GOOS;$savedGOARCH=$env:GOARCH;$savedCGO=$env:CGO_ENABLED
New-Item -ItemType Directory -Path $temporary | Out-Null
New-Item -ItemType Directory -Path $output | Out-Null
try {
    Push-Location $backend
    try {
        $env:GOOS='linux';$env:GOARCH='amd64';$env:CGO_ENABLED='0'
        $binary=Join-Path $temporary 'candidate.test'
        go test -c -o $binary ./cmd/api
        if ($LASTEXITCODE -ne 0) { throw 'Linux build failed' }
    } finally { Pop-Location;$env:GOOS=$savedGOOS;$env:GOARCH=$savedGOARCH;$env:CGO_ENABLED=$savedCGO }
    $networkID=(& docker network create --internal $networkName | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or $networkID -notmatch '^[a-f0-9]{64}$') { $networkID=$null;throw 'Network creation failed' }
    $dbID=(& docker run -d --name $dbName --network $networkID --network-alias clinic-cpsat-unit-db --cpus=1 --memory=256m --memory-swap=256m --tmpfs '/var/lib/postgresql/data:rw,size=192m' -e POSTGRES_DB=clinic_cpsat_preview -e POSTGRES_USER=fixture -e POSTGRES_PASSWORD=disposable-local-only postgres:17-alpine -c shared_buffers=32MB -c max_connections=12 | Out-String).Trim()
    if ($LASTEXITCODE -ne 0 -or $dbID -notmatch '^[a-f0-9]{64}$') { $dbID=$null;throw 'Disposable database start failed' }
    $ready=$false
    for($i=0;$i -lt 40;$i++){
        & docker exec $dbID pg_isready -h 127.0.0.1 -U fixture -d clinic_cpsat_preview | Out-Null
        if($LASTEXITCODE -eq 0){$ready=$true;break}
        Start-Sleep -Milliseconds 500
    }
    if(!$ready){throw 'Disposable database not ready'}
    Write-Output 'ISOLATED_DATABASE_READY'
    $mounts=@('--mount',("type=bind,source=$binary,target=/app/cmd/api/candidate.test,readonly"),
        '--mount',("type=bind,source=$optimizer,target=/app/optimizer,readonly"),
        '--mount',("type=bind,source="+(Join-Path $backend 'migrations')+",target=/app/migrations,readonly"))
    $flags=@{
        CLINIC_CP_CANDIDATE_HTTP='1';CLINIC_TEST_DATABASE_URL='postgres://fixture:disposable-local-only@clinic-cpsat-unit-db:5432/clinic_cpsat_preview?sslmode=disable';
        CLINIC_OPTIMIZER_SCRIPT='/app/optimizer/cpsat_compact.py';CLINIC_CP_PREVIEW_TEST_SOLVER='adaptive';CLINIC_SEGMENT_CHECKPOINT_TEST='1';
        CLINIC_CP_SEARCH_PACKING='1';CLINIC_CP_PREVIEW_SPARSE_FROZEN='1';CLINIC_CP_PREVIEW_FAST_PRESOLVE='1';CLINIC_CP_PREVIEW_CARDINALITY_FOCUS='1';
        CLINIC_CP_PREVIEW_EXTRA_COUNT='1';CLINIC_CP_PREVIEW_RESIDUAL_COMFORT='1';CLINIC_CP_PREVIEW_SEGMENT_DATE_TIME='1';CLINIC_CP_PREVIEW_SEGMENT_ACTIVATE='1';
        CLINIC_CP_PREVIEW_SEGMENT_COMPULSORY='1';CLINIC_CP_PREVIEW_SEGMENT_REUSE='2';CLINIC_CP_PREVIEW_SEGMENT_WORKERS='4';
        CLINIC_CP_PREVIEW_SEGMENT_PARTIAL='1';CLINIC_CP_PREVIEW_SEGMENT_CHECKPOINT='1';CLINIC_CP_PREVIEW_SEGMENT_MEMORY='2';
        CLINIC_CP_PREVIEW_SEGMENT_PROFILE='1';CLINIC_CP_PREVIEW_SEGMENT_FIXED='1';CLINIC_CP_PREVIEW_SEGMENT_LINKED_FIXED='1';
        CLINIC_CP_PREVIEW_FIXED_NEAR_FULL='1';CLINIC_CP_PREVIEW_NEAR_FULL='2';CLINIC_CP_PREVIEW_DAY_QUALITY='1';CLINIC_CP_PREVIEW_FIXED_DAY_QUALITY='1';
        CLINIC_CP_PREVIEW_FAIR_GREEDY='0';CLINIC_CP_PREVIEW_COMFORT_AFTER_FAIRNESS='0';CLINIC_CP_PREVIEW_MEDIUM_LAST_CHANCE='0';CLINIC_CP_PREVIEW_STRICT_NEIGHBOR='0';
        CLINIC_CP_PREVIEW_SEGMENT_ADAPTIVE_WORKERS='0';CLINIC_CP_PREVIEW_HYBRID_EXACT='0';CLINIC_CP_PREVIEW_SEGMENT_RELEASE_ROUND=$(if($ReleaseRound){'1'}else{'0'});CLINIC_CP_PREVIEW_SEGMENT_MERGE_AMO=$(if($MergeAMO){'1'}else{'0'});CLINIC_CP_PREVIEW_SEGMENT_COMPACT_LINKS=$(if($CompactLinks){'1'}else{'0'});CLINIC_CP_PREVIEW_SEGMENT_COMPACT_FREQUENCY=$(if($CompactFrequency){'1'}else{'0'});CLINIC_CP_PREVIEW_SEGMENT_PORTFOLIO=$Portfolio
    }
    $envArgs=@()
    if($StandaloneRC){$flags.CLINIC_CP_RC_STANDALONE='1'}
    foreach($key in $flags.Keys){$envArgs+=@('-e',($key+'='+$flags[$key]))}
    @{network='internal; no published ports';dbImage='postgres:17-alpine';dbMemoryMiB=256;dbCPUs=1;apiImage='clinic-schedule-cpsat-packing:local';apiMemoryMiB=512;apiCPUs=4;previewBudgetSeconds=20;writeTimeoutSeconds=30;admission=1;fixture='synthetic only';workers=4;liveOnly=[bool]$LiveOnly;seriesOnly=[bool]$SeriesOnly;selectOnly=[bool]$SelectOnly;releaseRound=[bool]$ReleaseRound;mergeAMO=[bool]$MergeAMO;compactLinks=[bool]$CompactLinks;compactFrequency=[bool]$CompactFrequency;portfolio=$Portfolio}|ConvertTo-Json|Set-Content -Encoding UTF8 (Join-Path $output 'settings.json')
    $groups=@(
      @{name='candidate-http';regex='^TestCandidatePreview(HTTPIntegration|HTTPCancellation|Gate)$'},
      @{name='existing-api';regex='^(TestCPPreviewReadOnly.*|TestPreviewOnlyServerConfigurationAndRoutes|TestScheduleRegenerationPreservesManualChangesAndRollsBackOnClosures)$'},
      @{name='checkpoint';regex='^TestSegmentCheckpoint'}
    )
    if($LiveOnly){$groups=@(@{name='live-http';regex='^TestCandidatePreviewHTTPLiveSolver$'})}
    if($SeriesOnly){$groups=@(@{name='memory-series';regex='^TestCandidatePreviewHTTPMemorySeries$'})}
    if($SelectOnly){$groups=@(@{name=$(if($StandaloneRC){'standalone-rc'}else{'select-only'});regex='^TestCandidatePreviewSelectOnlyDatabase$'})}
    $failures=@()
    foreach($group in $groups){
        if ([long](Get-CimInstance Win32_OperatingSystem).FreePhysicalMemory -lt 2500000) { throw 'Host memory below run threshold' }
        Write-Output "START $($group.name)"
        $dbBefore=(& docker exec $dbID cat /sys/fs/cgroup/cpu.stat | Out-String)
        if($LASTEXITCODE -ne 0){throw 'Database CPU pre-sample failed'}
        $script='./candidate.test -test.run='''+$group.regex+''' -test.v -test.timeout=200s; code=$?; echo PEAK_BYTES; cat /sys/fs/cgroup/memory.peak; echo MEMORY_EVENTS; cat /sys/fs/cgroup/memory.events; echo CPU_STAT; cat /sys/fs/cgroup/cpu.stat; exit $code'
        $image='clinic-schedule-cpsat-packing:local'
        $hardening=@()
        if($StandaloneRC){
            $image='clinic-schedule-cpsat-preview:rc-local'
            $hardening=@('--read-only','--tmpfs','/tmp:rw,nosuid,nodev,size=128m','--cap-drop','ALL','--security-opt','no-new-privileges:true','--pids-limit','128','--entrypoint','/bin/sh')
        }
        $commandArgs=@('sh','-c',$script)
        if($StandaloneRC){$commandArgs=@('-c',$script)}
        $args=@('run','--rm','--network',$networkID,'--cpus=4','--memory=512m','--memory-swap=512m','-w','/app/cmd/api')+$hardening+$mounts+$envArgs+@($image)+$commandArgs
        $savedErrorAction=$ErrorActionPreference
        $watch=[Diagnostics.Stopwatch]::StartNew()
        try {
            # PowerShell 5.1 converts native stderr into error records even
            # for nonfatal messages. Preserve the log and judge the exit code.
            $ErrorActionPreference='Continue'
            $log=(& docker @args 2>&1)|Out-String
            $code=$LASTEXITCODE
        } finally { $ErrorActionPreference=$savedErrorAction; $watch.Stop() }
        $dbAfter=(& docker exec $dbID sh -c 'echo DB_PEAK_BYTES; cat /sys/fs/cgroup/memory.peak; echo DB_MEMORY_EVENTS; cat /sys/fs/cgroup/memory.events; echo DB_CPU_STAT_AFTER; cat /sys/fs/cgroup/cpu.stat' | Out-String)
        if($LASTEXITCODE -ne 0){throw 'Database resource sample failed'}
        $log += "`nGROUP_WALL_SECONDS`n"+$watch.Elapsed.TotalSeconds.ToString('F3',[Globalization.CultureInfo]::InvariantCulture)+"`nDB_CPU_STAT_BEFORE`n"+$dbBefore+$dbAfter
        $log|Set-Content -Encoding UTF8 (Join-Path $output ($group.name+'.log'))
        Write-Output $log
        if($code -ne 0){$failures+=@($group.name)}
    }
    if($failures.Count){throw ('Candidate test failures: '+($failures -join ', '))}
    Write-Output 'CANDIDATE_HTTP_TESTS_PASS'
} finally {
    if($dbID){& docker rm -f $dbID | Out-Null;if($LASTEXITCODE -ne 0){Write-Warning 'Disposable DB cleanup failed'}}
    if($networkID){& docker network rm $networkID | Out-Null;if($LASTEXITCODE -ne 0){Write-Warning 'Disposable network cleanup failed'}}
    if(Test-Path -LiteralPath $temporary){
        $item=Get-Item -LiteralPath $temporary
        if(!$item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -or $item.FullName -ne $temporary){throw 'Unexpected staging path'}
        Remove-Item -LiteralPath $temporary -Recurse -Force
    }
}
