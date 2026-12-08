package enchanter

import (
	"fmt"
	"hash/maphash"
	"strings"
	"sync"
	"testing"
	"unsafe"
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

// A goroutine can still search a table when another one adds a text or makes a
// larger table. The search ends at an empty slot, so a table must never be full,
// not even the moment before it is replaced.
func Test_StringPool_TablesAreNeverFull(t *testing.T) {
	pool := NewStringPool()
	for i := 0; i < 5000; i++ {
		text := fmt.Sprint("text ", i)
		part := &pool.parts[maphash.String(pool.seed, text)%poolParts]
		slots := *part.slots.Load()
		pool.Put(text)

		empty := 0
		for j := range slots {
			if slots[j].Load() == nil {
				empty++
			}
		}
		if empty == 0 {
			t.Fatalf("a table with %d slots is full after %d texts", len(slots), i+1)
		}
	}
}

// Goroutines that add the same texts at the same time.
func Test_StringPool_SameTextsAtTheSameTime(t *testing.T) {
	const goroutines, texts = 8, 5000

	pool := NewStringPool()
	got := make([][texts]*string, goroutines)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := range got[g] {
				got[g][i] = pool.Put(fmt.Sprint("text ", i))
			}
		}()
	}
	close(start)
	wg.Wait()

	for g := range got {
		if got[g] != got[0] {
			t.Fatal("two goroutines have another address for the same text")
		}
	}
	if pool.Len() != texts {
		t.Errorf("expected %d texts in the pool, got %d", texts, pool.Len())
	}
}

// The pool has its own copy of a text. A text that is a part of a longer one kept all of
// it in memory, for example the whole row of a CSV file.
func Test_StringPool_CopiesTheText(t *testing.T) {
	row := strings.Repeat("1234567890,", 10) + "name"
	text := row[len(row)-4:]
	if got := NewStringPool().Put(text); *got != "name" || unsafe.StringData(*got) == unsafe.StringData(text) {
		t.Errorf("expected a copy of the text, got %q with the address of the source %v", *got, unsafe.StringData(*got) == unsafe.StringData(text))
	}
}
