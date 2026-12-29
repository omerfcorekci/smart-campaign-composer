import { defineConfig } from '@playwright/test'

export default defineConfig({
  testDir: './tests',
  reporter: 'list',
  workers: 1, // all tests share one database and one provider
  timeout: 120_000,
  expect: { timeout: 10_000 },
  use: { baseURL: process.env.BASE_URL, locale: 'en-US' },
})
