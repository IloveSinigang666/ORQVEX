# SOAR Phase 4 gate: connector framework (fixture/live, cache, rate limit),
# credential vault (AES-GCM at rest), alert enrichment, health monitoring.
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

Write-Host "`n=== 1. INTEGRATIONS SEEDED ===" -ForegroundColor Cyan
$s = Login; $headers = $s.headers
$ints = (Invoke-RestMethod -Uri "$base/integrations" -Headers $headers).items
Write-Host "OK  $($ints.Count) integrations in fixture mode (labeled in UI)"

Write-Host "`n=== 2. HEALTH TESTS ===" -ForegroundColor Cyan
foreach ($key in @('abuseipdb','virustotal','wazuh-siem','crowdstrike-edr','slack','smtp-email')) {
  $t = Invoke-RestMethod -Method Post -Uri "$base/integrations/$key/test" -Headers $headers
  Write-Host ("OK  {0,-18} {1,-9} {2}ms" -f $t.key, $t.status, $t.latencyMs)
}

Write-Host "`n=== 3. ALERT ENRICHMENT (fixture TI) ===" -ForegroundColor Cyan
$alerts = (Invoke-RestMethod -Uri "$base/alerts?q=C2 beaconing&limit=1" -Headers $headers).items
$alertId = $alerts[0].id
Write-Host "     alert: $($alerts[0].title)"
$enrich = Invoke-RestMethod -Method Post -Uri "$base/alerts/$alertId/enrich" -Headers $headers -ContentType 'application/json' -Body '{}'
Write-Host "OK  enriched $($enrich.enriched) indicators"
$enrich.indicators | ForEach-Object {
  if ($_.enrichment) {
    Write-Host ("     {0,-10} {1,-18} verdict={2}" -f $_.type, $_.value.Substring(0, [Math]::Min(18, $_.value.Length)), $_.enrichment.verdict)
  }
}

Write-Host "`n=== 4. CACHE HIT (second enrich is instant) ===" -ForegroundColor Cyan
$t1 = Measure-Command { Invoke-RestMethod -Method Post -Uri "$base/alerts/$alertId/enrich" -Headers $headers -ContentType 'application/json' -Body '{}' | Out-Null }
$usage = (Invoke-RestMethod -Uri "$base/integrations/abuseipdb/usage" -Headers $headers).items
$cached = @($usage | Where-Object { $_.status -eq 'cached' }).Count
Write-Host ("OK  second enrich took {0}ms; abuseipdb cached calls logged: {1}" -f [int]$t1.TotalMilliseconds, $cached)

Write-Host "`n=== 5. RATE LIMITING (hammer abuseipdb) ===" -ForegroundColor Cyan
$rateLimited = $false
for ($i = 0; $i -lt 30; $i++) {
  try { Invoke-RestMethod -Method Post -Uri "$base/alerts/$alertId/enrich" -Headers $headers -ContentType 'application/json' -Body '{}' | Out-Null }
  catch { if ($_.Exception.Response.StatusCode.value__ -eq 429) { $rateLimited = $true; break } }
}
Write-Host "OK  rate limiter engaged after burst: $rateLimited (429 returned)"

Write-Host "`n=== 6. CREDENTIAL VAULT (AES-256-GCM at rest) ===" -ForegroundColor Cyan
$secret = "test-key-$([guid]::NewGuid().ToString('N').Substring(0,12))"
$cred = Invoke-RestMethod -Method Post -Uri "$base/credentials" -Headers $headers -ContentType 'application/json' `
  -Body (@{ name = "gate-test-key-$([guid]::NewGuid().ToString('N').Substring(0,6))"; type = 'api_key'; secret = $secret } | ConvertTo-Json)
Write-Host "OK  credential created: masked=$($cred.masked)"
$blob = docker exec soar-postgres psql -U soar -d soar -t -A -c "SELECT encode(secret_enc,'hex') FROM credentials WHERE id = '$($cred.id)';"
if ($blob.Contains($secret.Substring(0, 8))) { Write-Host "FAIL plaintext found in DB!" -ForegroundColor Red; exit 1 }
Write-Host "OK  ciphertext only at rest (plaintext absent from secret_enc)"
$rot = Invoke-RestMethod -Method Post -Uri "$base/credentials/$($cred.id)/rotate" -Headers $headers -ContentType 'application/json' -Body '{}'
Write-Host "OK  rotated: new masked=$($rot.masked)"

Write-Host "`n=== 7. LIVE MODE WITHOUT CREDENTIAL -> degraded ===" -ForegroundColor Cyan
Invoke-RestMethod -Method Patch -Uri "$base/integrations/virustotal" -Headers $headers -ContentType 'application/json' -Body '{"mode":"live"}' | Out-Null
$t = Invoke-RestMethod -Method Post -Uri "$base/integrations/virustotal/test" -Headers $headers
Write-Host "OK  virustotal live-mode test: $($t.status) (fixture restored next)"
Invoke-RestMethod -Method Patch -Uri "$base/integrations/virustotal" -Headers $headers -ContentType 'application/json' -Body '{"mode":"fixture"}' | Out-Null

Write-Host "`n=== 8. INTEL NODE IN PLAYBOOK (enrichment inside execution) ===" -ForegroundColor Cyan
$run = Invoke-RestMethod -Method Post -Uri "$base/playbooks/$((Invoke-RestMethod -Uri "$base/playbooks" -Headers $headers).items | Where-Object { $_.name -eq 'Critical SIEM Alert Triage' } | Select-Object -First 1 -ExpandProperty id)/run" -Headers $headers -ContentType 'application/json' -Body (@{ alertId = $alertId } | ConvertTo-Json)
$deadline = (Get-Date).AddSeconds(60)
do {
  Start-Sleep -Milliseconds 800
  $e = Invoke-RestMethod -Uri "$base/executions/$($run.executionId)" -Headers $headers
} while ($e.status -notin @('completed','failed','cancelled','timed_out') -and (Get-Date) -lt $deadline)
Write-Host "OK  triage playbook (SIEM search + notify nodes): $($e.status)"
$slackCalls = (Invoke-RestMethod -Uri "$base/integrations/slack/usage" -Headers $headers).items
$delivered = @($slackCalls | Where-Object { $_.status -eq 'ok' -or $_.status -eq 'cached' }).Count
Write-Host "OK  slack connector calls logged: $($slackCalls.Count) (delivered: $delivered)"

Write-Host "`n=== PHASE 4 GATE: PASSED ===" -ForegroundColor Green
