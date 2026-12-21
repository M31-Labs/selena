package selena

import (
	"os"
	"sync"
	"testing"
)

func cacheTestSource(t *testing.T) []byte {
	t.Helper()
	source, err := os.ReadFile("examples/textured.sel")
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func TestCompileCacheHitsAndDefensiveCopies(t *testing.T) {
	cache := NewCompileCache(2)
	source := cacheTestSource(t)
	opts := CompileOptions{Targets: []Target{TargetWGSL}}

	first, err := cache.Compile(source, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Program.Materials) == 0 || len(first.Artifacts) == 0 {
		t.Fatal("compile result unexpectedly empty")
	}
	first.Program.Materials[0].Name = "caller mutation"
	first.Artifacts[0].Source = "caller mutation"

	second, err := cache.Compile(source, opts)
	if err != nil {
		t.Fatal(err)
	}
	if second.Program.Materials[0].Name == "caller mutation" || second.Artifacts[0].Source == "caller mutation" {
		t.Fatal("caller mutation changed a subsequent cached result")
	}
	if got := cache.Stats(); got.Hits != 1 || got.Misses != 1 || got.Size != 1 {
		t.Fatalf("unexpected stats: %+v", got)
	}
}

func TestCompileCacheKeysOptionsAndEvictsLRU(t *testing.T) {
	cache := NewCompileCache(1)
	source := cacheTestSource(t)
	if _, err := cache.Compile(source, CompileOptions{Targets: []Target{TargetWGSL}}); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Compile(source, CompileOptions{Targets: []Target{TargetGLSL}}); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Compile(source, CompileOptions{Targets: []Target{TargetWGSL}}); err != nil {
		t.Fatal(err)
	}
	if got := cache.Stats(); got.Misses != 3 || got.Evictions != 2 || got.Size != 1 {
		t.Fatalf("unexpected stats after LRU eviction: %+v", got)
	}
	cache.Clear()
	if got := cache.Stats(); got.Size != 0 || got.Misses != 3 || got.Evictions != 2 {
		t.Fatalf("Clear did not empty entries or unexpectedly reset counters: %+v", got)
	}
}

func TestCompileCacheConcurrentAccessAndCallerMutation(t *testing.T) {
	cache := NewCompileCache(4)
	source := cacheTestSource(t)
	opts := CompileOptions{Targets: []Target{TargetWGSL}}
	if _, err := cache.Compile(source, opts); err != nil {
		t.Fatal(err)
	}

	const workers = 16
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			result, err := cache.Compile(source, opts)
			if err != nil {
				errCh <- err
				return
			}
			if len(result.Program.Materials) == 0 {
				errCh <- os.ErrInvalid
				return
			}
			result.Program.Materials[0].Name = string(rune('a' + i))
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	if got := cache.Stats(); got.Hits != workers || got.Size != 1 {
		t.Fatalf("unexpected stats after concurrent hits: %+v", got)
	}
}
