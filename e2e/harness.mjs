// Starts the mrdash binary against the fake GitLab, with every state directory in a temp dir.
// A `glab` that fails and leaves a marker is first on PATH: if mrdash ever shells out to the
// real GitLab client, the run fails.
import { spawn } from 'node:child_process'
import fs from 'node:fs'
import net from 'node:net'
import os from 'node:os'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

export const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
export const binary = process.env.MRDASH_BIN || path.join(repoRoot, 'mrdash')

export function freePort() {
  return new Promise((resolve, reject) => {
    const s = net.createServer()
    s.once('error', reject)
    s.listen(0, '127.0.0.1', () => { const { port } = s.address(); s.close(() => resolve(port)) })
  })
}

// One temp dir: config/, state/, cache/, home/, bin/glab (the tripwire).
export function makeSandbox() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'mrdash-e2e-'))
  for (const d of ['config', 'state', 'cache', 'home', 'bin']) fs.mkdirSync(path.join(dir, d))
  // The five fixture repos (e2e/fixtures.mjs), in a config file like a real user has; api and infra run merge trains.
  fs.mkdirSync(path.join(dir, 'config', 'mrdash'))
  fs.writeFileSync(path.join(dir, 'config', 'mrdash', 'config.toml'), [
    'projects = ["acme/api", "acme/web", "acme/billing", "acme/data", "acme/infra"]',
    'train_projects = ["acme/api", "acme/infra"]',
    '',
  ].join('\n'))
  const marker = path.join(dir, 'glab-was-called')
  fs.writeFileSync(path.join(dir, 'bin', 'glab'), `#!/bin/sh\necho "$@" >> "${marker}"\nexit 99\n`, { mode: 0o755 })
  return {
    dir, marker,
    config: path.join(dir, 'config'), state: path.join(dir, 'state'),
    settingsFile: path.join(dir, 'config', 'mrdash', 'settings.json'),
    configFile: path.join(dir, 'config', 'mrdash', 'config.toml'),
    auditFile: path.join(dir, 'state', 'mrdash', 'audit.jsonl'),
    cacheFile: path.join(dir, 'cache', 'mrdash', 'snapshot.json'),
    env: (fakeUrl) => {
      const env = {
        ...process.env,
        PATH: `${path.join(dir, 'bin')}:${process.env.PATH}`,
        HOME: path.join(dir, 'home'),
        XDG_CONFIG_HOME: path.join(dir, 'config'),
        XDG_STATE_HOME: path.join(dir, 'state'),
        XDG_CACHE_HOME: path.join(dir, 'cache'),
        MRDASH_GRAPHQL_URL: `${fakeUrl}/graphql`,
        MRDASH_RATE_PER_MIN: '0', // tests send hundreds of requests to the fake; the limiter has its own Go test
      }
      for (const k of ['MRDASH_GITLAB_HOST', 'MRDASH_PROJECTS', 'MRDASH_TRAIN_PROJECTS', 'MRDASH_MERGED_DAYS', 'MRDASH_ADDR']) delete env[k]
      return env
    },
    glabWasCalled: () => fs.existsSync(marker),
    remove: () => fs.rmSync(dir, { recursive: true, force: true }),
  }
}

// Starts `mrdash serve` and resolves when it answers.
export async function startMrdash(sandbox, fakeUrl, port = 0, extraEnv = {}) {
  port ||= await freePort()
  const child = spawn(binary, ['serve', '--addr', `127.0.0.1:${port}`], { env: { ...sandbox.env(fakeUrl), ...extraEnv }, stdio: ['ignore', 'pipe', 'pipe'] })
  let log = ''
  child.stdout.on('data', (d) => (log += d))
  child.stderr.on('data', (d) => (log += d))
  const url = `http://127.0.0.1:${port}`
  for (let i = 0; i < 100; i++) {
    if (child.exitCode !== null) throw new Error(`mrdash stopped: ${log}`)
    try { if ((await fetch(`${url}/api/settings`)).ok) break } catch {}
    await new Promise((r) => setTimeout(r, 100))
    if (i === 99) throw new Error(`mrdash did not start: ${log}`)
  }
  return {
    url, port,
    stop: () => new Promise((resolve) => { child.once('exit', resolve); child.kill('SIGTERM') }),
  }
}
