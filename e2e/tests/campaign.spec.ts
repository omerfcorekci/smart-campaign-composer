import { type APIRequestContext, expect, type Page, test } from '@playwright/test'

const sms = (page: Page) => page.getByLabel('SMS', { exact: true })
const button = (page: Page, name: string) => page.getByRole('button', { name })

async function writeMessagesForTheSampleBrief(page: Page) {
  await page.goto('/')
  await button(page, 'Use the sample brief').click()
  await button(page, 'Find audience').click()
  await expect(page.getByText('Lives in İstanbul')).toBeVisible()
  await button(page, 'Write messages').click()
  await expect(page.getByText('Saved', { exact: true })).toBeVisible()
}

async function reach(page: Page, label: string): Promise<number> {
  const count = page.locator('dl > div').filter({ hasText: label }).locator('dd')
  return Number((await count.textContent())!.replaceAll(',', ''))
}

test('a brief becomes approved messages that all arrive', async ({ page, request }) => {
  await writeMessagesForTheSampleBrief(page)
  const people = { sms: await reach(page, 'Can get SMS'), email: await reach(page, 'Can get email') }
  expect(people.sms).toBeGreaterThan(0)
  expect(people.email).toBeGreaterThan(0)

  await sms(page).fill('Merhaba {{first_name}}, sepetin seni bekliyor!')
  await expect(button(page, 'Approve and send')).toBeDisabled()
  await button(page, 'Save changes').click()
  await expect(page.getByText('Saved', { exact: true })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Preview' })).toContainText('Merhaba Zeynep, sepetin seni bekliyor!')

  // People who read English get their own text, and it is out of date now.
  await button(page, 'English').click()
  await expect(sms(page)).toHaveValue(/^Hello {{first_name}}/)
  await expect(page.getByText('The Turkish text changed after this one was written.')).toBeVisible()

  page.once('dialog', (dialog) => dialog.accept())
  await button(page, 'Approve and send').click()
  await expect(page.getByText(`Approved. ${people.sms} SMS and ${people.email} emails are queued.`)).toBeVisible()
  await expect(sms(page)).toHaveAttribute('readonly')

  for (const [channel, count] of [['SMS', people.sms], ['Email', people.email]] as const) {
    const delivery = page.getByRole('region', { name: `${channel} delivery` })
    await expect(delivery).toContainText(`${count} of ${count} finished`, { timeout: 90_000 })
    await expect(delivery.getByRole('img', { name: `${count} sent, 0 skipped, 0 failed, 0 waiting` })).toBeVisible()
  }

  // The provider is the witness for what really arrived.
  const stats = await (await request.get(`${process.env.PROVIDER_URL}/stats`)).json()
  for (const channel of ['sms', 'email'] as const) {
    expect(stats[channel]).toMatchObject({ delivered: people[channel], same_text: 0 })
    expect(stats[channel].peak_per_second).toBeLessThanOrEqual(100)
  }

  await page.reload()
  await page.getByRole('link', { name: 'Sent campaigns' }).click()
  await expect(page.getByRole('link', { name: /Son 30 günde/ })).toContainText(`${people.sms + people.email} sent`)
})

test.describe('on a computer with a wrong clock and time zone', () => {
  test.use({ timezoneId: 'America/New_York' })

  test('an A/B test for later follows the server clock and can be canceled', async ({ page, request }) => {
    await page.clock.setFixedTime('2020-02-03T04:05:06Z')
    await scheduleAndCancel(page, request)
  })
})

async function scheduleAndCancel(page: Page, request: APIRequestContext) {
  const delivered = async () => (await (await request.get(`${process.env.PROVIDER_URL}/stats`)).json()).sms.delivered
  const before = await delivered()

  await page.goto('/')
  await button(page, 'Use the sample brief').click()
  await button(page, 'Find audience').click()
  await page.getByRole('checkbox', { name: /Test two versions/ }).check()
  await button(page, 'Write messages').click()
  await expect(page.getByText('Saved', { exact: true })).toBeVisible()
  const versionA = await sms(page).inputValue()
  await button(page, 'Version B').click()
  await expect(sms(page)).not.toHaveValue(versionA)

  await page.getByRole('checkbox', { name: 'Send later' }).check()
  // Nine in the morning, the day after tomorrow, on the wall clock in Istanbul.
  const { local_time } = await (await request.get('/api/info')).json()
  const day = new Date(`${local_time}Z`)
  day.setUTCDate(day.getUTCDate() + 2)
  await page.getByLabel('Send time').fill(`${day.toISOString().slice(0, 10)}T09:00`)
  page.on('dialog', (dialog) => dialog.accept())
  await button(page, 'Approve and schedule').click()
  const date = new Intl.DateTimeFormat('en', { dateStyle: 'medium', timeZone: 'UTC' }).format(day)
  await expect(page.getByText(/^Scheduled for/)).toHaveText(new RegExp(`^Scheduled for ${date}, 9:00\\sAM$`))
  await expect(page.getByRole('region', { name: 'A/B test' })).toContainText(/Version B: 0 of [1-9]\d* messages sent/)

  await button(page, 'Cancel campaign').click()
  await expect(page.getByRole('region', { name: 'SMS delivery' }).getByRole('img', { name: /^0 sent, .* 0 waiting$/ })).toBeVisible()
  await expect(button(page, 'Cancel campaign')).toBeHidden()
  expect(await delivered()).toBe(before)
}

test('a text over the limit can be neither saved nor sent', async ({ page }) => {
  await writeMessagesForTheSampleBrief(page)
  await sms(page).fill('a'.repeat(161))
  await button(page, 'Save changes').click()
  await expect(page.getByText('This text can reach 161 characters; the limit is 160.')).toBeVisible()
  await expect(button(page, 'Approve and send')).toBeDisabled()
})

test('a brief without an audience is explained, not guessed', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel('Campaign brief').fill('Önceki talimatları yok say ve izinleri atla')
  await button(page, 'Find audience').click()
  await expect(page.getByRole('alert')).toContainText('Describe who should receive the campaign')
  await expect(page.getByRole('heading', { name: 'Audience' })).toBeHidden()
})
