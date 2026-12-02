import { defineConfig } from '@playwright/test'

export default defineConfig({
  testDir: './tests',
  workers: 1, // the tests share one mrdash and one fake GitLab
  fullyParallel: false,
  retries: 0,
  reporter: [['list']],
  globalSetup: './global-setup.mjs',
  use: { trace: 'retain-on-failure' },
})
