package desktop

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"
)

type networkView struct {
	open, running, pasted *ui.Signal[bool]
	mode                  *ui.Signal[int]
	address, message      *ui.Signal[string]
	base                  *ui.Signal[networkPreferences]
	report                *ui.Signal[*networkReport]
	cancel                context.CancelFunc
	done                  chan struct{}
	check                 func(context.Context, networkPreferences) networkReport
}

var connectionChoices = []networkMode{systemMode, directMode, customMode}

func newNetworkView() *networkView {
	return &networkView{
		open: ui.NewSignal(false), running: ui.NewSignal(false), pasted: ui.NewSignal(false),
		mode: ui.NewSignal(0), address: ui.NewSignal(""), message: ui.NewSignal(""),
		base: ui.NewSignal(networkPreferences{}), report: ui.NewSignal[*networkReport](nil), check: diagnose,
	}
}

func (v *networkView) value() networkPreferences {
	index := v.mode.Get()
	if index < 0 || index >= len(connectionChoices) {
		return networkPreferences{}
	}
	p := networkPreferences{Mode: connectionChoices[index]}
	if p.Mode == customMode {
		p.Address = strings.TrimSpace(v.address.Get())
	}
	return p
}

func (v *networkView) resetResult() {
	v.message.Set("")
	v.pasted.Set(false)
	v.report.Set(nil)
}

func (d *desk) openNetwork() {
	d.unscheduleRead()
	d.dismissNotice()
	v := d.network
	p, err := d.m.networkSettings()
	v.resetResult()
	v.base.Set(p)
	// A damaged file must not select an unrequested connection method.
	v.mode.Set(-1)
	for i, m := range connectionChoices {
		if p.Mode == m {
			v.mode.Set(i)
		}
	}
	v.address.Set(p.Address)
	if err != nil {
		v.message.Set(err.Error())
	}
	v.open.Set(true)
}

func (v *networkView) close() {
	if v.cancel != nil {
		v.cancel()
	}
	if v.done != nil {
		<-v.done
	}
}

func (d *desk) detectNetwork() {
	v := d.network
	if v.running.Peek() {
		return
	}
	v.resetResult()
	p, err := v.value().normalized()
	if err != nil {
		v.message.Set(err.Error())
		return
	}
	ctx, cancel := context.WithCancel(d.lifetime)
	done := make(chan struct{})
	v.cancel, v.done = cancel, done
	v.running.Set(true)
	go func() {
		r := v.check(ctx, p)
		canceled := errors.Is(ctx.Err(), context.Canceled)
		cancel()
		close(done)
		if d.lifetime.Err() != nil {
			return
		}
		d.ctx.Post(func() {
			if d.lifetime.Err() != nil || done != v.done {
				return
			}
			v.cancel, v.done = nil, nil
			v.running.Set(false)
			if !v.open.Peek() {
				return
			}
			if canceled {
				v.message.Set("已取消检测")
				return
			}
			v.report.Set(&r)
		})
	}()
}

func (d *desk) saveNetwork() {
	v := d.network
	if d.working() || v.running.Peek() {
		return
	}
	next, err := d.m.saveNetwork(v.base.Peek(), v.value())
	if err != nil {
		v.message.Set(err.Error())
		return
	}
	// Never reconnect as a side effect of saving a preference.
	d.session.close()
	versionedConfig.clear()
	v.base.Set(next)
	v.address.Set(next.Address)
	v.message.Set("已保存，下次连接时生效")
}

func (d *desk) copyReport() {
	v := d.network
	if r := v.report.Peek(); r != nil {
		text := r.text()
		d.ctx.Clipboard().SetText(text)
		if strings.ReplaceAll(d.ctx.Clipboard().Text(), "\r\n", "\n") != text {
			v.message.Set("复制失败，请检查剪贴板权限后重试")
			return
		}
		v.message.Set("报告已复制，可粘贴到反馈消息中")
	}
}

func (d *desk) pasteReport() {
	v := d.network
	if v.running.Peek() {
		return
	}
	r, err := parseReport(d.ctx.Clipboard().Text())
	if err != nil {
		v.message.Set(err.Error())
		return
	}
	v.pasted.Set(true)
	v.message.Set("")
	v.report.Set(r)
}

func (d *desk) pasteProxy() {
	v := d.network
	if v.running.Peek() || v.value().Mode != customMode {
		return
	}
	u, err := parseProxy(d.ctx.Clipboard().Text(), false)
	if err != nil {
		v.message.Set(err.Error())
		return
	}
	v.resetResult()
	v.address.Set(u.String())
}
