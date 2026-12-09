import { sweepTestShops } from './test-shop'

// Runs after every suite, also when tests failed: no throwaway shop stays.
export default function globalTeardown() {
  sweepTestShops()
}
