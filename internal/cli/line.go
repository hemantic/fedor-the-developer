package cli

import (
	"strings"
	"unicode"
)

// style colors a text for a terminal.
type style func(p paint, text string) string

// part is a piece of a line in one style. No style leaves the text as it is.
type part struct {
	style style
	text  string
}

// line is one line of a terminal page. It has no colors yet, so it can be cut
// to a width.
type line []part

// clean takes the control characters out. Titles, reasons, and logs come from
// GitHub and from agents, and a terminal would obey what they contain.
func clean(text string) string {
	return strings.Map(func(char rune) rune {
		switch {
		case unicode.IsControl(char):
			return ' '
		case unicode.Is(unicode.Cf, char), char == unicode.ReplacementChar:
			return -1
		}
		return char
	}, text)
}

// wide are the characters that take two cells.
var wide = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x1100, Hi: 0x115f, Stride: 1},
		{Lo: 0x2e80, Hi: 0xa4cf, Stride: 1},
		{Lo: 0xac00, Hi: 0xd7a3, Stride: 1},
		{Lo: 0xf900, Hi: 0xfaff, Stride: 1},
		{Lo: 0xfe30, Hi: 0xfe6f, Stride: 1},
		{Lo: 0xff00, Hi: 0xff60, Stride: 1},
	},
	R32: []unicode.Range32{{Lo: 0x1f300, Hi: 0x1faff, Stride: 1}, {Lo: 0x20000, Hi: 0x3fffd, Stride: 1}},
}

func cellsOf(char rune) int {
	switch {
	case unicode.Is(unicode.Mn, char):
		return 0
	case unicode.Is(wide, char):
		return 2
	}
	return 1
}

// cells is how much of a line a clean text takes.
func cells(text string) int {
	sum := 0
	for _, char := range text {
		sum += cellsOf(char)
	}
	return sum
}

// cut keeps the start of a text that is longer than width.
func cut(text string, width int) string {
	if width < 1 {
		return ""
	}
	if cells(text) <= width {
		return text
	}
	sum, end := 0, 0
	for i, char := range text {
		if sum += cellsOf(char); sum >= width {
			end = i
			break
		}
	}
	return text[:end] + "…"
}

// pad fills a text up to width.
func pad(text string, width int) string {
	text = clean(text)
	return text + strings.Repeat(" ", max(0, width-cells(text)))
}

// render makes the line fit the width. A width of 0 keeps all of it.
func (l line) render(p paint, width int) string {
	var out strings.Builder
	left := width
	for _, item := range l {
		text := clean(item.text)
		if width > 0 {
			text = cut(text, left)
			left -= cells(text)
		}
		if item.style != nil {
			text = item.style(p, text)
		}
		out.WriteString(text)
	}
	return strings.TrimRight(out.String(), " ")
}

// wrap breaks a text between words. A width of 0 keeps one line.
func wrap(text string, width int) []string {
	var out []string
	now := ""
	for _, word := range strings.Fields(clean(text)) {
		switch {
		case now == "":
			now = word
		case width > 0 && cells(now)+1+cells(word) > width:
			out, now = append(out, now), word
		default:
			now += " " + word
		}
	}
	return append(out, now)
}
