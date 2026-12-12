package desktop

import (
	"context"
	"errors"
	"fmt"
	"weak"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Keep a decoded picture while a visible card uses it. Scrolling through
// a long list must not pin every costume bitmap for the life of the window.
type galleryView struct {
	dir     string
	images  map[uint64]weak.Pointer[ui.Bitmap]
	ready   *ui.Signal[bool]
	status  *ui.Signal[string]
	syncing *ui.Signal[bool]
	cancel  context.CancelFunc
	done    chan struct{}
	tab     *ui.Signal[int]
	search  [3]*ui.Signal[string]
	chosen  *ui.Signal[uint64]
}

func newGallery() *galleryView {
	dir, err := galleryDirectory()
	ready := err == nil && galleryPresent(dir, galleryCatalog())
	return &galleryView{
		dir: dir, images: make(map[uint64]weak.Pointer[ui.Bitmap]), ready: ui.NewSignal(ready),
		status: ui.NewSignal(""), syncing: ui.NewSignal(false),
		tab: ui.NewSignal(0), chosen: ui.NewSignal[uint64](0),
		search: [3]*ui.Signal[string]{ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")},
	}
}

func (g *galleryView) close() {
	if g.cancel != nil {
		g.cancel()
		<-g.done
	}
}

func (d *desk) startGallery() {
	g := d.gallery
	if g.syncing.Peek() {
		return
	}
	ctx, cancel := context.WithCancel(d.lifetime)
	g.cancel = cancel
	g.done = make(chan struct{})
	done := g.done
	g.syncing.Set(true)
	g.status.Set("正在核对图鉴")
	go func() {
		defer close(done)
		defer cancel()
		err := cacheGallery(ctx, func(n, total int) {
			if n%5 == 0 || n == total {
				d.ctx.Post(func() {
					if d.lifetime.Err() == nil {
						g.status.Set(fmt.Sprintf("正在缓存  %d / %d", n, total))
					}
				})
			}
		})
		if d.lifetime.Err() != nil {
			return
		}
		d.ctx.Post(func() {
			if d.lifetime.Err() != nil {
				return
			}
			g.cancel = nil
			g.syncing.Set(false)
			switch {
			case err == nil:
				g.ready.Set(true)
				g.status.Set("图鉴已就绪")
			case errors.Is(err, context.Canceled):
				g.status.Set("已暂停，已验证的图片会保留")
			default:
				g.status.Set("未完成 · " + err.Error())
			}
		})
	}()
}

func (d *desk) galleryControls(l layout) {
	g := d.gallery
	subheading("原版图鉴")
	paragraph("从 files.riichi.moe 缓存固定图集，约 59 MiB。不读取账户，浏览时不访问图站。")
	ui.Row().Style(fullRow(10)).Children(func() {
		ui.Text(func() string {
			if text := g.status.Get(); text != "" {
				return text
			}
			if g.ready.Get() {
				return "已缓存到本机"
			}
			return "尚未完成缓存"
		}).Style(flex(), s.FontSize(l.width(13, 14, 15)), s.TextColor(soft), s.MaxLines(2)).TooltipTruncated()
		button("离线图鉴", azure, 36, 15, func() { d.open(galleryPage) })
		ui.Show(g.syncing, func() {
			button("暂停缓存", plum, 36, 15, func() {
				if g.cancel != nil {
					g.cancel()
				}
			})
		}, func() {
			ui.Show(g.ready, func() { button("校验图鉴", dark, 36, 15, d.startGallery) }, func() { button("缓存图鉴", sun, 36, 15, d.startGallery) })
		})
	})
}

func (g *galleryView) image(id uint64) *ui.Bitmap {
	if img := g.images[id].Value(); img != nil {
		return img
	}
	spec, ok := artwork[id]
	if !ok {
		return nil
	}
	data, err := localPicture(g.dir, spec)
	if err != nil {
		return nil
	}
	img, err := ui.DecodeBitmap(data)
	if err != nil {
		return nil
	}
	g.images[id] = weak.Make(img)
	return img
}

// Missing catalog entries and absent files have distinct, visible states.
// The renderer never fetches artwork based on the user's list of items.
func (g *galleryView) icon(id uint64, size float32) {
	ui.DynamicOn(g.ready.Get, func(bool) {
		if img := g.image(id); img != nil {
			ui.Image(img).Fit(ui.Contain).Style(s.Width(size), s.Height(size), s.Radius(min(size*.15, 8)), s.Overflow(s.Clip), s.NoShrink(true)).IgnoreInput(true)
			return
		}
		ui.Box().Style(s.Width(size), s.Height(size), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			if size >= 42 {
				ui.Text(g.missing(id)).Style(s.FontSize(12), s.TextColor(soft))
			}
		})
	})
}

func (g *galleryView) missing(id uint64) string {
	if _, ok := artwork[id]; !ok {
		return "未收录"
	}
	if g.ready.Peek() {
		return "请校验图鉴"
	}
	return "待缓存"
}
