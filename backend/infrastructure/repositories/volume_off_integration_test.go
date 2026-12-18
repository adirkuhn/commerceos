//go:build integration && !volume

package repositories_test

// atVolume is off: the volume tests seed a few rows and guard the query
// plans (planned with sequential scans off, see queryPlans). Run them at
// real volume, where assertNotSlow also holds them to the clock, with
// -tags 'integration volume' (the nightly Volume workflow; GitHub issue
// 168).
const atVolume = false
