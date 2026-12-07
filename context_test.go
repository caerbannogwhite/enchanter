package enchanter

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// Goroutines that share a pool get the same address for the same text. Without
// a lock the process stops with "concurrent map writes".
func Test_StringPool_ManyGoroutines(t *testing.T) {
	const goroutines, texts = 8, 5000

	pool := NewStringPool().SetNaText("Na")
	got := make([][]*string, goroutines)

	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[g] = make([]*string, texts)
			for k := 0; k < texts; k++ {
				i := (k + g*texts/goroutines) % texts // each goroutine starts at another text
				text := fmt.Sprint("text ", i)
				got[g][i] = pool.Put(text)
				if found := pool.Get(text); found != got[g][i] {
					t.Errorf("Get(%q) returned %p after Put returned %p", text, found, got[g][i])
				}
				if k%1000 == 0 {
					pool.Len()
					pool.ToString()
				}
			}
		}()
	}
	wg.Wait()

	for i := 0; i < texts; i++ {
		for g := 0; g < goroutines; g++ {
			if got[g][i] != got[0][i] {
				t.Fatalf("two goroutines have another address for text %d", i)
			}
		}
		if want := fmt.Sprint("text ", i); *got[0][i] != want {
			t.Fatalf("expected %q, got %q", want, *got[0][i])
		}
	}
	if want := texts + 1; pool.Len() != want {
		t.Errorf("expected %d texts in the pool, got %d", want, pool.Len())
	}
}

func Test_StringPool(t *testing.T) {
	pool := NewStringPool()
	if got := pool.ToString(); got != "StringPool[]" {
		t.Errorf("an empty pool prints as %q", got)
	}
	if pool.Get("a") != nil || pool.Len() != 0 {
		t.Errorf("a new pool is not empty")
	}

	a := pool.Put("a")
	if *a != "a" || pool.Put("a") != a || pool.PutSync("a") != a || pool.Get("a") != a {
		t.Errorf("the same text has more than one address")
	}
	b := pool.PutSync("b")
	if b == a || *b != "b" || pool.Put("b") != b || pool.Len() != 2 {
		t.Errorf("expected another address for another text, and 2 texts in the pool")
	}
	if got := pool.ToString(); got != "StringPool[a, b]" && got != "StringPool[b, a]" {
		t.Errorf("the pool prints as %q", got)
	}

	if pool.SetNaText("Na"); pool.Get("Na") == nil || pool.Len() != 3 {
		t.Errorf("the text for nulls is not in the pool")
	}
	if strings.Count(pool.ToString(), ", ") != 2 {
		t.Errorf("the pool prints as %q", pool.ToString())
	}
}
