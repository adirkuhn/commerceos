//go:build integration && volume

package repositories_test

// atVolume is on: the volume tests seed their real volume and are held to
// the clock (see volume_off_integration_test.go).
const atVolume = true
