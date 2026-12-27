// Package names helps a person who misspelled a name.
package names

import (
	"cmp"
	"maps"
	"slices"
	"strings"
)

// Closest returns the known name with the fewest changed letters.
func Closest(name string, known []string) string {
	return slices.MinFunc(known, func(a, b string) int { return cmp.Compare(distance(name, a), distance(name, b)) })
}

func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		diagonal := row[0]
		row[0] = i + 1
		for j := range len(b) {
			change := 1
			if a[i] == b[j] {
				change = 0
			}
			next := min(row[j+1]+1, row[j]+1, diagonal+change)
			diagonal = row[j+1]
			row[j+1] = next
		}
	}
	return row[len(b)]
}

// Unknown finds the first key of a settings file that is not known and says
// which one was probably meant. Keys of nested objects are joined with dots.
func Unknown(raw map[string]any, known []string) (key, meant string, found bool) {
	return unknown(raw, known, "")
}

func unknown(raw map[string]any, known []string, prefix string) (string, string, bool) {
	for _, name := range slices.Sorted(maps.Keys(raw)) {
		key := prefix + name
		if slices.Contains(known, key) {
			continue
		}
		inner, nested := raw[name].(map[string]any)
		group := slices.ContainsFunc(known, func(item string) bool { return strings.HasPrefix(item, key+".") })
		if !group {
			return key, Closest(key, withGroups(known)), true
		}
		if nested {
			if key, meant, found := unknown(inner, known, key+"."); found {
				return key, meant, true
			}
		}
	}
	return "", "", false
}

// withGroups adds the objects that hold the known keys.
func withGroups(known []string) []string {
	out := slices.Clone(known)
	for _, key := range known {
		for i := strings.LastIndex(key, "."); i > 0; i = strings.LastIndex(key[:i], ".") {
			out = append(out, key[:i])
		}
	}
	return out
}
