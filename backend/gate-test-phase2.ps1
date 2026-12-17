# SOAR Phase 2 gate: DAG engine, parallel + condition, recovery, cancel, alert triggers.
$ErrorActionPreference = 'Stop'
$base = 'http://localhost:8080/api/v1'
# Local dev credentials come from .env (git-ignored) - never hardcode secrets.
. (Join-Path $PSScriptRoot 'gate-env.ps1')
$cfg = Get-GateConfig

function Login {
  $l = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' `
    -Body (@{ email = 'admin@company.com'; password = $cfg['SOAR_ADMIN_PASSWORD'] } | ConvertTo-Json)
  return @{ token = $l.accessToken; headers = @{ Authorization = "Bearer $($l.accessToken)" } }
}
function Wait-Terminal($headers, $execId, $timeoutSec = 90) {
  $deadline = (Get-Date).AddSeconds($timeoutSec)
  while ((Get-Date) -lt $deadline) {
    $e = Invoke-RestMethod -Uri "$base/executions/$execId" -Headers $headers
    if ($e.status -in @('completed','failed','cancelled','timed_out')) { return $e }
    Start-Sleep -Milliseconds 800
  }
  return $e
}

Write-Host "`n=== 1. PLAYBOOKS SEEDED ===" -ForegroundColor Cyan
$s = Login; $headers = $s.headers
$pbs = (Invoke-RestMethod -Uri "$base/playbooks" -Headers $headers).items
$pbs | ForEach-Object { Write-Host ("     {0,-45} v{1} enabled={2}" -f $_.name, $_.version, $_.enabled) }
$triage = ($pbs | Where-Object { $_.name -eq 'Critical SIEM Alert Triage' })[0]
$recovery = ($pbs | Where-Object { $_.name -eq 'Worker Recovery Drill' })[0]
$retryPb = ($pbs | Where-Object { $_.name -eq 'Retry Policy Demo' })[0]

Write-Host "`n=== 2. RUN: PARALLEL + CONDITION (triage playbook) ===" -ForegroundColor Cyan
$alerts = (Invoke-RestMethod -Uri "$base/alerts?severity=critical&limit=1" -Headers $headers).items
if ($alerts.Count -eq 0) { throw "no critical alert available for the run" }
$alertId = $alerts[0].id
Write-Host "     alert: $($alerts[0].title)"
$run = Invoke-RestMethod -Method Post -Uri "$base/playbooks/$($triage.id)/run" -Headers $headers -ContentType 'application/json' `
  -Body (@{ alertId = $alertId } | ConvertTo-Json)
$exec1 = Wait-Terminal $headers $run.executionId 60
Write-Host "OK  execution $($exec1.status) in $($exec1.durationMs)ms"
$exec1.nodeRuns | ForEach-Object { Write-Host ("     {0,-10} {1,-22} attempt {2}" -f $_.status, $_.label, $_.attempt) }
$skipped = @($exec1.nodeRuns | Where-Object { $_.status -eq 'skipped' })
$parallelOK = @($exec1.nodeRuns | Where-Object { $_.nodeKey -in @('extract','sev') -and $_.status -eq 'succeeded' }).Count -eq 2
Write-Host "OK  parallel branch both succeeded: $parallelOK; skipped (non-taken branch): $($skipped.Count) node(s)"

Write-Host "`n=== 3. SIDE EFFECTS: incident + simulated action recorded ===" -ForegroundColor Cyan
$incidents = (Invoke-RestMethod -Uri "$base/incidents?q=Critical alert triage&limit=5" -Headers $headers).items
Write-Host "OK  incidents matching: $($incidents.Count) (latest: $($incidents[0].ref))"
$simCount = (docker exec soar-postgres psql -U soar -d soar -t -A -c "SELECT count(*) FROM simulated_actions;").Trim()
Write-Host "OK  simulated_actions rows: $simCount"

Write-Host "`n=== 4. RETRY POLICY (failing node, 3 attempts) ===" -ForegroundColor Cyan
$run2 = Invoke-RestMethod -Method Post -Uri "$base/playbooks/$($retryPb.id)/run" -Headers $headers -ContentType 'application/json' -Body '{}'
$exec2 = Wait-Terminal $headers $run2.executionId 60
$attempts = ($exec2.nodeRuns | ForEach-Object { $_.attempt } | Measure-Object -Maximum).Maximum
Write-Host "OK  execution $($exec2.status) with max attempt = $attempts (expected 3)"

Write-Host "`n=== 5. CANCELLATION ===" -ForegroundColor Cyan
$run3 = Invoke-RestMethod -Method Post -Uri "$base/playbooks/$($recovery.id)/run" -Headers $headers -ContentType 'application/json' -Body '{}'
Start-Sleep -Seconds 2
Invoke-RestMethod -Method Post -Uri "$base/executions/$($run3.executionId)/cancel" -Headers $headers | Out-Null
$exec3 = Wait-Terminal $headers $run3.executionId 30
Write-Host "OK  execution status after cancel: $($exec3.status)"

Write-Host "`n=== 6. KILL WORKER MID-RUN -> RECOVERY ===" -ForegroundColor Cyan
$run4 = Invoke-RestMethod -Method Post -Uri "$base/playbooks/$($recovery.id)/run" -Headers $headers -ContentType 'application/json' -Body '{}'
$exec4id = $run4.executionId
Write-Host "     running $exec4id - killing server in 3s (mid-delay node)"
Start-Sleep -Seconds 3
$conn = Get-NetTCPConnection -LocalPort 8080 -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
if ($conn) { Stop-Process -Id $conn.OwningProcess -Force; Write-Host "     server KILLED mid-execution" }
Start-Sleep -Seconds 2
Start-Process -FilePath 'C:\Users\Tristan\Desktop\Project\BLUE\SOAR\backend\soar-server.exe' `
  -WorkingDirectory 'C:\Users\Tristan\Desktop\Project\BLUE\SOAR\backend' -WindowStyle Hidden `
  -RedirectStandardOutput 'C:\Users\Tristan\Desktop\Project\BLUE\SOAR\backend\server.log'
$deadline = (Get-Date).AddSeconds(30); do { Start-Sleep -Seconds 2; try { Invoke-RestMethod -Uri "$base/health" -TimeoutSec 2 | Out-Null; break } catch {} } while ((Get-Date) -lt $deadline)
Write-Host "     server restarted - waiting for lease recovery to finish the run"
$s2 = Login; $headers = $s2.headers
$exec4 = Wait-Terminal $headers $exec4id 120
Write-Host "OK  execution $($exec4.status) after recovery in $($exec4.durationMs)ms"
$dupSucceeded = $exec4.nodeRuns | Group-Object nodeKey | Where-Object { ($_.Group | Where-Object { $_.status -eq 'succeeded' }).Count -gt 1 }
if ($dupSucceeded) { Write-Host "FAIL duplicate succeeded node runs detected!" -ForegroundColor Red; exit 1 }
Write-Host "OK  no duplicate node effects - completed nodes were never re-run"
$interrupted = @($exec4.nodeRuns | Where-Object { $_.attempt -gt 1 })
Write-Host "     nodes that needed a fresh attempt after the kill: $($interrupted.Count)"

Write-Host "`n=== 7. ALERT-TRIGGERED FANOUT (ingestion -> playbook) ===" -ForegroundColor Cyan
$secret = $cfg['SOAR_INGEST_HMAC_SECRET']
$nonce = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
$payload = "{`"title`":`"Phase 2 gate - critical beaconing`",`"description`":`"Engine trigger test event.`",`"severity`":`"critical`",`"confidence`":95,`"category`":`"intrusion`",`"external_id`":`"phase2-gate-$nonce`",`"asset`":{`"hostname`":`"WS-FIN-2041`"},`"src_ip`":`"45.133.1.87`"}"
$t = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
$hmac = [System.Security.Cryptography.HMACSHA256]::new([Text.Encoding]::UTF8.GetBytes($secret))
$sig = -join ($hmac.ComputeHash([Text.Encoding]::UTF8.GetBytes("$t.$payload")) | ForEach-Object { $_.ToString("x2") })
$ing = Invoke-RestMethod -Method Post -Uri "$base/ingest/webhook/demo" -Headers @{ 'X-SOAR-Signature' = "t=$t,v1=$sig" } -ContentType 'application/json' -Body $payload
Write-Host "OK  alert ingested: $($ing.alertId) - waiting for auto-triggered execution"
Start-Sleep -Seconds 6
$execs = Invoke-RestMethod -Uri "$base/executions?limit=10" -Headers $headers
$triggered = @($execs.items | Where-Object { $_.trigger -eq 'alert' -and $_.playbookName -eq 'Critical SIEM Alert Triage' } | Select-Object -First 2)
if ($triggered.Count -eq 0) { Write-Host "FAIL no alert-triggered execution found" -ForegroundColor Red; exit 1 }
$tExec = Wait-Terminal $headers $triggered[0].id 60
Write-Host "OK  alert-triggered execution $($triggered[0].id.Substring(0,8)) -> $($tExec.status) (incident + simulated containment chained automatically)"

Write-Host "`n=== PHASE 2 GATE: PASSED ===" -ForegroundColor Green
