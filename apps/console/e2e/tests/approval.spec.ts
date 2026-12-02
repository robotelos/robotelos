import {expect, test} from '@playwright/test'

// Scenario: one person (Alice) on two devices that speak different transports
// (WebSocket and gRPC) stay in sync, and an approval answered on one device
// is shown as answered on the other.
test('Alice on WebSocket and gRPC stays in sync and approves once', async ({page}) => {
    await page.goto('/')
    await page.getByRole('button', {name: 'Demo: Alice on two devices'}).click()

    const ws = page.getByTestId('client-ws')
    const grpc = page.getByTestId('client-grpc')
    await expect(ws).toBeVisible()
    await expect(grpc).toBeVisible()
    await expect(ws.getByText('WS', {exact: true})).toBeVisible()
    await expect(grpc.getByText('GRPC', {exact: true})).toBeVisible()

    // Both devices joined the same conversation and are at the same position.
    await expect(page.getByText('✔ in sync')).toBeVisible()

    // A plain message sent on one device appears on the other, with the agent's reply.
    await ws.getByPlaceholder(/Message/).fill('hello')
    await ws.getByRole('button', {name: 'Send', exact: true}).click()
    for (const device of [ws, grpc]) {
        await expect(device.locator('.msg.mine', {hasText: 'hello'})).toBeVisible()
        await expect(device.locator('.msg', {hasText: 'You said: hello'})).toBeVisible()
    }

    // The agent asks for approval; both devices show the same A2UI card.
    await ws.getByPlaceholder(/Message/).fill('run ls -la')
    await ws.getByRole('button', {name: 'Send', exact: true}).click()
    for (const device of [ws, grpc]) {
        await expect(device.getByText('Run command: ls -la', {exact: true})).toBeVisible()
        await expect(device.getByRole('button', {name: 'Approve'})).toBeEnabled()
    }

    // Approve on the gRPC device. The WebSocket device sees the answered card and the result.
    await grpc.getByRole('button', {name: 'Approve'}).click()
    for (const device of [ws, grpc]) {
        await expect(device.getByText('Approved', {exact: true})).toBeVisible()
        await expect(device.locator('.msg', {hasText: 'Done. Ran: ls -la'})).toBeVisible()
        await expect(device.getByRole('button', {name: 'Approve'})).toHaveCount(0)
    }

    // Still in sync after all of it.
    await expect(page.getByText('✔ in sync')).toBeVisible()
})

test('without the A2UI renderer a client shows the plain-text fallback', async ({page}) => {
    await page.goto('/')
    await page.getByRole('button', {name: 'Demo: Alice on two devices'}).click()
    const ws = page.getByTestId('client-ws')
    await expect(page.getByText('✔ in sync')).toBeVisible()

    await ws.getByPlaceholder(/Message/).fill('run date')
    await ws.getByRole('button', {name: 'Send', exact: true}).click()
    await expect(ws.getByRole('button', {name: 'Approve'})).toBeVisible()

    await ws.getByLabel('render A2UI').uncheck()
    await expect(ws.getByRole('button', {name: 'Approve'})).toHaveCount(0)
    await expect(ws.locator('.a2-fallback')).toHaveText(/Approval required: Run command: date/)
})

test('the approval card sits right below the message that caused it, in any letter case', async ({page}) => {
    await page.goto('/')
    await page.getByRole('button', {name: 'Demo: Alice on two devices'}).click()
    const ws = page.getByTestId('client-ws')
    await expect(page.getByText('✔ in sync')).toBeVisible()

    await ws.getByPlaceholder(/Message/).fill('Run LS -LA')
    await ws.getByRole('button', {name: 'Send', exact: true}).click()
    const asked = ws.locator('.msg.mine', {hasText: 'Run LS -LA'})
    await expect(asked.locator('xpath=following-sibling::*[1][contains(@class,"a2-surface")]')).toBeVisible()

    await ws.getByRole('button', {name: 'Ask for approval'}).click()
    await expect(ws.getByRole('button', {name: 'Approve'})).toHaveCount(2)
})
