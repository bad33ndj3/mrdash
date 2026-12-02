import { execFileSync } from 'node:child_process'
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { test, expect, openTab } from './fixture.mjs'
import { binary } from '../harness.mjs'

test('Settings shows the projects from config.toml, read-only, with where each value comes from', async ({ page }) => {
  await page.goto('/')
  await openTab(page, 'Settings')
  const cfg = page.getByTestId('config')
  const projects = cfg.locator('[data-key=projects]')
  await expect(projects).toContainText('acme/api')
  await expect(projects.locator('li')).toHaveCount(5)
  await expect(projects.getByTestId('config-source')).toHaveText('config file')
  await expect(cfg.locator('[data-key=train_projects] li')).toHaveCount(2)
  await expect(cfg.locator('[data-key=host]')).toContainText('gitlab.com')
  await expect(cfg.locator('[data-key=host]').getByTestId('config-source')).toHaveText('default')
  await expect(page.locator('.hint')).toContainText('config.toml')
  await expect(cfg.locator('input, textarea, select')).toHaveCount(0) // read-only
})

test('first start without config: serve says run mrdash init; init writes a template; config shows sources', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'mrdash-init-'))
  const env = { ...process.env, XDG_CONFIG_HOME: dir, XDG_STATE_HOME: dir, XDG_CACHE_HOME: dir, MRDASH_GRAPHQL_URL: 'http://127.0.0.1:9/graphql' }
  for (const k of ['MRDASH_PROJECTS', 'MRDASH_TRAIN_PROJECTS', 'MRDASH_GITLAB_HOST', 'MRDASH_ADDR', 'MRDASH_MERGED_DAYS']) delete env[k]
  const sh = (...args) => execFileSync(binary, args, { env, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] })
  try {
    expect(() => sh('serve')).toThrow(/mrdash init/)
    expect(sh('init')).toContain(path.join(dir, 'mrdash', 'config.toml'))
    expect(fs.readFileSync(path.join(dir, 'mrdash', 'config.toml'), 'utf8')).toContain('# "acme/api"')
    expect(() => sh('init')).toThrow(/already exists/)
    const c = JSON.parse(execFileSync(binary, ['config', '--addr', '127.0.0.1:9999'], { env: { ...env, MRDASH_PROJECTS: 'acme/x' }, encoding: 'utf8' }))
    expect(c).toMatchObject({ fileExists: true, projects: ['acme/x'], addr: '127.0.0.1:9999', host: 'gitlab.com' })
    expect(c.source).toMatchObject({ projects: 'env MRDASH_PROJECTS', addr: 'flag --addr', host: 'file' })
  } finally {
    fs.rmSync(dir, { recursive: true, force: true })
  }
})
