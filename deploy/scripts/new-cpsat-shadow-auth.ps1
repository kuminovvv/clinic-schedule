param([Parameter(Mandatory=$true)][string]$Directory)
# Windows PowerShell 5.1. Creates a NEW private directory outside Git.
# Never prints plaintext Bearer tokens or writes them into Compose environment.
$ErrorActionPreference='Stop'
$full=[IO.Path]::GetFullPath($Directory)
if(![IO.Path]::IsPathRooted($Directory)){throw 'Supply an absolute directory path'}
if(Test-Path -LiteralPath $full){throw 'Refusing to overwrite existing auth directory'}
for($check=[IO.DirectoryInfo]::new([IO.Path]::GetDirectoryName($full));$check -ne $null;$check=$check.Parent){
    if(Test-Path -LiteralPath (Join-Path $check.FullName '.git')){throw 'Refusing to place authentication material inside a Git repository'}
}
$id=[Security.Principal.WindowsIdentity]::GetCurrent()
$acl=New-Object Security.AccessControl.DirectorySecurity
$acl.SetAccessRuleProtection($true,$false)
$rule=New-Object Security.AccessControl.FileSystemAccessRule($id.User,'FullControl','ContainerInherit, ObjectInherit','None','Allow')
$acl.AddAccessRule($rule)
New-Item -ItemType Directory -Path $full | Out-Null
(Get-Item -LiteralPath $full).SetAccessControl($acl)
$rng=[Security.Cryptography.RandomNumberGenerator]::Create()
$hashAlg=[Security.Cryptography.SHA256]::Create()
try {
    $accounts=@()
    $secrets=@()
    foreach($spec in @(@{id='shadow_runner';role='preview_runner'},@{id='shadow_auditor';role='auditor'})){
        $random=New-Object byte[] 48
        $rng.GetBytes($random)
        $token=(-join ($random | ForEach-Object { $_.ToString('x2') }))
        $digest=$hashAlg.ComputeHash([Text.Encoding]::ASCII.GetBytes($token))
        $hash=(-join ($digest | ForEach-Object { $_.ToString('x2') }))
        $accounts+=@{id=$spec.id;role=$spec.role;token_sha256=$hash}
        $secrets+=($spec.id+'='+$token)
    }
    $utf8=New-Object System.Text.UTF8Encoding($false)
    [IO.File]::WriteAllText((Join-Path $full 'shadow-auth.json'),(@{users=$accounts}|ConvertTo-Json -Depth 4),$utf8)
    [IO.File]::WriteAllLines((Join-Path $full 'shadow-tokens.private.txt'),[string[]]$secrets,$utf8)
    'SHADOW_CREDENTIAL_FILES_CREATED_NO_TOKENS_PRINTED'
} finally {
    $rng.Dispose()
    $hashAlg.Dispose()
}
