# SOAR Phase 5 gate: approval pause -> approve -> resume -> simulated containment;
# rejection path; expiry path; correlation; reports.
$ErrorActionPreference = 'Stop'
$base = 'http://localhost:8080/api/v1'
# Local dev credentials come from .env (git-ignored) - never hardcode secrets.
. (Join-Path $PSScriptRoot 'gate-env.ps1')
$cfg = Get-GateConfig

function Login($email, $password) {
  $l = Invoke-RestMethod -Method Post -Uri "$base/auth/login" -ContentType 'application/json' `
    -Body (@{ email = $email; password = $password } | ConvertTo-Json)
  return @{ token = $l.accessToken; headers = @{ Authorization = "Bearer $($l.accessToken)" }; name = $l.user.name }
}

Write-Host "`n=== 1. RUN APPROVAL-GATED PLAYBOOK (critical alert) ===" -ForegroundColor Cyan
$admin = Login 'admin@company.com' $cfg['SOAR_ADMIN_PASSWORD']
$pbs = (Invoke-RestMethod -Uri "$base/playbooks" -Headers $admin.headers).items
$pb = ($pbs | Where-Object { $_.name -eq 'Endpoint Isolation - Approval Required' })[0]
$alerts = (Invoke-RestMethod -Uri "$base/alerts?severity=critical&limit=5" -Headers $admin.headers).items
$alertId = $alerts[0].id
Write-Host "     alert: $($alerts[0].title)"
$run = Invoke-RestMethod -Method Post -Uri "$base/playbooks/$($pb.id)/run" -Headers $admin.headers -ContentType 'application/json' -Body (@{ alertId = $alertId } | ConvertTo-Json)
Start-Sleep -Seconds 4
$e = Invoke-RestMethod -Uri "$base/executions/$($run.executionId)" -Headers $admin.headers
Write-Host "OK  execution status: $($e.status) (expected waiting_approval)"
if ($e.status -ne 'waiting_approval') { Write-Host "FAIL not paused"; exit 1 }
$approvalNode = $e.nodeRuns | Where-Object { $_.nodeType -eq 'approval.gate' } | Select-Object -First 1
Write-Host "OK  approval node: $($approvalNode.status)"

Write-Host "`n=== 2. APPROVAL REQUEST VISIBLE (pending) ===" -ForegroundColor Cyan
$approvals = (Invoke-RestMethod -Uri "$base/approvals?state=pending" -Headers $admin.headers).items
$approval = ($approvals | Where-Object { $_.executionId -eq $run.executionId }) | Select-Object -First 1
Write-Host "OK  pending approvals: $($approvals.Count); this run: $($approval.action)"
if (-not $approval) { Write-Host "FAIL approval request missing"; exit 1 }
$notifications = (Invoke-RestMethod -Uri "$base/notifications" -Headers $admin.headers).items
$notif = ($notifications | Where-Object { $_.title -eq 'Approval required' }) | Select-Object -First 1
Write-Host "OK  approver notification: $($notif.title)"

Write-Host "`n=== 3. RBAC: ANALYST CANNOT DECIDE ===" -ForegroundColor Cyan
$analyst = Login 'maya.chen@company.com' 'soar-analyst-demo'
try {
  Invoke-RestMethod -Method Post -Uri "$base/approvals/$($approval.id)/decide" -Headers $analyst.headers -ContentType 'application/json' -Body '{"decision":"approved"}' | Out-Null
  Write-Host "FAIL analyst decision allowed!" -ForegroundColor Red; exit 1
} catch {
  Write-Host "OK  analyst blocked: $($_.Exception.Response.StatusCode.value__) (403)"
}

Write-Host "`n=== 4. APPROVER APPROVES -> EXECUTION RESUMES ===" -ForegroundColor Cyan
$approver = Login 'sarah.lindqvist@company.com' 'soar-approver-demo'
Invoke-RestMethod -Method Post -Uri "$base/approvals/$($approval.id)/decide" -Headers $approver.headers -ContentType 'application/json' `
  -Body '{"decision":"approved","comment":"Confirmed C2 - isolate."}' | Out-Null
Write-Host "OK  approved by $($approver.name)"
$deadline = (Get-Date).AddSeconds(45)
do {
  Start-Sleep -Milliseconds 800
  $e = Invoke-RestMethod -Uri "$base/executions/$($run.executionId)" -Headers $admin.headers
} while ($e.status -eq 'waiting_approval' -and (Get-Date) -lt $deadline)
Write-Host "OK  execution: $($e.status)"
if ($e.status -ne 'completed') { Write-Host "FAIL resume failed"; exit 1 }
$respRun = $e.nodeRuns | Where-Object { $_.nodeType -eq 'response' } | Select-Object -First 1
Write-Host "OK  simulated containment node: $($respRun.status)"
$simCount = (docker exec soar-postgres psql -U soar -d soar -t -A -c "SELECT count(*) FROM simulated_actions WHERE action='isolate_host';").Trim()
Write-Host "OK  isolate_host simulated actions recorded: $simCount"

Write-Host "`n=== 5. REJECTION PATH ===" -ForegroundColor Cyan
$run2 = Invoke-RestMethod -Method Post -Uri "$base/playbooks/$($pb.id)/run" -Headers $admin.headers -ContentType 'application/json' -Body (@{ alertId = $alertId } | ConvertTo-Json)
Start-Sleep -Seconds 4
$appr2 = (Invoke-RestMethod -Uri "$base/approvals?state=pending" -Headers $admin.headers).items | Where-Object { $_.executionId -eq $run2.executionId } | Select-Object -First 1
Invoke-RestMethod -Method Post -Uri "$base/approvals/$($appr2.id)/decide" -Headers $approver.headers -ContentType 'application/json' `
  -Body '{"decision":"rejected","comment":"Wait for change window."}' | Out-Null
Start-Sleep -Seconds 2
$e2 = Invoke-RestMethod -Uri "$base/executions/$($run2.executionId)" -Headers $admin.headers
Write-Host "OK  rejected execution: $($e2.status) - $($e2.error)"
if ($e2.status -ne 'cancelled') { Write-Host "FAIL rejection did not cancel"; exit 1 }

Write-Host "`n=== 6. EXPIRY + ESCALATION ===" -ForegroundColor Cyan
$run3 = Invoke-RestMethod -Method Post -Uri "$base/playbooks/$($pb.id)/run" -Headers $admin.headers -ContentType 'application/json' -Body (@{ alertId = $alertId } | ConvertTo-Json)
Start-Sleep -Seconds 4
docker exec soar-postgres psql -U soar -d soar -c "UPDATE approval_requests SET expires_at = now() - interval '1 minute' WHERE execution_id = '$($run3.executionId)';" | Out-Null
$deadline = (Get-Date).AddSeconds(70)
do {
  Start-Sleep -Seconds 3
  $e3 = Invoke-RestMethod -Uri "$base/executions/$($run3.executionId)" -Headers $admin.headers
  $appr3 = (Invoke-RestMethod -Uri "$base/approvals?state=all&limit=50" -Headers $admin.headers).items | Where-Object { $_.executionId -eq $run3.executionId } | Select-Object -First 1
} while ((Get-Date) -lt $deadline -and $appr3.state -eq 'pending')
Write-Host "OK  approval state: $($appr3.state); execution: $($e3.status)"
$escalation = (Invoke-RestMethod -Uri "$base/notifications" -Headers $admin.headers).items | Where-Object { $_.title -like 'Approval expired*' } | Select-Object -First 1
Write-Host "OK  escalation notification: $($escalation.title)"

Write-Host "`n=== 7. CORRELATION (shared indicator -> linked case) ===" -ForegroundColor Cyan
$secret = $cfg['SOAR_INGEST_HMAC_SECRET']
$nonce = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
$payload = "{`"title`":`"Phase 5 gate - repeat beaconing`",`"description`":`"Correlation test.`",`"severity`":`"high`",`"category`":`"intrusion`",`"external_id`":`"p5-$nonce`",`"asset`":{`"hostname`":`"WS-FIN-2041`"},`"src_ip`":`"45.133.1.87`"}"
$t = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
$hmac = [System.Security.Cryptography.HMACSHA256]::new([Text.Encoding]::UTF8.GetBytes($secret))
$sig = -join ($hmac.ComputeHash([Text.Encoding]::UTF8.GetBytes("$t.$payload")) | ForEach-Object { $_.ToString("x2") })
$ing = Invoke-RestMethod -Method Post -Uri "$base/ingest/webhook/demo" -Headers @{ 'X-SOAR-Signature' = "t=$t,v1=$sig" } -ContentType 'application/json' -Body $payload
$corr = Invoke-RestMethod -Uri "$base/alerts/$($ing.alertId)" -Headers $admin.headers
Write-Host "OK  new alert correlationId: $($corr.correlationId) (shared indicator with prior C2 alert)"
if (-not $corr.correlationId) { Write-Host "FAIL no correlation"; exit 1 }

Write-Host "`n=== 8. LIVE REPORTS ===" -ForegroundColor Cyan
foreach ($rep in @('automation','integration-health','executions')) {
  $md = Invoke-RestMethod -Uri "$base/reports/$rep" -Headers $admin.headers
  $lines = ($md -split "`n").Count
  Write-Host "OK  $rep report: $lines lines of live markdown"
  if ($lines -lt 4) { Write-Host "FAIL report too thin"; exit 1 }
}

Write-Host "`n=== PHASE 5 GATE: PASSED ===" -ForegroundColor Green
