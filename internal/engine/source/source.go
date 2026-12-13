package source

import (
	"container/list"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/sokinpui/coder/pkg/pcat"
	"github.com/sokinpui/coder/pkg/sf"
)

const (
	maxSourceCacheEntries = 1000
	maxSourceCacheBytes   = 64 * 1024 * 1024
	maxSourceFileBytes    = 2 * 1024 * 1024
	maxTotalSourceBytes   = 64 * 1024 * 1024
)

type fileCacheEntry struct {
	path      string
	modTime   time.Time
	size      int64
	formatted string
	byteSize  int64
}

type SourceCache struct {
	mu         sync.Mutex
	entries    map[string]*list.Element
	order      *list.List
	curBytes   int64
	maxEntries int
	maxBytes   int64
}

func newSourceCache(maxEntries int, maxBytes int64) *SourceCache {
	return &SourceCache{
		entries:    make(map[string]*list.Element),
		order:      list.New(),
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
	}
}

func (c *SourceCache) getLocked(path string, modTime time.Time, size int64) (string, bool) {
	el, ok := c.entries[path]
	if !ok {
		return "", false
	}
	entry := el.Value.(*fileCacheEntry)
	if entry.size != size || !entry.modTime.Equal(modTime) {
		return "", false
	}
	c.order.MoveToFront(el)
	return entry.formatted, true
}

func (c *SourceCache) putLocked(path string, modTime time.Time, size int64, formatted string) {
	byteSize := int64(len(formatted))
	if byteSize > c.maxBytes/4 {
		c.deleteLocked(path)
		return
	}
	if el, ok := c.entries[path]; ok {
		old := el.Value.(*fileCacheEntry)
		c.curBytes -= old.byteSize
		old.modTime = modTime
		old.size = size
		old.formatted = formatted
		old.byteSize = byteSize
		c.curBytes += byteSize
		c.order.MoveToFront(el)
	} else {
		entry := &fileCacheEntry{
			path:      path,
			modTime:   modTime,
			size:      size,
			formatted: formatted,
			byteSize:  byteSize,
		}
		c.entries[path] = c.order.PushFront(entry)
		c.curBytes += byteSize
	}

	for len(c.entries) > c.maxEntries || (c.curBytes > c.maxBytes && c.order.Len() > 1) {
		back := c.order.Back()
		if back == nil {
			break
		}
		c.order.Remove(back)
		evicted := back.Value.(*fileCacheEntry)
		delete(c.entries, evicted.path)
		c.curBytes -= evicted.byteSize
	}
}

func (c *SourceCache) deleteLocked(path string) {
	el, ok := c.entries[path]
	if !ok {
		return
	}
	c.order.Remove(el)
	c.curBytes -= el.Value.(*fileCacheEntry).byteSize
	delete(c.entries, path)
}

func (c *SourceCache) Evict(files []string) {
	if len(files) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, f := range files {
		c.deleteLocked(f)
		c.deleteLocked(filepath.ToSlash(filepath.Clean(f)))
	}
}

func (c *SourceCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]*list.Element)
	c.order.Init()
	c.curBytes = 0
}

var defaultCache = newSourceCache(maxSourceCacheEntries, maxSourceCacheBytes)

func EvictCache(files []string) {
	defaultCache.Evict(files)
}

func ClearCache() {
	defaultCache.Clear()
}

func LoadProjectSource(files []string) (string, error) {
	return defaultCache.Load(files)
}

func (c *SourceCache) Load(files []string) (string, error) {
	results, err := c.LoadFiles(files)
	if err != nil {
		return "", err
	}
	return joinFormattedResults(results), nil
}

func LoadProjectSourceFiles(files []string) ([]string, error) {
	return defaultCache.LoadFiles(files)
}

func (c *SourceCache) LoadFiles(files []string) ([]string, error) {
	if len(files) == 0 {
		return nil, nil
	}

	toReadIndices := make([]int, 0)
	results := make([]string, len(files))
	stats := make([]os.FileInfo, len(files))

	for i, file := range files {
		info, err := os.Stat(file)
		if err != nil {
			continue
		}
		stats[i] = info
	}

	var totalBytes int64
	c.mu.Lock()
	for i, file := range files {
		info := stats[i]
		if info == nil || info.Size() > maxSourceFileBytes {
			continue
		}
		if totalBytes+info.Size() > maxTotalSourceBytes {
			continue
		}
		totalBytes += info.Size()
		if formatted, found := c.getLocked(file, info.ModTime(), info.Size()); found {
			results[i] = formatted
			continue
		}
		toReadIndices = append(toReadIndices, i)
	}
	c.mu.Unlock()

	if len(toReadIndices) == 0 {
		return filterEmptyResults(results), nil
	}

	workerCount := max(min(len(toReadIndices), runtime.NumCPU()), 1)

	jobs := make(chan int, len(toReadIndices))
	for _, idx := range toReadIndices {
		jobs <- idx
	}
	close(jobs)

	var wg sync.WaitGroup
	for range workerCount {
		wg.Go(func() {
			for idx := range jobs {
				file := files[idx]
				formatted := pcat.FormatSingleFile(file, false)
				results[idx] = formatted
			}
		})
	}
	wg.Wait()

	c.mu.Lock()
	for _, idx := range toReadIndices {
		if stats[idx] == nil {
			c.deleteLocked(files[idx])
			continue
		}
		c.putLocked(files[idx], stats[idx].ModTime(), stats[idx].Size(), results[idx])
	}
	c.mu.Unlock()

	return filterEmptyResults(results), nil
}

func filterEmptyResults(results []string) []string {
	filtered := make([]string, 0, len(results))
	for _, res := range results {
		if strings.TrimSpace(res) != "" {
			filtered = append(filtered, res)
		}
	}
	return filtered
}

func joinFormattedResults(results []string) string {
	var out strings.Builder
	for _, text := range results {
		out.WriteString(text)
	}
	res := strings.TrimSuffix(out.String(), "\n")
	if res == "" {
		return ""
	}
	return res + "\n---\n"
}

func ResolveFileList(dirs []string, initialFiles []string, exclusions []string) ([]string, error) {
	seen := make(map[string]struct{})
	allFiles := make([]string, 0)

	for _, f := range initialFiles {
		p := filepath.ToSlash(f)
		if _, ok := seen[p]; !ok {
			allFiles = append(allFiles, p)
			seen[p] = struct{}{}
		}
	}

	if len(dirs) > 0 {
		for _, f := range sf.Run(dirs, "file", exclusions, true) {
			p := filepath.ToSlash(f)
			if _, ok := seen[p]; !ok {
				allFiles = append(allFiles, p)
				seen[p] = struct{}{}
			}
		}
	}

	return allFiles, nil
}

func ScanProjectFiles(customExclusions []string) []string {
	allExclusions := make([]string, 0, len(Exclusions)+len(customExclusions))
	allExclusions = append(allExclusions, Exclusions...)
	allExclusions = append(allExclusions, customExclusions...)
	items := sf.Run([]string{"."}, "", allExclusions, false)
	for i, it := range items {
		p := filepath.ToSlash(it)
		if info, err := os.Stat(it); err == nil && info.IsDir() {
			p += "/"
		}
		items[i] = p
	}
	return items
}
