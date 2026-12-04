# =============================================================================
# reset-data.ps1 - clear SOAR activity data (a true "refresh")
#
# Wipes:  alerts, incidents (+ notes/tasks/timeline/evidence), executions,
#         node runs, approvals, simulated actions, notifications, raw events,
#         audit log, connector call log, sessions.
# Keeps:  users, roles/permissions, integrations (incl. the Aegis EDR Base URL
#         + credential link), vault credentials, webhook sources (the EDR
#         bridge stays linked), playbooks + versions, scheduled jobs, API keys.
#
# After the wipe, restart soar-server.exe: the seeder sees empty alert/incident
# tables and re-creates the demo dataset (users/config are never re-seeded or
# touched). All users are signed out (sessions truncated); the audit hash
# chain restarts from empty by design.
#
# Usage:  .\reset-data.ps1            # shows counts, asks for confirmation
#         .\reset-data.ps1 -Force     # no prompt
#         .\reset-data.ps1 -KeepRedis # leave the Redis stream/queue as is
# =============================================================================
param(
    [switch]$Force,
    [switch]$KeepRedis
)
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot

$tables = @(
    'alert_indicators', 'alerts', 'raw_events',
    'incident_alerts', 'incident_notes', 'incident_tasks', 'incident_timeline', 'evidence', 'incidents',
    'node_executions', 'executions', 'approval_requests', 'simulated_actions',
    'notifications', 'connector_calls', 'audit_logs', 'sessions'
)

# --- ensure the database is reachable --------------------------------------
$running = docker ps --filter "name=soar-postgres" --filter "status=running" -q
if (-not $running) {
    Write-Host 'soar-postgres is not running - starting postgres + redis...'
    docker compose up -d postgres redis | Out-Null
    Start-Sleep -Seconds 4
}

function Get-RowCount([string]$t) {
    [int](docker exec soar-postgres psql -U soar -d soar -t -A -c "SELECT count(*) FROM $t" 2>$null)
}

# --- show what will be deleted ---------------------------------------------
Write-Host ''
Write-Host 'SOAR activity data that will be deleted:'
$total = 0
foreach ($t in $tables) {
    $n = Get-RowCount $t
    $total += $n
    ('  {0,-20} {1,7} rows' -f $t, $n)
}
Write-Host ('  {0,-20} {1,7} rows' -f 'TOTAL', $total)
Write-Host ''
Write-Host 'Kept: users, roles, integrations, vault credentials, webhook sources, playbooks, scheduled jobs, API keys.'

# --- confirm ----------------------------------------------------------------
if (-not $Force) {
    $answer = Read-Host 'Type RESET to wipe this activity data (anything else aborts)'
    if ($answer -cne 'RESET') { Write-Host 'Aborted - nothing was changed.'; exit 1 }
}

# --- truncate ----------------------------------------------------------------
$sql = "TRUNCATE $($tables -join ', ') RESTART IDENTITY CASCADE;"
docker exec soar-postgres psql -U soar -d soar -v ON_ERROR_STOP=1 -c $sql | Out-Null
if ($LASTEXITCODE -ne 0) { Write-Host 'TRUNCATE failed - nothing else changed.'; exit 1 }

# --- redis queue -------------------------------------------------------------
if (-not $KeepRedis) {
    # SOAR-dedicated Redis: stale stream messages would reference deleted
    # executions, so the queue is flushed too. Connector response caches live
    # in the backend process, not here.
    docker exec soar-redis redis-cli FLUSHDB | Out-Null
    Write-Host 'Redis stream/queue flushed.'
}

# --- verify ------------------------------------------------------------------
$left = 0
foreach ($t in $tables) { $left += (Get-RowCount $t) }

Write-Host ''
if ($left -eq 0) {
    Write-Host 'SOAR activity data cleared.'
} else {
    Write-Host "WARNING: $left rows remain - check psql output above."
}
Write-Host 'Restart soar-server.exe to re-seed the demo alerts/incidents (empty tables are re-populated on boot).'
Write-Host 'All users are signed out; sign in again with admin@company.com.'
