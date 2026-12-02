import {defineConfig} from '@playwright/test'

// The tests drive the real app in a browser: `wails dev` serves the frontend on
// http://localhost:34115 with the Go bindings connected, so the Go hub and the
// embedded Robotelos server are real. The native window is not under test.
export default defineConfig({
    testDir: './tests',
    timeout: 60_000,
    expect: {timeout: 10_000},
    fullyParallel: false,
    workers: 1, // one app instance, one embedded server
    reporter: [['list']],
    use: {
        baseURL: 'http://localhost:34115',
        trace: 'retain-on-failure',
        // Set PW_CHROMIUM_PATH to use a Chromium you already have, instead of downloading one.
        launchOptions: {executablePath: process.env.PW_CHROMIUM_PATH || undefined},
    },
    webServer: {
        command: 'wails dev',
        cwd: '..',
        url: 'http://localhost:34115',
        reuseExistingServer: true,
        env: {CONSOLE_EMBEDDED: '1'}, // the tests need no Docker; the live stack is tried by hand or with the live test of the hub
        timeout: 180_000,
    },
})
