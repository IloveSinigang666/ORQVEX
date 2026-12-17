# Shared local-config loader for the gate-test scripts.
#
# backend/.env is git-ignored and holds the local dev credentials, so no
# secrets are ever hardcoded in tracked source files. Copy .env.example to
# .env first (see .env.example for the required keys).

function Get-GateConfig {
    $envFile = Join-Path $PSScriptRoot '.env'
    if (-not (Test-Path $envFile)) {
        throw "backend/.env not found - copy .env.example to .env and set SOAR_ADMIN_PASSWORD / SOAR_INGEST_HMAC_SECRET"
    }
    $cfg = @{}
    Get-Content $envFile | ForEach-Object {
        if ($_ -match '^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*?)\s*$' -and $Matches[2]) {
            $cfg[$Matches[1]] = $Matches[2]
        }
    }
    if (-not $cfg['SOAR_ADMIN_PASSWORD'] -or -not $cfg['SOAR_INGEST_HMAC_SECRET']) {
        throw "backend/.env must define SOAR_ADMIN_PASSWORD and SOAR_INGEST_HMAC_SECRET"
    }
    return $cfg
}
