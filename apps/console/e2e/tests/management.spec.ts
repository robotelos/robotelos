import {expect, test, type Page} from '@playwright/test'

// Scenarios of the management view against a real control plane: PostgreSQL, the reconciler, live
// fleet agents and the Platform API. Start the demo control plane first and pass what it prints:
//
//   ROBOTELOS_DEMO=1 go test -tags integration -run TestServeDemoControlPlane -timeout 0 -v ./runtime/controlplane/internal/e2e
//   ROBOTELOS_DEMO_ADDR=127.0.0.1:18080 ROBOTELOS_DEMO_ACCOUNT=<account> \
//   ROBOTELOS_DEMO_OWNER_TOKEN=<owner_token> ROBOTELOS_DEMO_ADMIN_TOKEN=<admin_token> npx playwright test management
//
// The tokens are the demo server's test tokens. The tests only read: they approve and deploy nothing.
const addr = process.env.ROBOTELOS_DEMO_ADDR ?? '127.0.0.1:18080'
const account = process.env.ROBOTELOS_DEMO_ACCOUNT
const owner = process.env.ROBOTELOS_DEMO_OWNER_TOKEN
const admin = process.env.ROBOTELOS_DEMO_ADMIN_TOKEN

test.skip(!account || !owner || !admin, 'start the demo control plane and set ROBOTELOS_DEMO_ACCOUNT, ROBOTELOS_DEMO_OWNER_TOKEN and ROBOTELOS_DEMO_ADMIN_TOKEN')

async function connect(page: Page, token: string, accountId: string) {
    await page.goto('/')
    await page.getByRole('tab', {name: 'Management'}).click()
    await page.getByLabel('Platform API address').fill(addr)
    await page.getByLabel('Account id').fill(accountId)
    await page.getByLabel('Access token').fill(token)
    await page.getByRole('button', {name: 'Connect', exact: true}).last().click()
}

test('a member sees what is deployed, what is synced and what is not yet up to date', async ({page}) => {
    await connect(page, owner!, account!)

    // The summary counts sync and health separately.
    await expect(page.getByLabel('Sync')).toContainText('Out of sync')
    await expect(page.getByLabel('Health')).toContainText('Healthy')

    const support = page.getByRole('row', {name: /support/})
    await expect(support).toContainText('OutOfSync')        // one fleet has not applied v2
    await expect(support).toContainText('behind')
    await expect(page.getByRole('row', {name: /billing/})).toContainText('Synced')
    await expect(page.getByRole('row', {name: /research/})).toContainText('behind') // v2 exists, v1 runs
    await expect(page.getByRole('row', {name: /triage/})).not.toContainText('Synced')

    // "Not up to date" keeps only what a fleet does not run yet.
    await page.getByRole('button', {name: 'Not up to date'}).click()
    await expect(page.getByRole('row', {name: /support/})).toBeVisible()
    await expect(page.getByRole('row', {name: /billing/})).toHaveCount(0)
    await page.getByRole('button', {name: 'Not deployed'}).click()
    await expect(page.getByRole('row', {name: /triage/})).toBeVisible()
    await expect(page.getByRole('row', {name: /support/})).toHaveCount(0)
    await page.getByRole('button', {name: 'All'}).click()

    // The agent panel names the fleet that is behind and keeps the environment's actions.
    await page.getByRole('row', {name: /support/}).click()
    const panel = page.getByRole('complementary', {name: 'Agent support'})
    await expect(panel).toContainText('1 fleet does not run the desired release yet')
    await expect(panel.getByText('↻ behind')).toBeVisible()
    await expect(panel.getByText('✔ in sync')).toBeVisible()
    await expect(panel.getByRole('heading', {name: 'Versions'})).toBeVisible()
    await expect(panel).toContainText('v2')
    await expect(panel.getByRole('button', {name: 'Roll back'}).first()).toBeEnabled()
})

test('a member is told, not failed, that fleets are for platform administrators', async ({page}) => {
    await connect(page, owner!, account!)
    await page.getByRole('tab', {name: 'Fleets'}).click()
    await expect(page.getByText('shown to platform administrators only')).toBeVisible()
})

test('a platform administrator sees fleets and the pools that have not caught up', async ({page}) => {
    await connect(page, admin!, '')
    await expect(page.getByText('platform administration')).toBeVisible()
    await expect(page.getByRole('tab', {name: 'Agents'})).toHaveCount(0)
    const prod = page.getByRole('row', {name: /eu-prod/})
    await expect(prod).toContainText('catching up')  // no agent runs in that fleet
    await expect(page.getByRole('row', {name: /eu-dev/})).toContainText('in sync')
})

test('a wrong token is refused without repeating it', async ({page}) => {
    await connect(page, 'user:not-a-real-user-token', account!)
    const alert = page.getByRole('alert')
    await expect(alert).toBeVisible()
    await expect(alert).not.toContainText('not-a-real-user-token')
})
