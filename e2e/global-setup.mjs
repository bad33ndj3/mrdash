import fs from 'node:fs'
import { startFake } from './fake-gitlab.mjs'
import { binary, makeSandbox, startMrdash } from './harness.mjs'

// Starts the fake GitLab and mrdash once; the workers get their URLs through env vars.
export default async function globalSetup() {
  if (!fs.existsSync(binary)) throw new Error(`${binary} does not exist: run 'make build' first (or 'make e2e')`)
  const fake = await startFake()
  const sandbox = makeSandbox()
  const mrdash = await startMrdash(sandbox, fake.url)
  Object.assign(process.env, { FAKE_URL: fake.url, MRDASH_URL: mrdash.url, E2E_SANDBOX: sandbox.dir })

  return async () => {
    await mrdash.stop()
    await fake.close()
    const called = sandbox.glabWasCalled()
    sandbox.remove()
    if (called) throw new Error('mrdash called glab: de test mag nooit de echte GitLab raken')
  }
}
