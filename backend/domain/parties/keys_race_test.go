package parties_test

import (
	"sync"
	"testing"

	"github.com/adirkuhn/commerceos/domain/parties"
)

// NormName is called from many goroutines at once (order imports, dedupe):
// it must keep no shared state. Run with -race; before the fix it also
// panicked inside the shared transformer (found while fixing #210).
func TestNormName_ManyGoroutinesAtOnce(t *testing.T) {
	names := []string{"Café Ñandú B.V.", "Société Générale SA", "Jürgen Müller GmbH", "Ação Comércio Ltda", "Plain Name"}
	want := make([]string, len(names))
	for i, n := range names {
		want[i] = parties.NormName(n)
	}
	var wg sync.WaitGroup
	for g := 0; g < 32; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 500; i++ {
				k := (g + i) % len(names)
				if got := parties.NormName(names[k]); got != want[k] {
					t.Errorf("NormName(%q) = %q, want %q", names[k], got, want[k])
					return
				}
			}
		}(g)
	}
	wg.Wait()
}
