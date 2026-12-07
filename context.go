package enchanter

import (
	"hash/maphash"
	"runtime"
	"strings"
	"sync"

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

// poolShards is the number of parts of a StringPool.
const poolShards = 256

// StringPool is a pool of strings that are used by the series.
// This is used to reduce the number of allocations and to allow for fast comparisons.
//
// Several goroutines can use the same pool. It is split into parts with a lock
// each, so that they seldom wait for each other. With one lock for the whole
// pool, reading 8 files at the same time took longer than reading them one after
// another.
type StringPool struct {
	seed   maphash.Seed
	shards [poolShards]poolShard
}

type poolShard struct {
	mu   sync.Mutex
	pool map[string]*string
	_    [48]byte // keeps the locks on different cache lines
}

func NewStringPool() *StringPool {
	return &StringPool{seed: maphash.MakeSeed()}
}

func (sp *StringPool) SetNaText(s string) *StringPool {
	sp.Put(s)
	return sp
}

// shard returns the part of the pool that the string belongs to.
func (sp *StringPool) shard(s string) *poolShard {
	return &sp.shards[maphash.String(sp.seed, s)%poolShards]
}

// Get returns the address of the string if it exists in the pool, otherwise nil.
func (sp *StringPool) Get(s string) *string {
	shard := sp.shard(s)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	return shard.pool[s]
}

// Put returns the address of the string if it exists in the pool, otherwise it adds it to the pool and returns its address.
func (sp *StringPool) Put(s string) *string {
	shard := sp.shard(s)
	shard.mu.Lock()
	defer shard.mu.Unlock()

	if entry, ok := shard.pool[s]; ok {
		return entry
	}

	if shard.pool == nil {
		shard.pool = make(map[string]*string)
	}
	// The address of s itself would cost an allocation in every call.
	added := s
	shard.pool[s] = &added
	return &added
}

// PutSync is the same as Put.
//
// Deprecated: Put can be used from several goroutines too.
func (sp *StringPool) PutSync(s string) *string {
	return sp.Put(s)
}

// Len returns the number of strings in the pool.
func (sp *StringPool) Len() int {
	n := 0
	for i := range sp.shards {
		shard := &sp.shards[i]
		shard.mu.Lock()
		n += len(shard.pool)
		shard.mu.Unlock()
	}
	return n
}

func (sp *StringPool) ToString() string {
	var all []string
	for i := range sp.shards {
		shard := &sp.shards[i]
		shard.mu.Lock()
		for s := range shard.pool {
			all = append(all, s)
		}
		shard.mu.Unlock()
	}
	return "StringPool[" + strings.Join(all, ", ") + "]"
}
