package names

import "testing"

func TestUnknown(t *testing.T) {
	t.Parallel()
	known := []string{"maxSlots", "retries.default.count", "retries.source.count", "rules"}
	for name, item := range map[string]struct {
		raw        map[string]any
		key, meant string
	}{
		"nothing wrong":    {map[string]any{"maxSlots": 1, "rules": map[string]any{"x": 1}, "retries": map[string]any{"default": map[string]any{"count": 1}}}, "", ""},
		"a letter":         {map[string]any{"maxSlot": 1}, "maxSlot", "maxSlots"},
		"inside an object": {map[string]any{"retries": map[string]any{"source": map[string]any{"counts": 1}}}, "retries.source.counts", "retries.source.count"},
		"an object":        {map[string]any{"retries": map[string]any{"sourse": map[string]any{"count": 1}}}, "retries.sourse", "retries.source"},
		"not an object":    {map[string]any{"retries": 1}, "", ""},
	} {
		key, meant, found := Unknown(item.raw, known)
		if key != item.key || meant != item.meant || found != (item.key != "") {
			t.Fatalf("%s: %q %q", name, key, meant)
		}
	}
}
