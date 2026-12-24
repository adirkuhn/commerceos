import { spawnSync } from 'node:child_process'
import { appendFileSync, existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { SHOP_TIME_ZONE } from './shop-zone'

// A throwaway shop for end-to-end tests that need a clean, fully set up shop
// (the books cannot be undone, so they never run on the dev shop).
//
// cmd/e2etenant creates the shop (a tenant_settings row marked is_test) and
// cmd/purgetenant removes every row and stored file of it afterwards; both
// refuse to work without the database owner's connection string, and the
// purge refuses any shop not marked is_test. They run inside the backend
// container, where the stored files live.
//
//   E2E_OWNER_DSN           owner connection string as the container sees the
//                           database; default: built from the repo .env
//                           (POSTGRES_USER, POSTGRES_PASSWORD, POSTGRES_DB)
//   E2E_BACKEND_CONTAINER   default commerceos-backend-1

const here = dirname(fileURLToPath(import.meta.url))
const CONTAINER = process.env.E2E_BACKEND_CONTAINER ?? 'commerceos-backend-1'
// Every shop made by this checkout, so global teardown can sweep up a shop a
// crashed worker left behind.
export const LEDGER = resolve(here, '../test-results/.test-shops')

function readDotEnv(): Record<string, string> {
  const file = resolve(here, '../../.env')
  if (!existsSync(file)) return {}
  const out: Record<string, string> = {}
  for (const line of readFileSync(file, 'utf8').split(/\r?\n/)) {
    const m = /^([A-Z0-9_]+)=(.*)$/.exec(line.trim())
    if (m) out[m[1]] = m[2].replace(/^["']|["']$/g, '')
  }
  return out
}

function ownerDSN(): string {
  if (process.env.E2E_OWNER_DSN) return process.env.E2E_OWNER_DSN
  const env = readDotEnv()
  const user = env.POSTGRES_USER ?? 'commerceos'
  const password = env.POSTGRES_PASSWORD ?? 'commerceos'
  const db = env.POSTGRES_DB ?? 'commerceos'
  return `host=postgres user=${user} password=${password} dbname=${db} port=5432 sslmode=disable`
}

function inBackend(args: string[]): string {
  // -e NAME without a value passes it from this process's environment, so
  // the password never shows up in a process list.
  const res = spawnSync('docker', ['exec', '-e', 'OWNER_DB_DSN', CONTAINER, ...args], {
    env: { ...process.env, OWNER_DB_DSN: ownerDSN() },
    encoding: 'utf8',
  })
  if (res.status !== 0) {
    throw new Error(`${args[0]} failed (${res.status}): ${res.stderr || res.stdout || res.error}`)
  }
  return res.stdout.trim()
}

// timezone: the zone the shop counts its days in. By default SHOP_TIME_ZONE,
// the one shopDate() counts in, so a date the test calls today is the
// shop's today, also just after midnight; '' leaves it unchosen, as a new
// shop starts.
export function createTestShop(timezone: string = SHOP_TIME_ZONE): string {
  const args = ['/e2etenant', 'create', ...(timezone ? ['-timezone', timezone] : [])]
  const id = inBackend(args).split('\n').pop() ?? ''
  if (!/^[0-9a-f-]{36}$/.test(id)) throw new Error(`e2etenant printed no tenant id: ${id}`)
  mkdirSync(dirname(LEDGER), { recursive: true })
  appendFileSync(LEDGER, `${id}\n`)
  return id
}

export function purgeTestShop(id: string): void {
  inBackend(['/purgetenant', id])
}

// Global teardown: purge every shop still on the ledger. A shop already
// purged is "not a test tenant" any more, which is fine.
export function sweepTestShops(): void {
  if (!existsSync(LEDGER)) return
  const left: string[] = []
  for (const id of new Set(readFileSync(LEDGER, 'utf8').split('\n').filter(Boolean))) {
    try {
      purgeTestShop(id)
    } catch (err) {
      if (!String(err).includes('not a test tenant')) left.push(id)
    }
  }
  writeFileSync(LEDGER, left.map(id => `${id}\n`).join(''))
}
