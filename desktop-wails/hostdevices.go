package main

import (
	"strings"
	"time"

	"xcsavebeta/ps5"
)

// DiscoverPS5 broadcasts the PS5 discovery probe for four seconds (or queries
// one manual IPv4 address). Pairing and transfer need the save-service key
// derivation service and are not part of this step yet.
func (d *Desktop) DiscoverPS5(target string) (logResult []ps5.Console, logErr error) {
	defer d.logs.operation("pair", "搜索主机")(&logErr)
	found, err := ps5.Discover(strings.TrimSpace(target), 4*time.Second)
	if d.ps5pair != nil {
		found = d.ps5pair.mergeRemembered(found)
	}
	if err != nil && len(found) > 0 {
		return found, nil
	}
	return found, err
}
