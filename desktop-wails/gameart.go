package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"xcsave/modulehub"
	"xcsave/modulehub/storeart"
)

type artRecord struct {
	Cover string `json:"cover,omitempty"`
	Hero  string `json:"hero,omitempty"`
	Icon  string `json:"icon,omitempty"`
	At    int64  `json:"at"`
}

// artCacheVersion 3 stores the square PlayStation Store browse icon with the
// 16:9 library artwork. Older files are ignored so the library refetches.
const artCacheVersion = 3

type artCacheFile struct {
	Version int                  `json:"version"`
	Items   map[string]artRecord `json:"items"`
}

type artCache struct {
	mu    sync.Mutex
	items map[string]artRecord
}

var (
	gameArtOnce   sync.Once
	gameArtCache  artCache
	gameArtFlight sync.Map
)

func conceptNumber(seriesKey string) string {
	return storeart.ConceptNumber(seriesKey)
}

func allowedArtworkURL(raw string) bool {
	return storeart.AllowedURL(raw)
}

func selectConceptArt(body []byte) (cover, hero string) {
	cover, hero, _ = storeart.Select(body)
	return cover, hero
}

func artworkCache() *artCache {
	gameArtOnce.Do(func() {
		gameArtCache.items = map[string]artRecord{}
		path := filepath.Join(accountDataDir(), "game-art.json")
		raw, err := os.ReadFile(path)
		if err != nil {
			return
		}
		var stored artCacheFile
		if json.Unmarshal(raw, &stored) != nil || stored.Version != artCacheVersion {
			return
		}
		gameArtCache.items = stored.Items
		if gameArtCache.items == nil {
			gameArtCache.items = map[string]artRecord{}
		}
	})
	return &gameArtCache
}

func (c *artCache) get(concept string) (artRecord, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	item, ok := c.items[concept]
	if !ok {
		return artRecord{}, false
	}
	age := time.Since(time.Unix(item.At, 0))
	if item.Cover == "" && item.Hero == "" && item.Icon == "" {
		return item, age < 12*time.Hour
	}
	if item.Icon == "" {
		return item, false
	}
	if age < 14*24*time.Hour {
		return item, true
	}
	return item, false
}

func (c *artCache) put(concept string, item artRecord) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = map[string]artRecord{}
	}
	c.items[concept] = item
	raw, err := json.Marshal(artCacheFile{Version: artCacheVersion, Items: c.items})
	if err != nil {
		return
	}
	path := filepath.Join(accountDataDir(), "game-art.json")
	_ = os.MkdirAll(filepath.Dir(path), 0700)
	_ = os.WriteFile(path, raw, 0600)
}

func applyCachedArtwork(rows []modulehub.GameProfile) {
	cache := artworkCache()
	for i := range rows {
		concept := conceptNumber(rows[i].SeriesKey)
		if concept == "" {
			continue
		}
		item, _ := cache.get(concept)
		if item.Cover == "" && item.Hero == "" && item.Icon == "" {
			continue
		}
		if rows[i].Cover == "" {
			rows[i].Cover = item.Cover
		}
		if rows[i].Hero == "" {
			rows[i].Hero = item.Hero
		}
		if rows[i].Icon == "" {
			rows[i].Icon = item.Icon
		}
	}
}

func fetchConceptArt(ctx context.Context, concept string) (string, string, string, error) {
	return storeart.Fetch(ctx, concept)
}

func scheduleArtwork(rows []modulehub.GameProfile) {
	grouped := map[string][]modulehub.GameProfile{}
	cache := artworkCache()
	for _, row := range rows {
		concept := conceptNumber(row.SeriesKey)
		if concept == "" {
			continue
		}
		if _, fresh := cache.get(concept); fresh {
			continue
		}
		grouped[concept] = append(grouped[concept], row)
	}
	pending := map[string][]modulehub.GameProfile{}
	for concept, sample := range grouped {
		if _, loaded := gameArtFlight.LoadOrStore(concept, struct{}{}); loaded {
			continue
		}
		pending[concept] = sample
	}
	if len(pending) == 0 {
		return
	}
	go func() {
		sem := make(chan struct{}, 3)
		var group sync.WaitGroup
		for concept, sample := range pending {
			group.Add(1)
			sem <- struct{}{}
			go func(concept string, sample []modulehub.GameProfile) {
				defer group.Done()
				defer func() { <-sem }()
				defer gameArtFlight.Delete(concept)
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				cover, hero, icon, err := fetchConceptArt(ctx, concept)
				cancel()
				artworkCache().put(concept, artRecord{Cover: cover, Hero: hero, Icon: icon, At: time.Now().Unix()})
				if err != nil || cover == "" && hero == "" && icon == "" {
					return
				}
				updated := make([]modulehub.GameProfile, 0, len(sample))
				for _, row := range sample {
					row.Cover = cover
					row.Hero = hero
					row.Icon = icon
					updated = append(updated, row)
				}
				if app := application.Get(); app != nil {
					app.Event.Emit("library-art", updated)
				}
			}(concept, sample)
		}
		group.Wait()
	}()
}
