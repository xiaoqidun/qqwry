package qqwry

import (
	"hash/maphash"
	"sync"
	"sync/atomic"
)

const cacheShardCount = 64

// cacheEntry 缓存条目
type cacheEntry struct {
	key   string
	value Location
}

// cacheShard 缓存分片，按128字节对齐且热字段集中于首条64字节缓存行
type cacheShard struct {
	lock     sync.RWMutex
	items    map[string]int
	entries  []cacheEntry
	capacity int
	visited  []atomic.Bool
	hand     int
	count    int
	_        [24]byte
}

// Cache 高性能并发安全分片缓存实现
type Cache struct {
	shards []cacheShard
	mask   uint64
	seed   maphash.Seed
}

// grow 按需扩展分片存储容量至上限
func (s *cacheShard) grow() {
	newCap := max(len(s.entries)*2, 16)
	if newCap > s.capacity {
		newCap = s.capacity
	}
	entries := make([]cacheEntry, newCap)
	copy(entries, s.entries)
	visited := make([]atomic.Bool, newCap)
	for i := range s.visited {
		visited[i].Store(s.visited[i].Load())
	}
	s.entries = entries
	s.visited = visited
}

// NewCache 创建新的分片缓存，capacity小于等于0时返回空实现缓存
// 入参: capacity 缓存总容量
// 返回: *Cache 缓存实例
func NewCache(capacity int) *Cache {
	if capacity <= 0 {
		return &Cache{}
	}
	if capacity < cacheShardCount {
		shards := make([]cacheShard, 1)
		shards[0].capacity = capacity
		return &Cache{shards: shards, mask: 0, seed: maphash.MakeSeed()}
	}
	shards := make([]cacheShard, cacheShardCount)
	base := capacity / cacheShardCount
	rem := capacity % cacheShardCount
	for i := range shards {
		shards[i].capacity = base
		if i < rem {
			shards[i].capacity++
		}
	}
	return &Cache{shards: shards, mask: cacheShardCount - 1, seed: maphash.MakeSeed()}
}

// getValue 按字符串键读取缓存位置信息值副本（内部零堆分配热路径）
// 入参: key 键
// 返回: Location 位置信息, bool 是否命中
func (c *Cache) getValue(key string) (Location, bool) {
	if c == nil || len(c.shards) == 0 {
		return Location{}, false
	}
	s := &c.shards[maphash.String(c.seed, key)&c.mask]
	s.lock.RLock()
	idx, exists := s.items[key]
	if !exists {
		s.lock.RUnlock()
		return Location{}, false
	}
	if !s.visited[idx].Load() {
		s.visited[idx].Store(true)
	}
	loc := s.entries[idx].value
	s.lock.RUnlock()
	return loc, true
}

// getValueBytes 按字节切片键读取缓存位置信息值副本（零堆分配热路径）
// 入参: key 键字节切片
// 返回: Location 位置信息, bool 是否命中
func (c *Cache) getValueBytes(key []byte) (Location, bool) {
	if c == nil || len(c.shards) == 0 {
		return Location{}, false
	}
	s := &c.shards[maphash.Bytes(c.seed, key)&c.mask]
	s.lock.RLock()
	idx, exists := s.items[string(key)]
	if !exists {
		s.lock.RUnlock()
		return Location{}, false
	}
	if !s.visited[idx].Load() {
		s.visited[idx].Store(true)
	}
	loc := s.entries[idx].value
	s.lock.RUnlock()
	return loc, true
}

// setValue 按值写入缓存并在满载时原地淘汰槽位
// 入参: key 键, value 位置信息
func (c *Cache) setValue(key string, value Location) {
	if c == nil || len(c.shards) == 0 {
		return
	}
	s := &c.shards[maphash.String(c.seed, key)&c.mask]
	s.lock.Lock()
	if s.items == nil {
		s.items = make(map[string]int, min(s.capacity, 16))
	}
	if idx, exists := s.items[key]; exists {
		s.entries[idx].value = value
		s.visited[idx].Store(true)
		s.lock.Unlock()
		return
	}
	if s.count < s.capacity {
		if s.count >= len(s.entries) {
			s.grow()
		}
		idx := s.count
		s.entries[idx] = cacheEntry{key: key, value: value}
		s.visited[idx].Store(true)
		s.items[key] = idx
		s.count++
		s.lock.Unlock()
		return
	}
	for {
		idx := s.hand
		s.hand++
		if s.hand >= s.capacity {
			s.hand = 0
		}
		if s.visited[idx].Load() {
			s.visited[idx].Store(false)
			continue
		}
		delete(s.items, s.entries[idx].key)
		s.entries[idx] = cacheEntry{key: key, value: value}
		s.visited[idx].Store(true)
		s.items[key] = idx
		s.lock.Unlock()
		return
	}
}

// Get 获取缓存位置信息副本（向后兼容API）
// 入参: key 键
// 返回: value 位置信息指针, ok 是否存在
func (c *Cache) Get(key string) (value *Location, ok bool) {
	loc, exists := c.getValue(key)
	if !exists {
		return nil, false
	}
	return &loc, true
}

// Add 添加缓存位置信息（向后兼容API）
// 入参: key 键, value 位置信息指针
func (c *Cache) Add(key string, value *Location) {
	if value == nil {
		return
	}
	c.setValue(key, *value)
}
