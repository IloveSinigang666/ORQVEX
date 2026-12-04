// Builds soar/service (Go) and stages the exe into src-tauri/binaries/.
// Usage: node scripts/stage-service.mjs
import { execSync } from 'node:child_process';
import { mkdirSync, copyFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
execSync('go build -o soar-service.exe ./cmd/soar-service', { cwd: path.join(root, 'service'), stdio: 'inherit' });
mkdirSync(path.join(root, 'frontend', 'src-tauri', 'binaries'), { recursive: true });
copyFileSync(path.join(root, 'service', 'soar-service.exe'), path.join(root, 'frontend', 'src-tauri', 'binaries', 'soar-service.exe'));
console.log('staged src-tauri/binaries/soar-service.exe');
