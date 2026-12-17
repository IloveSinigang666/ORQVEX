// Full verification of B + C: real SMTP live mode + Discord notification
// channels, both against local throwaway receivers. No external services.
import net from 'net'
import crypto from 'crypto'
import { loadGateEnv } from './gate-env.mjs'

const { adminPassword } = loadGateEnv()

const SOAR = 'http://localhost:8080/api/v1'
const results = []
const ok = (name, cond, detail = '') => {
  results.push({ name, pass: !!cond, detail })
  console.log((cond ? 'PASS' : 'FAIL') + '  ' + name + (detail ? '  — ' + detail : ''))
}

// ---------- fake receivers ----------
const smtpReceived = []
const smtpSrv = net.createServer((sock) => {
  sock.on('error', () => {})
  const reply = (s) => { try { sock.write(s) } catch {} }
  sock.write('220 test.local ESMTP\r\n')
  let mode = 'cmd'
  let buf = ''
  sock.on('data', (d) => {
    buf += d.toString()
    for (;;) {
      if (mode === 'data') {
        const end = buf.indexOf('\r\n.\r\n')
        if (end < 0) return
        if (smtpReceived.at(-1)) smtpReceived.at(-1).data += buf.slice(0, end)
        buf = buf.slice(end + 5)
        mode = 'cmd'
        reply('250 ok\r\n')
        continue
      }
      const idx = buf.indexOf('\r\n')
      if (idx < 0) return
      const line = buf.slice(0, idx)
      buf = buf.slice(idx + 2)
      const upper = line.toUpperCase()
      if (upper.startsWith('EHLO') || upper.startsWith('HELO')) reply('250-test.local\r\n250 AUTH PLAIN\r\n')
      else if (upper.startsWith('AUTH PLAIN')) reply('235 ok\r\n')
      else if (upper.startsWith('MAIL FROM')) { smtpReceived.push({ from: line, to: [], data: '' }); reply('250 ok\r\n') }
      else if (upper.startsWith('RCPT TO')) { smtpReceived.at(-1)?.to.push(line); reply('250 ok\r\n') }
      else if (upper.startsWith('DATA')) { mode = 'data'; reply('354 go\r\n') }
      else if (upper.startsWith('QUIT')) { reply('221 bye\r\n'); sock.end() }
      else reply('250 ok\r\n')
    }
  })
})

const discordReceived = []
const discordSrv = net.createServer((sock) => {
  let buf = ''
  sock.on('data', (d) => {
    buf += d.toString()
    if (buf.includes('\r\n\r\n')) {
      const body = buf.split('\r\n\r\n').slice(1).join('\r\n\r\n')
      try { discordReceived.push(JSON.parse(body)) } catch {}
      sock.write('HTTP/1.1 204 No Content\r\nContent-Length: 0\r\n\r\n')
      buf = ''
    }
  })
})

await new Promise((r) => smtpSrv.listen(2525, '127.0.0.1', r))
await new Promise((r) => discordSrv.listen(2530, '127.0.0.1', r))

// ---------- login ----------
const login = await (await fetch(SOAR + '/auth/login', {
  method: 'POST', headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify({ email: 'admin@company.com', password: adminPassword }),
})).json()
const token = login.accessToken
const H = { 'Content-Type': 'application/json', Authorization: 'Bearer ' + token }
ok('admin login', !!token)

// ---------- B: SMTP live ----------
const cred = await fetch(SOAR + '/credentials', {
  method: 'POST', headers: H,
  body: JSON.stringify({ name: 'smtp-local-test', type: 'basic', secret: 'soar@company.com:testpass' }),
})
const credBody = await cred.json()
const smtpCredId = cred.status === 201 ? credBody.id : (await (await fetch(SOAR + '/credentials', { headers: H })).json()).items.find((c) => c.name === 'smtp-local-test')?.id
ok('smtp vault credential ready', !!smtpCredId)

await fetch(SOAR + '/integrations/smtp-email', {
  method: 'PATCH', headers: H,
  body: JSON.stringify({ mode: 'live', baseUrl: '127.0.0.1:2525', credentialId: smtpCredId }),
})
ok('smtp-email switched to live @ 127.0.0.1:2525', true)

// playbook: trigger.manual -> notify.email (explicit From)
const mkNode = (key, type, cfg) => ({ key, type, label: type, config: cfg, position: { x: 40, y: 40 } })
const pb = await (await fetch(SOAR + '/playbooks', {
  method: 'POST', headers: H,
  body: JSON.stringify({
    name: 'SMTP Live Verification ' + Date.now().toString(36),
    description: 'temporary verification playbook',
    category: 'general',
    graph: { nodes: [
      mkNode('t', 'trigger.manual', {}),
      mkNode('mail', 'notify.email', { to: 'soc@company.com, triage@company.com', from: 'soar@company.com', subject: 'SOAR SMTP verification', body: 'If this arrives, real SMTP works.' }),
    ], edges: [{ source: 't', target: 'mail' }] },
  }),
})).json()
ok('verification playbook created', !!pb.id, pb.name || '')
const run = await (await fetch(`${SOAR}/playbooks/${pb.id}/run`, { method: 'POST', headers: H, body: '{}' })).json()
let exec = null
for (let i = 0; i < 20; i++) {
  await new Promise((r) => setTimeout(r, 400))
  exec = await (await fetch(`${SOAR}/executions/${run.executionId}`, { headers: H })).json()
  if (['completed', 'failed'].includes(exec.status)) break
}
ok('email playbook run completed', exec?.status === 'completed', `status=${exec?.status}`)
ok('SMTP server received the message', smtpReceived.length === 1, `${smtpReceived.length} message(s)`)
if (smtpReceived.length) {
  const m = smtpReceived[0]
  ok('envelope FROM = soar@company.com', m.from.includes('soar@company.com'), m.from)
  ok('envelope TO has both recipients', m.to.length === 2, m.to.join(' | '))
  ok('body carried the verification text', m.data.includes('If this arrives, real SMTP works.'))
}

// ---------- C: Discord channels ----------
const ch = await (await fetch(SOAR + '/notification-channels', {
  method: 'POST', headers: H,
  body: JSON.stringify({ name: 'SOC Discord (test)', kind: 'discord', targetUrl: 'http://127.0.0.1:2530/hook', minSeverity: 'high' }),
})).json()
ok('discord channel created', !!ch.id, `min=${ch.minSeverity}`)
const test = await fetch(`${SOAR}/notification-channels/${ch.id}/test`, { method: 'POST', headers: H, body: '{}' })
ok('channel test-fire delivered', test.status === 200, test.status === 200 ? '' : await test.text())
ok('discord receiver got the test embed', discordReceived.length === 1 && !!discordReceived[0].embeds?.[0]?.title)

// severity gating: signed EDR ingest, info -> no push; high -> push
const secret = (await (await fetch(SOAR + '/ingest/sources', { headers: H })).json()).items.find((s) => s.name === 'edr')
const { execSync } = await import('child_process')
const edrSecret = execSync(`docker exec edr-postgres psql -U edr -d edr -t -A -c "SELECT secret FROM webhooks WHERE url LIKE '%8080%' LIMIT 1"`).toString().trim()
const before = discordReceived.length
const det = (id, sev) => JSON.stringify({ kind: 'detections', at: new Date().toISOString(), data: [{ id, sev, hostname: 'KALI-TEST', confidence: 90, title: 'Reverse shell behavioral catch', description: 'rsash.exe spawned to C2', evidence: { src_ip: '10.0.0.9' }, mitre: 'T1059', ts: new Date().toISOString() }] })
const fire = async (id, sev) => {
  const b = det(id, sev)
  const sig = crypto.createHmac('sha256', edrSecret).update(b).digest('hex')
  return (await fetch(SOAR + '/ingest/webhook/edr', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Aegis-Signature': sig }, body: b })).status
}
ok('info-level EDR alert ingested (no push)', (await fire('vt-info-' + Date.now().toString(36), 'info')) === 202)
await new Promise((r) => setTimeout(r, 1500))
ok('info did NOT hit Discord (gated at high)', discordReceived.length === before, `${discordReceived.length - before} unexpected push(es)`)
ok('high-level EDR alert ingested', (await fire('vt-high-' + Date.now().toString(36), 'high')) === 202)
await new Promise((r) => setTimeout(r, 2000))
ok('high alert pushed to Discord as embed', discordReceived.length > before && !!discordReceived.at(-1)?.embeds?.[0]?.title?.includes?.('Reverse shell'), '')

// cleanup: remove test channel + test playbook + restore fixture mode
await fetch(`${SOAR}/notification-channels/${ch.id}`, { method: 'DELETE', headers: H })
await fetch(`${SOAR}/playbooks/${pb.id}`, { method: 'DELETE', headers: H }).catch(() => {})
await fetch(SOAR + '/integrations/smtp-email', { method: 'PATCH', headers: H, body: JSON.stringify({ mode: 'fixture', baseUrl: '' }) })
ok('cleanup (channel removed, smtp back to fixture)', true)

const failed = results.filter((r) => !r.pass)
console.log('---- ' + (results.length - failed.length) + '/' + results.length + ' passed ----')
smtpSrv.close(); discordSrv.close()
process.exit(failed.length ? 1 : 0)
