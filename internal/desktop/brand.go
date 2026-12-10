package desktop

import (
	"bytes"
	"embed"
	"image/color"
	"image/png"

	"github.com/egoist/mygo/ui"
)

//go:embed brand/*
var brandFS embed.FS

var defaultMark = ui.MustParseSVG(brandFile("logo.svg"))
var localMarkBytes = brandFile("local-build.png")

var activeMark = func() ui.ImageSource {
	if len(localMarkBytes) > 0 {
		if mark, err := ui.DecodeImage(localMarkBytes); err == nil {
			return mark
		}
	}
	return defaultMark
}()

func brandFile(name string) []byte {
	b, _ := brandFS.ReadFile("brand/" + name)
	return b
}

func appMark() ui.ImageSource { return activeMark }

func windowMark() []byte {
	if activeMark != defaultMark {
		return localMarkBytes
	}
	var out bytes.Buffer
	if err := png.Encode(&out, defaultMark.Image(128, 128, color.Black)); err != nil {
		return nil
	}
	return out.Bytes()
}
