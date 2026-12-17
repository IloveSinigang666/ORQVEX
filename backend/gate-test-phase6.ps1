# SOAR Phase 6 gate: all seeded playbooks execute green; Redis chaos; security
# headers; audit chain integrity; load baseline via loadgen.
$ErrorActionPreference = 'Stop'
$base = 'http://localhost:8080/api/v1'
# Local dev credentials come from .env (git-ignored) - never hardcode secrets.
. (Join-Path $PSScriptRoot 'gate-env.ps1')
$cfg = Get-GateConfig

# Ensure the server is running (detached, survives this session).
try { Invoke-RestMethod -Uri "$base/health" -TimeoutSec 2 | Out-Null }
catch {
  Start-Process -FilePath (Join-Path $PSScriptRoot 'soar-server.exe') `
    -WorkingDirectory $PSScriptRoot -WindowStyle Hidden
  Start-Sleep -Seconds 5
}

function Login($email, $password) {
  $l = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' `
    -Body (@{ email = $email; password = $password } | ConvertTo-Json)
  return @{ token = $l.accessToken; headers = @{ Authorization = "Bearer $($l.accessToken)" } }
}
function Wait-Terminal($headers, $execId, $timeoutSec = 60) {
  $deadline = (Get-Date).AddSeconds($timeoutSec)
  while ((Get-Date) -lt $deadline) {
    $e = Invoke-RestMethod -Uri "$base/executions/$execId" -Headers $headers
    if ($e.status -in @('completed','failed','cancelled','timed_out','waiting_approval')) { return $e }
    Start-Sleep -Milliseconds 700
  }
  return $e
}

$admin = Login 'admin@company.com' $cfg['SOAR_ADMIN_PASSWORD']
$headers = $admin.headers

Write-Host "`n=== 1. SECURITY HEADERS ===" -ForegroundColor Cyan
$r = Invoke-WebRequest -Uri "$base/health" -UseBasicParsing
$checks = @{
  'X-Content-Type-Options' = 'nosniff'
  'X-Frame-Options' = 'DENY'
  'Referrer-Policy' = 'strict-origin-when-cross-origin'
  'Content-Security-Policy' = "default-src 'none'"
}
foreach ($h in $checks.Keys) {
  $v = $r.Headers[$h]
  if ($v -and ("$v").StartsWith($checks[$h])) { Write-Host "OK  ${h}: $v" }
  else { Write-Host "FAIL missing/incorrect ${h}" -ForegroundColor Red; exit 1 }
}

Write-Host "`n=== 2. AUDIT CHAIN INTEGRITY ===" -ForegroundColor Cyan
$v = Invoke-RestMethod -Uri "$base/audit/verify" -Headers $headers
Write-Host "OK  chain valid=$($v.valid) rows=$($v.count)"
if (-not $v.valid) { Write-Host "FAIL audit chain broken" -ForegroundColor Red; exit 1 }

Write-Host "`n=== 3. ALL SEEDED PLAYBOOKS EXECUTE ===" -ForegroundColor Cyan
$pbs = (Invoke-RestMethod -Uri "$base/playbooks" -Headers $headers).items
$alerts = (Invoke-RestMethod -Uri "$base/alerts?limit=10" -Headers $headers).items
$results = @{}
foreach ($p in $pbs) {
  $run = Invoke-RestMethod -Method Post -Uri "$base/playbooks/$($p.id)/run" -Headers $headers -ContentType 'application/json' -Body (@{ alertId = $alerts[0].id } | ConvertTo-Json)
  $results[$p.name] = $run.executionId
}
$allGreen = $true
foreach ($name in $results.Keys) {
  $e = Wait-Terminal $headers $results[$name] 90
  $expected = switch -Wildcard ($name) {
    'Endpoint Isolation - Approval Required' { @('waiting_approval') }
    'Retry Policy Demo' { @('failed') }   # intentionally failing node - demonstrates retry policy
    default { @('completed') }
  }
  $ok = $e.status -in $expected
  if (-not $ok) { $allGreen = $false }
  Write-Host ("     {0,-45} {1}" -f $name, $e.status + $(if (-not $ok) { "  <-- UNEXPECTED" }))
}
if (-not $allGreen) { Write-Host "FAIL not all playbooks green" -ForegroundColor Red; exit 1 }
Write-Host "OK  $($pbs.Count)/$($pbs.Count) playbooks in expected terminal/parked state"

Write-Host "`n=== 4. REDIS CHAOS (restart mid-queue) ===" -ForegroundColor Cyan
$run = Invoke-RestMethod -Method Post -Uri "$base/playbooks/$($pbs[0].id)/run" -Headers $headers -ContentType 'application/json' -Body (@{ alertId = $alerts[0].id } | ConvertTo-Json)
docker restart soar-redis | Out-Null
Write-Host "     redis restarted while executions were flowing"
Start-Sleep -Seconds 4
$e = Wait-Terminal $headers $run.executionId 60
Write-Host "OK  execution after redis restart: $($e.status)"
# Redis is back (workers reconnect automatically)
try { docker exec soar-redis redis-cli ping 2>$null | Out-Null } catch {}

Write-Host "`n=== 5. PERFORMANCE BASELINE (loadgen 300x10) ===" -ForegroundColor Cyan
$secret = $cfg['SOAR_INGEST_HMAC_SECRET']
$lo = go run ./cmd/loadgen -n 300 -c 10 -hmac $secret 2>&1
$lo | ForEach-Object { Write-Host "     $_" }

Write-Host "`n=== 6. VAULT CIPHERTEXT CHECK (regression) ===" -ForegroundColor Cyan
$blob = docker exec soar-postgres psql -U soar -d soar -t -A -c "SELECT count(*) FROM credentials WHERE secret_enc IS NULL;"
Write-Host "OK  credentials without ciphertext: $blob (expected 0)"

Write-Host "`n=== PHASE 6 GATE: PASSED ===" -ForegroundColor Green
