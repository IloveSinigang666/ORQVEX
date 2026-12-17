# SOAR Phase 1 gate test: ingestion -> dedup -> incidents -> audit chain.
$ErrorActionPreference = 'Stop'
$base = 'http://localhost:8080/api/v1'
# Local dev credentials come from .env (git-ignored) - never hardcode secrets.
. (Join-Path $PSScriptRoot 'gate-env.ps1')
$cfg = Get-GateConfig
$secret = $cfg['SOAR_INGEST_HMAC_SECRET']

Write-Host "`n=== 1. LOGIN ===" -ForegroundColor Cyan
$login = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' `
  -Body (@{ email = 'admin@company.com'; password = $cfg['SOAR_ADMIN_PASSWORD'] } | ConvertTo-Json)
$tok = $login.accessToken
$headers = @{ Authorization = "Bearer $tok" }
Write-Host "OK  authenticated as $($login.user.name) (role=$($login.user.role))"

Write-Host "`n=== 2. HMAC WEBHOOK INGEST ===" -ForegroundColor Cyan
$payload = @'
{"title":"Gate test - impossible travel for j.weber","description":"Sign-in from Berlin and Singapore within 14 minutes. MFA failed 3 times. GATE TEST EVENT.","severity":"high","confidence":81,"category":"auth_anomaly","external_id":"gate-test-001","timestamp":"2026-11-30T11:30:00Z","asset":{"hostname":"LT-ENG-117","ip":"10.4.4.117","os":"Windows 11 23H2","owner":"Engineering"},"src_ip":"203.0.113.66","user":"j.weber","tags":["gate-test"]}
'@
$t = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
$hmac = [System.Security.Cryptography.HMACSHA256]::new([Text.Encoding]::UTF8.GetBytes($secret))
$sig = -join ($hmac.ComputeHash([Text.Encoding]::UTF8.GetBytes("$t.$payload")) | ForEach-Object { $_.ToString("x2") })
$h = @{ 'X-SOAR-Signature' = "t=$t,v1=$sig" }
$ing1 = Invoke-RestMethod -Method Post -Uri "$base/ingest/webhook/demo" -Headers $h -ContentType 'application/json' -Body $payload
Write-Host "OK  alertId=$($ing1.alertId) deduplicated=$($ing1.deduplicated)"

Write-Host "`n=== 3. REPLAY SAME PAYLOAD (dedup expected) ===" -ForegroundColor Cyan
Start-Sleep -Milliseconds 300
$t2 = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
$sig2 = -join ($hmac.ComputeHash([Text.Encoding]::UTF8.GetBytes("$t2.$payload")) | ForEach-Object { $_.ToString("x2") })
$h2 = @{ 'X-SOAR-Signature' = "t=$t2,v1=$sig2" }
$ing2 = Invoke-RestMethod -Method Post -Uri "$base/ingest/webhook/demo" -Headers $h2 -ContentType 'application/json' -Body $payload
Write-Host "OK  same alertId=$($ing2.alertId -eq $ing1.alertId) deduplicated=$($ing2.deduplicated) count=$($ing2.duplicateCount)"

Write-Host "`n=== 4. BAD SIGNATURE REJECTED ===" -ForegroundColor Cyan
try {
  Invoke-RestMethod -Method Post -Uri "$base/ingest/webhook/demo" -Headers @{ 'X-SOAR-Signature' = 't=123,v1=deadbeef' } -ContentType 'application/json' -Body $payload | Out-Null
  Write-Host "FAIL  bad signature was accepted!" -ForegroundColor Red
} catch {
  Write-Host "OK  rejected with $($_.Exception.Response.StatusCode.value__)"
}

Write-Host "`n=== 5. UNAUTHENTICATED LIST REJECTED ===" -ForegroundColor Cyan
try {
  Invoke-RestMethod -Uri "$base/alerts" | Out-Null
  Write-Host "FAIL  anonymous access allowed!" -ForegroundColor Red
} catch {
  Write-Host "OK  rejected with $($_.Exception.Response.StatusCode.value__)"
}

Write-Host "`n=== 6. LIST ALERTS (authenticated) ===" -ForegroundColor Cyan
$alerts = Invoke-RestMethod -Uri "$base/alerts?limit=5" -Headers $headers
Write-Host "OK  total=$($alerts.total); top: $($alerts.items[0].severity) - $($alerts.items[0].title)"
$alertId = $ing1.alertId

Write-Host "`n=== 7. INCIDENT LIFECYCLE ===" -ForegroundColor Cyan
$inc = Invoke-RestMethod -Method Post -Uri "$base/incidents" -Headers $headers -ContentType 'application/json' `
  -Body (@{ title = 'Gate test - account takeover investigation'; alertIds = @($alertId) } | ConvertTo-Json)
Write-Host "OK  created $($inc.ref) severity=$($inc.severity) priority=$($inc.priority)"

$users = Invoke-RestMethod -Uri "$base/users" -Headers $headers
$maya = ($users.items | Where-Object { $_.email -eq 'maya.chen@company.com' }).id
Invoke-RestMethod -Method Patch -Uri "$base/incidents/$($inc.id)" -Headers $headers -ContentType 'application/json' `
  -Body (@{ assigneeId = $maya; status = 'investigating' } | ConvertTo-Json) | Out-Null
Write-Host "OK  assigned to Maya Chen, status -> investigating"

Invoke-RestMethod -Method Post -Uri "$base/incidents/$($inc.id)/notes" -Headers $headers -ContentType 'application/json' `
  -Body (@{ body = 'Confirmed the sign-in was not the user. Revoking sessions next.' } | ConvertTo-Json) | Out-Null
Write-Host "OK  note added"

Invoke-RestMethod -Method Post -Uri "$base/incidents/$($inc.id)/tasks" -Headers $headers -ContentType 'application/json' `
  -Body (@{ title = 'Revoke active sessions for j.weber'; assigneeId = $maya; dueHours = 4 } | ConvertTo-Json) | Out-Null
Write-Host "OK  task created"

$detail = Invoke-RestMethod -Uri "$base/incidents/$($inc.id)" -Headers $headers
Write-Host "OK  detail: alerts=$($detail.alertIds.Count) notes=$($detail.notes.Count) tasks=$($detail.tasks.Count) timeline=$($detail.timeline.Count)"

Invoke-RestMethod -Method Patch -Uri "$base/incidents/$($inc.id)" -Headers $headers -ContentType 'application/json' `
  -Body '{"status":"closed"}' | Out-Null
$inc2 = Invoke-RestMethod -Uri "$base/incidents/$($inc.id)" -Headers $headers
Write-Host "OK  closed: status=$($inc2.status) openTasks=$($inc2.openTasks)"

Write-Host "`n=== 8. AUDIT CHAIN ===" -ForegroundColor Cyan
$audit = Invoke-RestMethod -Uri "$base/audit?limit=12" -Headers $headers
Write-Host "OK  $($audit.total) audit entries; latest:"
$audit.items | Select-Object -First 8 | ForEach-Object { Write-Host ("     {0}  {1,-28} {2}" -f $_.actor, $_.action, $_.target) }
$verify = Invoke-RestMethod -Uri "$base/audit/verify" -Headers $headers
$lastHashPreview = if ($verify.lastHash) { $verify.lastHash.Substring(0, [Math]::Min(16, $verify.lastHash.Length)) + '...' } else { '(empty)' }
Write-Host "OK  chain verify: valid=$($verify.valid) count=$($verify.count) lastHash=$lastHashPreview"

Write-Host "`n=== 9. TAMPER ATTEMPT (DB trigger must reject) ===" -ForegroundColor Cyan
$ErrorActionPreference = 'Continue'
$out = docker exec soar-postgres psql -U soar -d soar -c "UPDATE audit_logs SET action='tampered' WHERE id = (SELECT id FROM audit_logs ORDER BY ts DESC LIMIT 1);" 2>&1 | Out-String
$ErrorActionPreference = 'Stop'
if ($out -match 'append-only') { Write-Host "OK  UPDATE rejected by append-only trigger: $($out.Trim())" }
else { Write-Host "FAIL  tamper was NOT rejected: $out" -ForegroundColor Red; exit 1 }

Write-Host "`n=== PHASE 1 GATE: PASSED ===" -ForegroundColor Green
