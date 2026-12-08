package enchanter

import (
	"hash/maphash"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/apache/arrow-go/v18/arrow/memory"
)

// A Context holds the settings and the texts that series and frames share.
//
// Several goroutines can use the same Context, for example to read files at the
// same time. Change its settings before that: the methods that start with Set
// are not safe while another goroutine uses the Context.
type Context struct {
	// StringPool is a pool of strings that are used by the series.
	// This is used to reduce the number of allocations and to allow for fast comparisons.
	StringPool *StringPool

	// Allocator is the Arrow memory allocator used for building Arrow arrays.
	// Defaults to memory.DefaultAllocator (backed by Go GC, no manual Retain/Release needed).
	// Custom allocators must also be GC-backed (e.g. a CheckedAllocator wrapping a
	// GoAllocator): the library releases its internal Arrow references
	// deterministically, but Release on values returned to callers
	// (Series.ArrowArray, DataFrame.ToArrowRecord) is optional.
	Allocator memory.Allocator

	threadsNumber  int
	naText         string
	eol            string
	quote          string
	dateTimeFormat string
}

func NewContext() *Context {
	eol := EOL
	if runtime.GOOS == "windows" {
		eol = "\r\n"
	}

	return &Context{
		StringPool:     NewStringPool().SetNaText(NA_TEXT),
		Allocator:      memory.DefaultAllocator,
		threadsNumber:  THREADS_NUMBER,
		naText:         NA_TEXT,
		eol:            eol,
		quote:          QUOTE,
		dateTimeFormat: DATE_TIME_FORMAT,
	}
}

func (ctx *Context) GetThreadsNumber() int {
	return ctx.threadsNumber
}

func (ctx *Context) SetThreadsNumber(n int) *Context {
	ctx.threadsNumber = n
	return ctx
}

func (ctx *Context) GetNaText() string {
	return ctx.naText
}

func (ctx *Context) SetNaText(s string) *Context {
	ctx.StringPool.SetNaText(s)
	ctx.naText = s
	return ctx
}

func (ctx *Context) GetDateTimeFormat() string {
	return ctx.dateTimeFormat
}

func (ctx *Context) SetDateTimeFormat(s string) *Context {
	ctx.dateTimeFormat = s
	return ctx
}

func (ctx *Context) GetEol() string {
	return ctx.eol
}

func (ctx *Context) SetEol(s string) *Context {
	ctx.eol = s
	return ctx
}

func (ctx *Context) GetQuote() string {
	return ctx.quote
}

func (ctx *Context) SetQuote(s string) *Context {
	ctx.quote = s
	return ctx
}

// StringPool is a pool of strings that are used by the series.
// This is used to reduce the number of allocations and to allow for fast comparisons.
//
// Several goroutines can use the same pool. A text that is in the pool is found
// without a lock. Adding a text locks one of the parts of the pool, so goroutines
// that add texts seldom wait for each other.
type StringPool struct {
	seed  maphash.Seed
	parts [poolParts]poolPart
}

// poolParts is the number of parts of a StringPool.
const poolParts = 64

// A poolPart is a hash table that only grows. A slot is empty or it holds the
// same entry forever, and a larger table has all the entries of the table it
// replaces. This is why find needs no lock. It can miss an entry that another
// goroutine adds at the same time, so add looks again when it has the lock.
//
// A search for a text that is not there ends at an empty slot. It can run in a
// table that was just replaced, so no table may ever become full.
type poolPart struct {
	mu    sync.Mutex // held while adding
	slots atomic.Pointer[[]poolSlot]
	count int
	_     [40]byte // keeps the parts on different cache lines
}

type poolSlot = atomic.Pointer[poolEntry]

type poolEntry struct {
	text string
	hash uint64
}

func NewStringPool() *StringPool {
	sp := &StringPool{seed: maphash.MakeSeed()}
	for i := range sp.parts {
		sp.parts[i].slots.Store(&[]poolSlot{{}, {}, {}, {}})
	}
	return sp
}

func (sp *StringPool) SetNaText(s string) *StringPool {
	sp.Put(s)
	return sp
}

// find returns the entry of a text, or nil and the slot where it belongs. The
// number of slots is a power of 2.
func (p *poolPart) find(s string, hash uint64) (*poolEntry, *poolSlot) {
	slots := *p.slots.Load()
	for i := hash / poolParts; ; i++ {
		slot := &slots[i&uint64(len(slots)-1)]
		entry := slot.Load()
		if entry == nil || entry.hash == hash && entry.text == s {
			return entry, slot
		}
	}
}

// add adds a text, unless another goroutine was faster.
func (p *poolPart) add(s string, hash uint64) *string {
	p.mu.Lock()
	defer p.mu.Unlock()

	entry, slot := p.find(s, hash)
	if entry != nil {
		return &entry.text
	}

	// Keep a quarter of the slots empty.
	if slots := *p.slots.Load(); 4*(p.count+1) > 3*len(slots) {
		larger := poolPart{}
		larger.slots.Store(new(make([]poolSlot, 2*len(slots))))
		for i := range slots {
			if entry := slots[i].Load(); entry != nil {
				_, slot := larger.find(entry.text, entry.hash)
				slot.Store(entry)
			}
		}
		p.slots.Store(larger.slots.Load())
		_, slot = p.find(s, hash)
	}

	// The text can be a part of a longer one, or be in memory that is released later.
	entry = &poolEntry{strings.Clone(s), hash}
	slot.Store(entry)
	p.count++
	return &entry.text
}

// Get returns the address of the string if it exists in the pool, otherwise nil.
func (sp *StringPool) Get(s string) *string {
	hash := maphash.String(sp.seed, s)
	if entry, _ := sp.parts[hash%poolParts].find(s, hash); entry != nil {
		return &entry.text
	}
	return nil
}

// Put returns the address of the string if it exists in the pool, otherwise it adds it to the pool and returns its address.
func (sp *StringPool) Put(s string) *string {
	hash := maphash.String(sp.seed, s)
	part := &sp.parts[hash%poolParts]
	if entry, _ := part.find(s, hash); entry != nil {
		return &entry.text
	}
	return part.add(s, hash)
}

// PutSync is the same as Put.
//
// Deprecated: Put can be used from several goroutines too.
func (sp *StringPool) PutSync(s string) *string {
	return sp.Put(s)
}

// Len returns the number of strings in the pool.
func (sp *StringPool) Len() int {
	return len(sp.texts())
}

func (sp *StringPool) ToString() string {
	return "StringPool[" + strings.Join(sp.texts(), ", ") + "]"
}

func (sp *StringPool) texts() []string {
	var all []string
	for i := range sp.parts {
		for j, slots := 0, *sp.parts[i].slots.Load(); j < len(slots); j++ {
			if entry := slots[j].Load(); entry != nil {
				all = append(all, entry.text)
			}
		}
	}
	return all
}
