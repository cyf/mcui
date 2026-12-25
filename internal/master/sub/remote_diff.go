package sub

import (
	"crypto/sha256"
	"encoding/json"

	"github.com/hurried9326/mcui/internal/master/model"
)

// Diff rows deliberately contain no URLs, raw links, credentials or proxy fields.
type RemoteChange struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Format   string `json:"format"`
}

type RemotePreview struct {
	Token     string         `json:"token"`
	Before    int            `json:"before"`
	After     int            `json:"after"`
	Added     int            `json:"added"`
	Modified  int            `json:"modified"`
	Removed   int            `json:"removed"`
	Skipped   int            `json:"skipped"`
	Retained  int            `json:"retained"`
	Guarded   bool           `json:"guarded"`
	Reordered bool           `json:"reordered"`
	Changes   []RemoteChange `json:"changes"`
}

func remoteDigest(e model.RemoteEntry) [32]byte {
	data, _ := json.Marshal(e) // normalizes JSON numbers before/after a SQLite round trip
	return sha256.Sum256(data)
}

func remoteFormat(e model.RemoteEntry) string {
	if e.Link != "" {
		return "raw"
	}
	return "clash"
}

// Reserve exact matches first, then pair remaining occurrences by format,
// protocol and display name. Never collapse duplicate names into one node.
func compareRemote(old, incoming []model.RemoteEntry, skipped int) ([]model.RemoteEntry, RemotePreview, error) {
	d := RemotePreview{Before: len(old), Skipped: skipped, Changes: []RemoteChange{}}
	exact := make(map[[32]byte][]int)
	for i, e := range old {
		key := remoteDigest(e)
		exact[key] = append(exact[key], i)
	}
	used := make([]bool, len(old))
	matched := make([]int, len(incoming))
	for i, e := range incoming {
		key := remoteDigest(e)
		matched[i] = -1
		if ids := exact[key]; len(ids) > 0 {
			used[ids[0]], matched[i] = true, ids[0]
			exact[key] = ids[1:]
		}
	}
	identity := func(e model.RemoteEntry) [3]string { return [3]string{remoteFormat(e), e.Protocol, e.Name} }
	names := make(map[[3]string][]int)
	for i, e := range old {
		if !used[i] {
			names[identity(e)] = append(names[identity(e)], i)
		}
	}
	change := func(kind string, e model.RemoteEntry) {
		d.Changes = append(d.Changes, RemoteChange{kind, e.Name, e.Protocol, remoteFormat(e)})
	}
	previous := -1
	for i, e := range incoming {
		index := matched[i]
		if index < 0 {
			key := identity(e)
			ids := names[key]
			if len(ids) == 0 {
				d.Added++
				change("added", e)
				continue
			}
			index, names[key] = ids[0], ids[1:]
			used[index] = true
			d.Modified++
			change("modified", e)
		}
		if index < previous {
			d.Reordered = true
		}
		previous = index
	}
	for i, e := range old {
		if used[i] {
			continue
		}
		if skipped > 0 {
			if i < previous {
				d.Reordered = true
			}
			incoming = append(incoming, e)
			d.Retained++
			change("retained", e)
		} else {
			d.Removed++
			change("removed", e)
		}
	}
	d.After = len(incoming)
	if d.After == 0 {
		return nil, d, errRemoteData
	}
	if d.After > maxRemoteNodes {
		return nil, d, errRemoteLimit
	}
	// Do not allow unbounded accumulation from repeated partial refreshes.
	if d.Retained > 0 {
		data, err := json.Marshal(incoming)
		if err != nil || len(data) > 2*maxRemoteBytes {
			return nil, d, errRemoteLimit
		}
	}
	d.Guarded = d.After*2 <= d.Before
	return incoming, d, nil
}
