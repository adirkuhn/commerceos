import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

// A test fails after testTimeout. In CI, on a runner of its own, the
// default 5s holds, so a slow test still shows. A dev machine shared with
// other work (load ~40) pushed sound tests past 5s (GitHub issue 128):
// there they get three times as long. src/test/setup.ts does the same for
// findBy/waitFor.
const slack = process.env.CI ? 1 : 3

export default defineConfig({
  plugins: [react()],
  // OpenAPI contracts (backend/api/*/openapi.yaml) are imported with ?raw by
  // contract tests; without this, Vite's import analysis (used by
  // `vitest related`) tries to parse the YAML as JS and aborts the run.
  assetsInclude: ['**/*.yaml'],
  server: {
    port: 3000,
  },
  test: {
    environment: 'node',
    globals: true,
    setupFiles: ['./src/test/setup.ts'],
    testTimeout: 5000 * slack,
    env: {
      VITE_API_BASE_URL: 'https://api.commerceos.dev.localhost/api/v1',
      TEST_TIMEOUT_SLACK: String(slack),
    },
  },
})
