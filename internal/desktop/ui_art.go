package desktop

import (
	"embed"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Decode artwork only for the pages that use it. The scheduler and CLI
// never load the bitmaps into a renderer.
//
//go:embed art/*.png
var art embed.FS

func bitmap(name string) func() *ui.Bitmap {
	return sync.OnceValue(func() *ui.Bitmap {
		b, err := art.ReadFile("art/" + name + ".png")
		if err != nil {
			panic(err)
		}
		img, err := ui.DecodeBitmap(b)
		if err != nil {
			panic(err)
		}
		return img
	})
}

var (
	spring   = bitmap("spring")
	night    = bitmap("night")
	signs    = bitmap("signs")
	icons    = bitmap("icons")
	titleArt = bitmap("title")
	mascot   = bitmap("mascot")
	scenes   = bitmap("scenes")
	rewards  = bitmap("rewards")
	ink      = s.Hex("#161326")
	cream    = s.Hex("#fff2dc")
	gold     = s.Hex("#ffd697")
	bronze   = s.Hex("#d09251")
	soft     = s.Hex("#e2ccbe")
	peach    = s.Hex("#ffb2ad")
	jade     = s.Hex("#abedc8")
	blue     = s.Hex("#b2dafa")
	rule     = gold.Alpha(.28)
)

const displayFace = "Songti SC, SimSun, Noto Serif CJK SC"

type layout struct{ narrow, medium, short, large bool }

func windowLayout(sz ui.Size) layout {
	return layout{narrow: sz.Width < 800, medium: sz.Width < 1050, short: sz.Height < 625, large: sz.Width >= 1320 && sz.Height >= 800}
}

func (l layout) width(small, medium, large float32) float32 {
	if l.narrow {
		return small
	}
	if l.medium {
		return medium
	}
	return large
}
func (l layout) height(compact, regular float32) float32 {
	if l.short {
		return compact
	}
	return regular
}

func flex() s.Attr               { return s.Of(s.Width(0), s.Grow(1), s.MinWidth(0)) }
func fullRow(gap float32) s.Attr { return s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(gap)) }
func backdrop() s.Attr {
	return s.Of(s.Position(s.Absolute), s.Insets(0), s.Width(s.Fill), s.Height(s.Fill))
}
func heading(size float32) s.Attr {
	return s.Of(s.Font(displayFace), s.FontWeight(s.Bold), s.FontSize(size), s.SingleLine(true))
}
func fieldStyle() s.Attr {
	return s.Of(s.MinHeight(36), s.Background(ink.Alpha(.82)), s.BorderColor(bronze.Alpha(.68)),
		s.TextColor(cream), s.FontSize(15), s.Radius(6), s.Focused(s.BorderColor(gold)))
}

func logo(width float32) {
	ui.Image(titleArt()).Fit(ui.Contain).Style(s.Width(width), s.Height(width/3), s.NoShrink(true)).IgnoreInput(true)
}

const (
	scrollIcon = iota
	taskIcon
	bagIcon
	shopIcon
	characterIcon
	trophyIcon
	mailIcon
	friendsIcon
	coinIcon
	jadeIcon
	dateIcon
	gearIcon
	bookIcon
	chestIcon
	bellIcon
	tileIcon
)

var toolIcons = map[toolKey]int{
	keyStats: tileIcon, keyFavorites: chestIcon,
	keyRecords: scrollIcon, keyTasks: taskIcon, keyBag: bagIcon, keyShop: shopIcon, keyCharacters: characterIcon,
	keyAchievements: trophyIcon, keyMail: mailIcon, keyFriends: friendsIcon, keyRevive: coinIcon, keyMonth: jadeIcon,
}

func sprite(index int, size float32) {
	drawSprite(icons(), index, size)
}

func rewardIcon(index int, size float32) {
	drawSprite(rewards(), index, size)
}

func drawSprite(sheet *ui.Bitmap, index int, size float32) {
	ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true)).IgnoreInput(true).Draw(func(p *ui.Painter, r ui.Rect) {
		const cell = 313.5
		p.ImageRegion(sheet, ui.Rect{X: float32(index%4) * cell, Y: float32(index/4) * cell, W: cell, H: cell}, r)
	})
}

type finish struct{ top, bottom, text s.Color }

var (
	dark  = finish{s.Hex("#38304a"), s.Hex("#1b192e"), cream}
	azure = finish{s.Hex("#455386"), s.Hex("#20254a"), cream}
	sun   = finish{s.Hex("#fff2cf"), s.Hex("#f4b661"), s.Hex("#41222a")}
	plum  = finish{s.Hex("#7d3e55"), s.Hex("#37203a"), cream}
	panel = finish{s.Hex("#19172e").Alpha(.97), s.Hex("#211a30").Alpha(.95), cream}
)

func outline(r ui.Rect, inset, cut float32) *ui.Path {
	x, y := r.X+inset, r.Y+inset
	b, t := r.X+r.W-inset, r.Y+r.H-inset
	k := min(cut, (t-y)/2, (b-x)/2)
	var line ui.Path
	return line.MoveTo(x+k, y).LineTo(b-k, y).LineTo(b, y+k).LineTo(b, t-k).
		LineTo(b-k, t).LineTo(x+k, t).LineTo(x, t-k).LineTo(x, y+k).Close()
}

func frame(f finish) func(*ui.Painter, ui.Rect) {
	return func(p *ui.Painter, r ui.Rect) {
		if r.W < 12 || r.H < 12 {
			return
		}
		big := f == panel
		top, bottom := f.top, f.bottom
		if !big && !p.Disabled() {
			if p.Pressed() {
				top, bottom = bottom, top
			} else if p.Hovered() {
				top = top.Mix(gold, .24)
				bottom = bottom.Mix(gold, .16)
			}
		}
		cut := min(12, r.H*.24)
		border := outline(r, 1.5, cut)
		p.FillPathGradient(border, ui.LinearGradient{From: top, To: bottom, Angle: 180})
		p.StrokePath(border, 3, s.Hex("#45192a").Alpha(.93))
		p.StrokePathGradient(border, 1.65, ui.LinearGradient{From: s.Hex("#ffebbf"), To: s.Hex("#ea9e50"), Angle: 170})
		if big {
			p.StrokePath(outline(r, 6, 10), .85, gold.Alpha(.76))
			for _, side := range []float32{1, -1} {
				for _, edge := range []float32{1, -1} {
					x := r.Center().X - side*(r.W/2-6)
					y := r.Center().Y - edge*(r.H/2-6)
					var knot ui.Path
					knot.MoveTo(x, y+edge*22).LineTo(x, y).LineTo(x+side*22, y)
					knot.MoveTo(x+side*5, y+edge*10).LineTo(x+side*10, y+edge*5).LineTo(x+side*15, y+edge*10).LineTo(x+side*10, y+edge*15).Close()
					p.StrokePath(&knot, 1.4, gold)
				}
			}
		} else {
			tint := gold.Alpha(.32)
			if f == sun {
				tint = bronze.Alpha(.8)
			}
			p.StrokePath(outline(r, 3.6, cut-1), .8, tint)
		}
	}
}

func lineIcon(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24"><path fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" d="` + path + `"/></svg>`))
}

var (
	expandIcon   = lineIcon("M5 9L12 16L19 9")
	collapseIcon = lineIcon("M5 15L12 8L19 15")
	homeIcon     = lineIcon("M2 11L12 2L22 11M5 9V21H10V15H14V21H19V9")
	backIcon     = lineIcon("M20 12H4L12 4M4 12L12 20")
	helpIcon     = lineIcon("M21.5 12A9.5 9.5 0 1 1 2.5 12A9.5 9.5 0 1 1 21.5 12M9 9C9 5.5 15.5 5.5 15.5 9C15.5 12 12 11.5 12 14M12 17V17.4")
	searchIcon   = lineIcon("M17 10A7 7 0 1 1 3 10A7 7 0 1 1 17 10M15 15L21 21")
	copyIcon     = lineIcon("M9 7V3H21V16H17M3 8H16V21H3Z")
	refreshIcon  = lineIcon("M21 3V10H14M3 21V14H10M21 10C19 1 8 0 4 8M3 14C5 23 16 24 20 16")
	clockIcon    = lineIcon("M21 13A9 9 0 1 1 3 13A9 9 0 1 1 21 13M12 8V13L16 15M10 1H14")
	tickIcon     = lineIcon("M3 12L9 18L21 5")
)

func glyph(icon *ui.SVG, size float32, tint s.Color) {
	ui.Icon(icon).Style(s.Width(size), s.Height(size), s.TextColor(tint), s.NoShrink(true))
}

func button(label string, f finish, h, font float32, action func(), attrs ...s.Attr) ui.Element {
	return iconButton(label, nil, f, h, font, action, attrs...)
}

func iconButton(label string, icon *ui.SVG, f finish, h, font float32, action func(), attrs ...s.Attr) ui.Element {
	b := ui.ButtonBase().Label(label).OnClick(action).Draw(frame(f)).
		Style(s.Height(h), s.Padding(0, 14), s.Gap(6), s.TextColor(f.text), s.Cursor(s.CursorPointer)).Style(attrs...)
	b.Children(func() {
		if icon != nil {
			glyph(icon, font+2, f.text)
		}
		ui.Text(label).Style(heading(font))
	})
	return b
}

func divider() {
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
		var line ui.Path
		line.MoveTo(r.X, r.Y).LineTo(r.X+r.W, r.Y)
		p.StrokePathGradient(&line, 1, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
			{At: 0, Color: rule.Alpha(0)}, {At: .5, Color: gold.Alpha(.85)}, {At: 1, Color: rule.Alpha(0)},
		}})
	})
}
