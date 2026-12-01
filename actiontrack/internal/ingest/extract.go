package ingest

import (
	"fmt"
	"sort"
)

// ItemKey identifies an item by file and line, the unit used for golden
// comparison (requirements §7.1).
type ItemKey struct {
	File string
	Line int
}

// Metrics compares extracted items against an expected set.
type Metrics struct {
	Expected, Got int
	Missing       []ItemKey // expected but not extracted
	Extra         []ItemKey // extracted but not expected
	Precision     float64
	Recall        float64
}

// CompareKeys computes precision, recall and the missing/extra lists.
func CompareKeys(want, got []ItemKey) Metrics {
	wset := make(map[ItemKey]bool, len(want))
	for _, k := range want {
		wset[k] = true
	}
	gset := make(map[ItemKey]bool, len(got))
	for _, k := range got {
		gset[k] = true
	}
	m := Metrics{Expected: len(wset), Got: len(gset)}
	for k := range wset {
		if !gset[k] {
			m.Missing = append(m.Missing, k)
		}
	}
	for k := range gset {
		if !wset[k] {
			m.Extra = append(m.Extra, k)
		}
	}
	sortKeys(m.Missing)
	sortKeys(m.Extra)
	hits := m.Got - len(m.Extra)
	m.Precision, m.Recall = 1, 1
	if m.Got > 0 {
		m.Precision = float64(hits) / float64(m.Got)
	}
	if m.Expected > 0 {
		m.Recall = float64(hits) / float64(m.Expected)
	}
	return m
}

func sortKeys(k []ItemKey) {
	sort.Slice(k, func(i, j int) bool {
		if k[i].File != k[j].File {
			return k[i].File < k[j].File
		}
		return k[i].Line < k[j].Line
	})
}

// String prints the metrics with the missing and extra items.
func (m Metrics) String() string {
	return fmt.Sprintf("expected=%d got=%d precision=%.3f recall=%.3f missing=%v extra=%v",
		m.Expected, m.Got, m.Precision, m.Recall, m.Missing, m.Extra)
}
