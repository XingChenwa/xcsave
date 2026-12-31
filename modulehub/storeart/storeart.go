// Package storeart reads PlayStation Store artwork for a concept.
// The browse grid uses the concept MASTER image: a square game icon.
package storeart

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// ConceptMediaHash is the public store operation conceptRetrieveForMedia.
const ConceptMediaHash = "615a2c4618229aa2f11c10fe497eaf4fdc151e4dcc0b6b82e154aeacb0123c2d"

var conceptIDPattern = regexp.MustCompile(`^[0-9]{3,12}$`)

type mediaItem struct {
	Role string `json:"role"`
	Type string `json:"type"`
	URL  string `json:"url"`
}

type conceptMedia struct {
	Data struct {
		ConceptRetrieve struct {
			Media          []mediaItem `json:"media"`
			DefaultProduct struct {
				Media []mediaItem `json:"media"`
			} `json:"defaultProduct"`
		} `json:"conceptRetrieve"`
	} `json:"data"`
}

var Client = &http.Client{Timeout: 8 * time.Second}

func ConceptNumber(seriesKey string) string {
	id := strings.TrimPrefix(seriesKey, "ps-")
	if id == seriesKey || !conceptIDPattern.MatchString(id) {
		return ""
	}
	return id
}

func AllowedURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return false
	}
	switch parsed.Hostname() {
	case "image.api.playstation.com", "vulcan.dl.playstation.net":
		return true
	default:
		return false
	}
}

func collect(found map[string]string, items []mediaItem) {
	for _, item := range items {
		if !strings.EqualFold(item.Type, "IMAGE") || !AllowedURL(item.URL) {
			continue
		}
		if _, ok := found[item.Role]; !ok {
			found[item.Role] = item.URL
		}
	}
}

func first(found map[string]string, roles ...string) string {
	for _, role := range roles {
		if value := found[role]; value != "" {
			return value
		}
	}
	return ""
}

// Select picks 16:9 library art from the default product, and the square
// browse-grid icon from the concept MASTER image.
func Select(body []byte) (cover, hero, icon string) {
	var payload conceptMedia
	if json.Unmarshal(body, &payload) != nil {
		return "", "", ""
	}
	product := map[string]string{}
	concept := map[string]string{}
	collect(product, payload.Data.ConceptRetrieve.DefaultProduct.Media)
	collect(concept, payload.Data.ConceptRetrieve.Media)
	cover = first(product, "EDITION_KEY_ART", "GAMEHUB_COVER_ART", "BACKGROUND", "FOUR_BY_THREE_BANNER", "PORTRAIT_BANNER", "MASTER")
	hero = first(product, "BACKGROUND", "GAMEHUB_COVER_ART", "EDITION_KEY_ART", "FOUR_BY_THREE_BANNER", "MASTER")
	if cover == "" {
		cover = hero
	}
	if hero == "" {
		hero = cover
	}
	icon = first(concept, "MASTER")
	if icon == "" {
		icon = first(product, "MASTER")
	}
	return SizedURL(cover, 1280), SizedURL(hero, 1920), SizedURL(icon, 440)
}

func SizedURL(raw string, width int) string {
	parsed, err := url.Parse(raw)
	if err != nil || width < 1 || parsed.Hostname() != "image.api.playstation.com" {
		return raw
	}
	query := parsed.Query()
	query.Set("w", fmt.Sprintf("%d", width))
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func Fetch(ctx context.Context, concept string) (cover, hero, icon string, err error) {
	if !conceptIDPattern.MatchString(concept) {
		return "", "", "", fmt.Errorf("invalid concept id")
	}
	values := url.Values{}
	values.Set("operationName", "conceptRetrieveForMedia")
	values.Set("variables", `{"conceptId":"`+concept+`"}`)
	values.Set("extensions", `{"persistedQuery":{"version":1,"sha256Hash":"`+ConceptMediaHash+`"}}`)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://web.np.playstation.com/api/graphql/v1/op?"+values.Encode(), nil)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-psn-store-locale-override", "en-us")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	resp, err := Client.Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", "", "", err
	}
	if resp.StatusCode != http.StatusOK {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 180 {
			snippet = snippet[:180]
		}
		return "", "", "", fmt.Errorf("store artwork %d: %s", resp.StatusCode, snippet)
	}
	cover, hero, icon = Select(body)
	return cover, hero, icon, nil
}
