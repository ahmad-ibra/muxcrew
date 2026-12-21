package main

import (
	"image/color"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/uniseg"
)

// Store runs of equally styled text, so a scrollback snapshot doesn't need
// a style object for every terminal cell.
type previewRun struct {
	text  string
	style tcell.Style
}
type previewLine struct {
	runs  []previewRun
	width int
}

func previewRows(raw string) []previewLine {
	lines := []previewLine{{}}
	p := ansi.NewParser()
	style := tcell.StyleDefault
	state := ansi.NormalState
	current := raw
	var start, length int
	flush := func() {
		if length > 0 {
			line := &lines[len(lines)-1]
			text := raw[start : start+length]
			line.runs = append(line.runs, previewRun{text, style})
			line.width += uniseg.StringWidth(text)
			length = 0
		}
	}
	for len(current) > 0 {
		seq, width, n, next := ansi.DecodeSequence(current, state, p)
		r, _ := utf8.DecodeRuneInString(seq)
		if width > 0 || r >= utf8.RuneSelf && !unicode.IsControl(r) {
			if length == 0 {
				start = len(raw) - len(current)
			}
			length += n
		} else {
			flush()
			switch {
			case seq == "\n":
				lines = append(lines, previewLine{})
			case strings.HasPrefix(seq, "\x1b[") && p.Command() == 'm' && next == ansi.NormalState:
				style = previewStyle(style, p.Params())
			}
		}
		current = current[n:]
		state = next
	}
	flush()
	for len(lines) > 1 && lines[len(lines)-1].width == 0 {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func previewStyle(style tcell.Style, params ansi.Params) tcell.Style {
	if len(params) == 0 {
		return tcell.StyleDefault
	}
	for i := 0; i < len(params); i++ {
		n := params[i].Param(0)
		switch {
		case n == 38 || n == 48 || n == 58:
			var c color.Color
			consumed := ansi.ReadStyleColor(params[i:], &c)
			if consumed == 0 {
				return style
			}
			i += consumed - 1
			if c == nil {
				continue
			}
			var value tcell.Color
			switch c := c.(type) {
			case ansi.IndexedColor:
				value = tcell.PaletteColor(int(c))
			case ansi.BasicColor:
				value = tcell.PaletteColor(int(c))
			default:
				r, g, b, _ := c.RGBA()
				value = tcell.NewRGBColor(int32(r>>8), int32(g>>8), int32(b>>8))
			}
			switch n {
			case 38:
				style = style.Foreground(value)
			case 48:
				style = style.Background(value)
			case 58:
				style = style.Underline(value)
			}
		case n >= 30 && n <= 37:
			style = style.Foreground(tcell.PaletteColor(n - 30))
		case n >= 40 && n <= 47:
			style = style.Background(tcell.PaletteColor(n - 40))
		case n >= 90 && n <= 97:
			style = style.Foreground(tcell.PaletteColor(n - 90 + 8))
		case n >= 100 && n <= 107:
			style = style.Background(tcell.PaletteColor(n - 100 + 8))
		default:
			switch n {
			case 0:
				style = tcell.StyleDefault
			case 1:
				style = style.Bold(true)
			case 2:
				style = style.Dim(true)
			case 3, 23:
				style = style.Italic(n == 3)
			case 4:
				u := tcell.UnderlineStyleSolid
				if params[i].HasMore() && i+1 < len(params) {
					i++
					u = tcell.UnderlineStyle(params[i].Param(1))
				}
				style = style.Underline(u)
			case 24:
				style = style.Underline(false)
			case 5, 25:
				style = style.Blink(n == 5)
			case 7, 27:
				style = style.Reverse(n == 7)
			case 9, 29:
				style = style.StrikeThrough(n == 9)
			case 22:
				style = style.Bold(false).Dim(false)
			case 39:
				style = style.Foreground(tcell.ColorDefault)
			case 49:
				style = style.Background(tcell.ColorDefault)
			case 59:
				style = style.Underline(tcell.ColorDefault)
			}
		}
	}
	return style
}

func (line previewLine) draw(s tcell.Screen, x, y, limit, offset int) {
	col := x - offset
	for _, run := range line.runs {
		chars := uniseg.NewGraphemes(run.text)
		for chars.Next() {
			w := chars.Width()
			if col+w > limit {
				return
			}
			if col >= x && w > 0 {
				g := chars.Str()
				r, n := utf8.DecodeRuneInString(g)
				s.SetContent(col, y, r, []rune(g[n:]), run.style)
			}
			col += w
		}
	}
}
