#!/usr/bin/env node
/**
 * Cross-platform dev runner for Windows / macOS / Linux:
 *   1. Ensures bin/server.mjs exists (builds it if missing)
 *   2. Builds server-go -> bin/alma-server[.exe] (required for Bots, Rooms, Pi Agent, Google Workspace, A2UI)
 *   3. Launches desktop-native (`go run .`), unless `--build-only` is passed.
 */
import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const isWin = process.platform === 'win32';
const buildOnly = process.argv.includes('--build-only');

function run(cmd, args, cwd) {
  const res = spawnSync(cmd, args, {
    cwd,
    stdio: 'inherit',
    shell: isWin && (cmd === 'pnpm' || cmd === 'npm'),
  });
  if (res.error) {
    console.error(`[dev] Failed to run ${cmd}: ${res.error.message}`);
    process.exit(1);
  }
  if (res.status !== 0) {
    process.exit(res.status ?? 1);
  }
}

const serverMjs = path.join(root, 'bin', 'server.mjs');
if (!fs.existsSync(serverMjs)) {
  console.log('[dev] bin/server.mjs not found — building Node server sidecar...');
  run('pnpm', ['build:server'], root);
}

const goOut = path.join(root, 'bin', isWin ? 'alma-server.exe' : 'alma-server');
console.log(`[dev] Building Go server -> ${path.relative(root, goOut)}...`);
run('go', ['build', '-o', goOut, './cmd/alma-server'], path.join(root, 'server-go'));

if (buildOnly) {
  process.exit(0);
}

console.log('[dev] Starting desktop-native...');
run('go', ['run', '.'], path.join(root, 'desktop-native'));
