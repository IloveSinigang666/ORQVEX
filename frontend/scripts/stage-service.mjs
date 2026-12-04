// Builds soar/service (Go) and stages the exe as a Tauri externalBin.
// Tauri expects the target-triple suffix on sidecar binaries
// (binaries/soar-service-x86_64-pc-windows-msvc.exe); the plain name is
// also staged for the dev-time spawn path in main.rs.
import { execSync } from 'node:child_process';
import { mkdirSync, copyFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const serviceDir = path.join(root, 'service');
const outDir = path.join(root, 'frontend', 'src-tauri', 'binaries');
mkdirSync(outDir, { recursive: true });

execSync('go build -o soar-service.exe ./cmd/soar-service', { cwd: serviceDir, stdio: 'inherit' });

const plain = path.join(serviceDir, 'soar-service.exe');
copyFileSync(plain, path.join(outDir, 'soar-service.exe'));

// Target-triple name for tauri bundle.externalBin.
const triple = 'x86_64-pc-windows-msvc';
copyFileSync(plain, path.join(outDir, `soar-service-${triple}.exe`));

console.log('staged src-tauri/binaries/soar-service.exe (+ target-triple sidecar)');
